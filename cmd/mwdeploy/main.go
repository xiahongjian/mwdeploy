// Command mwdeploy 是中间件部署平台的服务端与命令行入口。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/mwdeploy/mwdeploy/internal/api"
	"github.com/mwdeploy/mwdeploy/internal/config"
	"github.com/mwdeploy/mwdeploy/internal/engine"
	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/metrics"
	"github.com/mwdeploy/mwdeploy/internal/pkg/cryptoutil"
	"github.com/mwdeploy/mwdeploy/internal/pkg/logging"
	"github.com/mwdeploy/mwdeploy/internal/plugin"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
	"github.com/mwdeploy/mwdeploy/internal/webfs"
	"github.com/mwdeploy/mwdeploy/internal/ws"
)

// Version 由构建脚本通过 -ldflags 注入。
var Version = "0.1.0-dev"

var (
	configPath string
	addrFlag   string
	pluginsDir string
)

func main() {
	if err := newRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "mwdeploy",
		Short:         "MWDeploy 中间件部署平台",
		Long:          "MWDeploy 通过声明式插件包在目标主机上完成中间件的基线配置、安装、配置、启动、集群组建与健康校验。",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runServer,
	}
	cmd.PersistentFlags().StringVar(&configPath, "config", "", "配置文件路径（YAML）")
	cmd.Flags().StringVar(&addrFlag, "addr", "", "HTTP 监听地址，覆盖配置文件")
	cmd.Flags().StringVar(&pluginsDir, "plugins-dir", "", "插件目录，覆盖配置文件")

	cmd.AddCommand(newVersionCmd())
	cmd.AddCommand(newPluginCmd())
	return cmd
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "打印版本号",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println(Version)
		},
	}
}

func runServer(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	if addrFlag != "" {
		cfg.Server.Addr = addrFlag
	}
	if pluginsDir != "" {
		cfg.Plugins.Dir = pluginsDir
	}

	logger := logging.New(cfg.Log.Level, cfg.Log.Format)
	slog.SetDefault(logger)

	startedAt := time.Now()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	keyring, err := cryptoutil.LoadKeyring(cfg.Security.MasterKeyEnv, cfg.Security.MasterKeyFile)
	if err != nil {
		return fmt.Errorf("加载主密钥失败: %w", err)
	}

	st, err := store.Open(cfg)
	if err != nil {
		return err
	}

	authSvc := service.NewAuthService(st.Users, cfg, keyring)
	auditSvc := service.NewAuditService(st)
	service.StartRetentionLoop(ctx, st, cfg.Security, logger)
	boot, err := authSvc.Bootstrap(ctx)
	if err != nil {
		return err
	}
	if boot.Created {
		logger.Warn("已创建初始管理员账号，请登录后立即修改密码",
			"username", boot.Username, "password", boot.Password)
	}

	m := metrics.New()
	execFactory := executor.NewFactory(cfg)
	execFactory.SetActiveHook(func(delta float64) { m.SSHActive.Add(delta) })
	credSvc := service.NewCredentialService(st.Credentials, st.Hosts, keyring)
	hostSvc := service.NewHostService(st.Hosts, credSvc, st.KnownHosts, execFactory, cfg)

	if err := os.MkdirAll(cfg.Plugins.Dir, 0o755); err != nil {
		logger.Warn("自定义插件目录创建失败", "dir", cfg.Plugins.Dir, "error", err)
	}

	pluginOpts := plugin.Options{
		Dir:              cfg.Plugins.Dir,
		PlatformVersion:  Version,
		TrustEnabled:     cfg.Plugins.Trust.Enabled,
		TrustPublicKey:   cfg.Plugins.Trust.PublicKeyFile,
		RequireChecksums: cfg.Plugins.Trust.RequireSums,
		Logger:           logger,
	}
	// 发布包内的插件目录与可执行文件同级，解压后即可用；
	// go run 时该目录不存在，需要通过 --plugins-dir 指定源码目录。
	if exe, exeErr := os.Executable(); exeErr == nil {
		distDir := filepath.Join(filepath.Dir(exe), "plugins")
		if st, statErr := os.Stat(distDir); statErr == nil && st.IsDir() {
			pluginOpts.DistDir = distDir
			logger.Info("检测到随包插件目录", "dir", distDir)
		}
	}

	registry := plugin.NewRegistry(pluginOpts)
	loaded, err := registry.LoadAll()
	if err != nil {
		return err
	}
	pluginSvc := service.NewPluginService(registry, st.Plugins)
	if err := pluginSvc.Sync(ctx, loaded); err != nil {
		logger.Warn("插件信息持久化失败", "error", err)
	}
	if cfg.Plugins.Watch {
		if werr := registry.StartWatch(ctx); werr != nil {
			logger.Warn("插件热加载未启用", "error", werr)
		}
	}
	defer registry.Close()

	bus := ws.NewBus(st, m, logger)
	runner := engine.NewRunner(st, execFactory, hostSvc, bus, cfg.Executor.MaxParallelHosts, logger)
	clusterSvc := service.NewClusterService(st, pluginSvc, keyring)
	taskSvc := service.NewTaskService(st, clusterSvc, runner, bus)
	taskSvc.SetMetrics(m)
	hub := ws.NewHub(bus)

	if n, merr := st.Tasks.MarkInterrupted(ctx); merr == nil && n > 0 {
		logger.Warn("已把中断的任务标记为失败", "count", n)
	}

	router := api.NewRouter(api.Deps{
		Config:      cfg,
		Store:       st,
		Auth:        authSvc,
		Audits:      auditSvc,
		Hosts:       hostSvc,
		Credentials: credSvc,
		Plugins:     pluginSvc,
		Clusters:    clusterSvc,
		Tasks:       taskSvc,
		Hub:         hub,
		Metrics:     m,
		WebFS:       webfs.FS(),
		Version:     Version,
		StartedAt:   startedAt,
	})

	srv := &http.Server{
		Addr:         cfg.Server.Addr,
		Handler:      router,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("MWDeploy 已启动",
			"addr", cfg.Server.Addr, "version", Version,
			"database", cfg.Database.Driver, "executor", cfg.Executor.Mode,
			"plugins", cfg.Plugins.Dir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("HTTP 服务异常: %w", err)
	case <-ctx.Done():
		logger.Info("收到退出信号，正在优雅关闭")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("优雅关闭失败: %w", err)
	}
	logger.Info("服务已停止")
	return nil
}
