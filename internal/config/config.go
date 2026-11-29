// Package config 负责配置加载、默认值与基础校验。
package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config 是平台的全部配置。
type Config struct {
	Server   ServerConfig   `mapstructure:"server"`
	Database DatabaseConfig `mapstructure:"database"`
	Auth     AuthConfig     `mapstructure:"auth"`
	Plugins  PluginsConfig  `mapstructure:"plugins"`
	Executor ExecutorConfig `mapstructure:"executor"`
	Log      LogConfig      `mapstructure:"log"`
	Security SecurityConfig `mapstructure:"security"`
}

type ServerConfig struct {
	Addr         string        `mapstructure:"addr"`
	ReadTimeout  time.Duration `mapstructure:"readTimeout"`
	WriteTimeout time.Duration `mapstructure:"writeTimeout"`
	CorsOrigins  []string      `mapstructure:"corsOrigins"`
}

type DatabaseConfig struct {
	Driver       string `mapstructure:"driver"`
	DSN          string `mapstructure:"dsn"`
	MaxOpenConns int    `mapstructure:"maxOpenConns"`
	MaxIdleConns int    `mapstructure:"maxIdleConns"`
}

type AuthConfig struct {
	JWTSecret      string        `mapstructure:"jwtSecret"`
	TokenTTL       time.Duration `mapstructure:"tokenTTL"`
	BootstrapAdmin AdminConfig   `mapstructure:"bootstrapAdmin"`
}

type AdminConfig struct {
	Username string `mapstructure:"username"`
	Password string `mapstructure:"password"`
}

type PluginsConfig struct {
	// Dir 是外部插件目录，可覆盖内置的同名同版本插件。
	Dir     string        `mapstructure:"dir"`
	Watch   bool          `mapstructure:"watch"`
	Builtin BuiltinConfig `mapstructure:"builtin"`
	Trust   TrustConfig   `mapstructure:"trust"`
}

// BuiltinConfig 控制随二进制分发的内置插件。
type BuiltinConfig struct {
	// Enabled 为 true 时，启动会把内嵌插件同步到磁盘并参与加载。
	Enabled bool `mapstructure:"enabled"`
	// Dir 为落盘目录，为空时使用 <plugins.dir>/_builtin。
	Dir string `mapstructure:"dir"`
}

type TrustConfig struct {
	Enabled       bool   `mapstructure:"enabled"`
	PublicKeyFile string `mapstructure:"publicKeyFile"`
	RequireSums   bool   `mapstructure:"requireChecksums"`
}

type ExecutorConfig struct {
	Mode               string        `mapstructure:"mode"`
	MaxParallelHosts   int           `mapstructure:"maxParallelHosts"`
	MaxConcurrentTasks int           `mapstructure:"maxConcurrentTasks"`
	DefaultTimeout     time.Duration `mapstructure:"defaultTimeout"`
	SSH                SSHConfig     `mapstructure:"ssh"`
	Fake               FakeConfig    `mapstructure:"fake"`
}

type SSHConfig struct {
	ConnectTimeout   time.Duration `mapstructure:"connectTimeout"`
	Keepalive        time.Duration `mapstructure:"keepalive"`
	MaxConnPerHost   int           `mapstructure:"maxConnPerHost"`
	IdleTimeout      time.Duration `mapstructure:"idleTimeout"`
	MaxOutputBytes   int64         `mapstructure:"maxOutputBytes"`
	KnownHostsStrict bool          `mapstructure:"knownHostsStrict"`
}

type FakeConfig struct {
	// Latency 模拟每条命令的执行耗时，0 表示立即返回。
	Latency time.Duration `mapstructure:"latency"`
	// Seed 控制假执行器的确定性，便于测试复现。
	Seed int64 `mapstructure:"seed"`
}

type LogConfig struct {
	Level           string `mapstructure:"level"`
	Format          string `mapstructure:"format"`
	PersistDebug    bool   `mapstructure:"persistDebug"`
	MaxTaskLogBytes int64  `mapstructure:"maxTaskLogBytes"`
}

type SecurityConfig struct {
	MasterKeyEnv       string `mapstructure:"masterKeyEnv"`
	MasterKeyFile      string `mapstructure:"masterKeyFile"`
	AuditRetentionDays int    `mapstructure:"auditRetentionDays"`
	LogRetentionDays   int    `mapstructure:"logRetentionDays"`
}

