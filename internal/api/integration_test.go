package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/api"
	"github.com/mwdeploy/mwdeploy/internal/config"
	"github.com/mwdeploy/mwdeploy/internal/engine"
	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/metrics"
	"github.com/mwdeploy/mwdeploy/internal/pkg/cryptoutil"
	"github.com/mwdeploy/mwdeploy/internal/plugin"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
	"github.com/mwdeploy/mwdeploy/internal/webfs"
	"github.com/mwdeploy/mwdeploy/internal/ws"
)

type testApp struct {
	base  string
	token string
}

func (a *testApp) do(t *testing.T, method, path string, body any, out any) int {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求失败: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, a.base+path, reader)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求 %s %s 失败: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("解析响应失败: %v，原始内容: %s", err, string(data))
		}
	}
	return resp.StatusCode
}

func TestFullDeployFlow(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Server.Addr = ":0"
	cfg.Server.ReadTimeout = 30 * time.Second
	cfg.Server.WriteTimeout = 60 * time.Second
	cfg.Database.Driver = "sqlite"
	cfg.Database.DSN = filepath.Join(dir, "test.db")
	cfg.Database.MaxOpenConns = 5
	cfg.Database.MaxIdleConns = 2
	cfg.Auth.TokenTTL = time.Hour
	cfg.Auth.BootstrapAdmin.Username = "admin"
	cfg.Auth.BootstrapAdmin.Password = "admin12345"
	cfg.Plugins.Dir = filepath.Join("..", "..", "examples", "plugins")
	cfg.Plugins.Watch = false
	cfg.Executor.Mode = "fake"
	cfg.Executor.MaxParallelHosts = 8
	cfg.Security.MasterKeyFile = filepath.Join(dir, "master.key")

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()

	keyring, err := cryptoutil.LoadKeyring("", cfg.Security.MasterKeyFile)
	if err != nil {
		t.Fatalf("加载主密钥失败: %v", err)
	}
	st, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}

	authSvc := service.NewAuthService(st.Users, cfg, keyring)
	if _, err := authSvc.Bootstrap(ctx); err != nil {
		t.Fatalf("初始化管理员失败: %v", err)
	}
	credSvc := service.NewCredentialService(st.Credentials, st.Hosts, keyring)
	execFactory := executor.NewFactory(cfg)
	hostSvc := service.NewHostService(st.Hosts, credSvc, st.KnownHosts, execFactory, cfg)

	registry := plugin.NewRegistry(plugin.Options{
		Dir:             cfg.Plugins.Dir,
		PlatformVersion: "0.1.0",
		Logger:          logger,
	})
	loaded, err := registry.LoadAll()
	if err != nil {
		t.Fatalf("加载插件失败: %v", err)
	}
	pluginSvc := service.NewPluginService(registry, st.Plugins)
	if err := pluginSvc.Sync(ctx, loaded); err != nil {
		t.Fatalf("同步插件失败: %v", err)
	}

	m := metrics.New()
	bus := ws.NewBus(st, m, logger)
	runner := engine.NewRunner(st, execFactory, hostSvc, bus, 8, logger)
	clusterSvc := service.NewClusterService(st, pluginSvc, keyring)
	taskSvc := service.NewTaskService(st, clusterSvc, runner, bus)

	router := api.NewRouter(api.Deps{
		Config:      cfg,
		Store:       st,
		Auth:        authSvc,
		Hosts:       hostSvc,
		Credentials: credSvc,
		Plugins:     pluginSvc,
		Clusters:    clusterSvc,
		Tasks:       taskSvc,
		Hub:         ws.NewHub(bus),
		Metrics:     m,
		WebFS:       webfs.FS(),
		Version:     "test",
		StartedAt:   time.Now(),
	})

	srv := httptest.NewServer(router)
	defer func() {
		srv.Close()
		// 等待日志批量写入完成后再关闭连接，否则临时目录无法清理
		time.Sleep(300 * time.Millisecond)
		if sqlDB, derr := st.DB.DB(); derr == nil {
			_ = sqlDB.Close()
		}
	}()
	app := &testApp{base: srv.URL + "/api/v1"}

	// 1. 登录
	var login map[string]any
	if code := app.do(t, "POST", "/auth/login", map[string]string{
		"username": "admin", "password": "admin12345",
	}, &login); code != http.StatusOK {
		t.Fatalf("登录失败，状态码 %d", code)
	}
	token, _ := login["token"].(string)
	if token == "" {
		t.Fatal("登录未返回 token")
	}
	app.token = token

	// 2. 插件列表
	var pluginsResp struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if code := app.do(t, "GET", "/plugins", nil, &pluginsResp); code != http.StatusOK {
		t.Fatalf("查询插件失败: %d", code)
	}
	if len(pluginsResp.Items) != 5 {
		t.Fatalf("期望加载 5 个插件，实际 %d", len(pluginsResp.Items))
	}

	// 3. 创建凭据
	var cred map[string]any
	if code := app.do(t, "POST", "/credentials", map[string]any{
		"name": "it-cred", "type": "password", "username": "root", "secret": "Passw0rd!123",
	}, &cred); code != http.StatusCreated {
		t.Fatalf("创建凭据失败: %d", code)
	}
	credID := uint64(cred["id"].(float64))

	// 4. 创建 3 台主机并探测
	hostIDs := make([]uint64, 0, 3)
	for i := 1; i <= 3; i++ {
		var host map[string]any
		body := map[string]any{
			"name": fmt.Sprintf("it-node-%d", i), "ip": fmt.Sprintf("10.9.0.%d", i),
			"sshPort": 22, "sshUser": "root", "credentialId": credID,
			"sudoMode": "nopasswd", "knownHostsPolicy": "tofu",
		}
		if code := app.do(t, "POST", "/hosts", body, &host); code != http.StatusCreated {
			t.Fatalf("创建主机失败: %d", code)
		}
		id := uint64(host["id"].(float64))
		hostIDs = append(hostIDs, id)

		var probe map[string]any
		if code := app.do(t, "POST", fmt.Sprintf("/hosts/%d/probe", id), nil, &probe); code != http.StatusOK {
			t.Fatalf("探测主机失败: %d", code)
		}
		if probe["status"] != "reachable" {
			t.Fatalf("主机探测状态异常: %v", probe["status"])
		}
	}

	// 5. 创建 redis 哨兵实例
	var created struct {
		Cluster struct {
			Cluster struct {
				ID uint64 `json:"id"`
			} `json:"cluster"`
			Nodes []any `json:"nodes"`
		} `json:"cluster"`
	}
	createBody := map[string]any{
		"name":            "it-redis",
		"pluginName":      "redis",
		"pluginVersion":   "1.0.0",
		"topology":        "sentinel",
		"softwareVersion": "7.2.5",
		"hostIds":         hostIDs,
		"params": map[string]any{
			"installDir":     "/opt/redis",
			"dataDir":        "/data/redis",
			"password":       "Redis#2026Pass",
			"appendonly":     true,
			"sentinelQuorum": 2,
		},
	}
	if code := app.do(t, "POST", "/clusters", createBody, &created); code != http.StatusCreated {
		t.Fatalf("创建实例失败: %d", code)
	}
	clusterID := created.Cluster.Cluster.ID
	if clusterID == 0 {
		t.Fatal("实例 ID 为空")
	}
	if len(created.Cluster.Nodes) != 3 {
		t.Fatalf("期望 3 个节点，实际 %d", len(created.Cluster.Nodes))
	}

	// 6. 触发部署
	var taskResp struct {
		TaskID uint64 `json:"taskId"`
	}
	if code := app.do(t, "POST", fmt.Sprintf("/clusters/%d/tasks", clusterID), map[string]any{
		"type": "deploy",
	}, &taskResp); code != http.StatusAccepted {
		t.Fatalf("创建任务失败: %d", code)
	}

	// 7. 等待任务结束
	deadline := time.Now().Add(90 * time.Second)
	var status string
	for time.Now().Before(deadline) {
		var task map[string]any
		if code := app.do(t, "GET", fmt.Sprintf("/tasks/%d", taskResp.TaskID), nil, &task); code != http.StatusOK {
			t.Fatalf("查询任务失败: %d", code)
		}
		status, _ = task["status"].(string)
		if status == "succeeded" || status == "failed" || status == "canceled" {
			if status != "succeeded" {
				t.Fatalf("任务未成功: %s，错误: %v", status, task["errorMessage"])
			}
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if status != "succeeded" {
		t.Fatalf("任务超时未结束，最后状态: %s", status)
	}

	// 8. 校验步骤与日志
	var steps struct {
		Items []struct {
			Status     string `json:"status"`
			StepID     string `json:"stepId"`
			SkipReason string `json:"skipReason"`
		} `json:"items"`
	}
	if code := app.do(t, "GET", fmt.Sprintf("/tasks/%d/steps", taskResp.TaskID), nil, &steps); code != http.StatusOK {
		t.Fatalf("查询步骤失败: %d", code)
	}
	if len(steps.Items) == 0 {
		t.Fatal("步骤记录为空")
	}
	for _, s := range steps.Items {
		if s.Status != "succeeded" && s.Status != "skipped" {
			t.Fatalf("步骤 %s 状态异常: %s", s.StepID, s.Status)
		}
	}

	var logs struct {
		Items  []map[string]any `json:"items"`
		MaxSeq int64            `json:"maxSeq"`
	}
	if code := app.do(t, "GET", fmt.Sprintf("/tasks/%d/logs?limit=50", taskResp.TaskID), nil, &logs); code != http.StatusOK {
		t.Fatalf("查询日志失败: %d", code)
	}
	if len(logs.Items) == 0 {
		t.Fatal("任务日志为空")
	}

	// 9. 实例状态应更新为 running
	var clusterView struct {
		Cluster struct {
			Status string `json:"status"`
		} `json:"cluster"`
	}
	if code := app.do(t, "GET", fmt.Sprintf("/clusters/%d", clusterID), nil, &clusterView); code != http.StatusOK {
		t.Fatalf("查询实例失败: %d", code)
	}
	if clusterView.Cluster.Status != "running" {
		t.Fatalf("实例状态应为 running，实际 %s", clusterView.Cluster.Status)
	}
}