// Load 读取配置文件（可选）并合并环境变量。
func Load(path string) (*Config, error) {
	v := viper.New()
	v.SetConfigType("yaml")
	setDefaults(v)

	if path != "" {
		v.SetConfigFile(path)
		if err := v.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("解析配置失败: %w", err)
	}

	applyEnvOverrides(&cfg)

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("server.addr", ":8080")
	v.SetDefault("server.readTimeout", 30*time.Second)
	v.SetDefault("server.writeTimeout", 60*time.Second)
	v.SetDefault("server.corsOrigins", []string{"http://localhost:5173", "http://127.0.0.1:5173"})

	v.SetDefault("database.driver", "sqlite")
	v.SetDefault("database.dsn", "./data/mwdeploy.db")
	v.SetDefault("database.maxOpenConns", 20)
	v.SetDefault("database.maxIdleConns", 5)

	v.SetDefault("auth.tokenTTL", 8*time.Hour)
	v.SetDefault("auth.bootstrapAdmin.username", "admin")

	v.SetDefault("plugins.dir", "./data/plugins")
	v.SetDefault("plugins.watch", true)
	v.SetDefault("plugins.builtin.enabled", true)
	v.SetDefault("plugins.builtin.dir", "")
	v.SetDefault("plugins.trust.enabled", false)
	v.SetDefault("plugins.trust.requireChecksums", false)

	v.SetDefault("executor.mode", "ssh")
	v.SetDefault("executor.maxParallelHosts", 20)
	v.SetDefault("executor.maxConcurrentTasks", 4)
	v.SetDefault("executor.defaultTimeout", 300*time.Second)
	v.SetDefault("executor.ssh.connectTimeout", 10*time.Second)
	v.SetDefault("executor.ssh.keepalive", 30*time.Second)
	v.SetDefault("executor.ssh.maxConnPerHost", 3)
	v.SetDefault("executor.ssh.idleTimeout", 5*time.Minute)
	v.SetDefault("executor.ssh.maxOutputBytes", 1<<20)

	v.SetDefault("log.level", "info")
	v.SetDefault("log.format", "text")
	v.SetDefault("log.persistDebug", false)
	v.SetDefault("log.maxTaskLogBytes", 2<<20)

	v.SetDefault("security.masterKeyEnv", "MWDEPLOY_MASTER_KEY")
	v.SetDefault("security.masterKeyFile", "./data/master.key")
	v.SetDefault("security.auditRetentionDays", 180)
	v.SetDefault("security.logRetentionDays", 30)
}

func applyEnvOverrides(cfg *Config) {
	overrideString(&cfg.Server.Addr, "MWDEPLOY_SERVER_ADDR")
	overrideString(&cfg.Database.Driver, "MWDEPLOY_DATABASE_DRIVER")
	overrideString(&cfg.Database.DSN, "MWDEPLOY_DATABASE_DSN")
	overrideString(&cfg.Plugins.Dir, "MWDEPLOY_PLUGINS_DIR")
	overrideString(&cfg.Plugins.Builtin.Dir, "MWDEPLOY_PLUGINS_BUILTIN_DIR")
	if v, ok := os.LookupEnv("MWDEPLOY_PLUGINS_BUILTIN_ENABLED"); ok {
		cfg.Plugins.Builtin.Enabled = v == "1" || strings.EqualFold(v, "true")
	}
	overrideString(&cfg.Executor.Mode, "MWDEPLOY_EXECUTOR_MODE")
	overrideString(&cfg.Log.Level, "MWDEPLOY_LOG_LEVEL")
	overrideString(&cfg.Auth.JWTSecret, "MWDEPLOY_JWT_SECRET")
	overrideString(&cfg.Security.MasterKeyEnv, "MWDEPLOY_MASTER_KEY_ENV")
	overrideString(&cfg.Security.MasterKeyFile, "MWDEPLOY_MASTER_KEY_FILE")
	overrideString(&cfg.Auth.BootstrapAdmin.Password, "MWDEPLOY_ADMIN_PASSWORD")
}

func overrideString(dst *string, env string) {
	if v := strings.TrimSpace(os.Getenv(env)); v != "" {
		*dst = v
	}
}

// Validate 校验配置的合法性。
func (c *Config) Validate() error {
	if c.Server.Addr == "" {
		return fmt.Errorf("server.addr 不能为空")
	}
	switch c.Database.Driver {
	case "sqlite", "mysql":
	default:
		return fmt.Errorf("database.driver 仅支持 sqlite 或 mysql，当前为 %q", c.Database.Driver)
	}
	if c.Database.DSN == "" {
		return fmt.Errorf("database.dsn 不能为空")
	}
	switch c.Executor.Mode {
	case "ssh", "fake":
	default:
		return fmt.Errorf("executor.mode 仅支持 ssh 或 fake，当前为 %q", c.Executor.Mode)
	}
	if c.Executor.MaxParallelHosts <= 0 {
		c.Executor.MaxParallelHosts = 20
	}
	if c.Executor.MaxConcurrentTasks <= 0 {
		c.Executor.MaxConcurrentTasks = 4
	}
	if c.Plugins.Dir == "" {
		return fmt.Errorf("plugins.dir 不能为空")
	}
	return nil
}

// IsFake 返回是否使用假执行器。
func (c *Config) IsFake() bool { return c.Executor.Mode == "fake" }
