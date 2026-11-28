package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/mwdeploy/mwdeploy/internal/config"
)

// ErrNotFound 表示记录不存在。
var ErrNotFound = gorm.ErrRecordNotFound

// Store 聚合数据库连接与各领域仓储。
type Store struct {
	DB          *gorm.DB
	Users       *UserRepo
	Audits      *AuditRepo
	Settings    *SettingRepo
	Credentials *CredentialRepo
	Hosts       *HostRepo
	KnownHosts  *KnownHostRepo
	Plugins     *PluginRepo
	Clusters    *ClusterRepo
	Tasks       *TaskRepo
}

// Open 建立数据库连接并完成迁移。
func Open(cfg *config.Config) (*Store, error) {
	gdb, err := openDB(cfg)
	if err != nil {
		return nil, err
	}
	if err := Migrate(gdb); err != nil {
		return nil, err
	}
	s := &Store{DB: gdb}
	s.Users = &UserRepo{db: gdb}
	s.Audits = &AuditRepo{db: gdb}
	s.Settings = &SettingRepo{db: gdb}
	s.Credentials = &CredentialRepo{db: gdb}
	s.Hosts = &HostRepo{db: gdb}
	s.KnownHosts = &KnownHostRepo{db: gdb}
	s.Plugins = &PluginRepo{db: gdb}
	s.Clusters = &ClusterRepo{db: gdb}
	s.Tasks = &TaskRepo{db: gdb}
	return s, nil
}

func openDB(cfg *config.Config) (*gorm.DB, error) {
	var dial gorm.Dialector
	switch cfg.Database.Driver {
	case "mysql":
		dial = mysql.Open(cfg.Database.DSN)
	default:
		dsn, err := prepareSQLiteDSN(cfg.Database.DSN)
		if err != nil {
			return nil, err
		}
		dial = sqlite.Open(dsn)
	}

	gormCfg := &gorm.Config{
		Logger:  logger.Default.LogMode(logger.Warn),
		NowFunc: func() time.Time { return time.Now().UTC() },
	}
	gdb, err := gorm.Open(dial, gormCfg)
	if err != nil {
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}

	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库句柄失败: %w", err)
	}
	maxOpen := cfg.Database.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = 20
	}
	maxIdle := cfg.Database.MaxIdleConns
	if maxIdle <= 0 {
		maxIdle = 5
	}
	sqlDB.SetMaxOpenConns(maxOpen)
	sqlDB.SetMaxIdleConns(maxIdle)
	sqlDB.SetConnMaxLifetime(time.Hour)

	if cfg.Database.Driver == "sqlite" {
		// 单连接写入可避免 SQLite 的写锁竞争
		sqlDB.SetMaxOpenConns(1)
	}
	return gdb, nil
}

func prepareSQLiteDSN(dsn string) (string, error) {
	path := dsn
	if strings.HasPrefix(path, "file:") {
		path = strings.TrimPrefix(path, "file:")
	}
	if idx := strings.IndexAny(path, "?"); idx >= 0 {
		path = path[:idx]
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return "", fmt.Errorf("创建数据库目录 %s 失败: %w", dir, err)
		}
	}
	if strings.Contains(dsn, "?") {
		return dsn, nil
	}
	return dsn + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", nil
}

// Migrate 执行自动迁移。
func Migrate(db *gorm.DB) error {
	models := []any{
		&User{}, &Credential{}, &Host{}, &KnownHost{},
		&Plugin{}, &Cluster{}, &ClusterNode{},
		&Task{}, &StepExecution{}, &TaskLog{},
		&AuditLog{}, &Setting{},
	}
	if err := db.AutoMigrate(models...); err != nil {
		return fmt.Errorf("数据库迁移失败: %w", err)
	}
	return nil
}

// IsNotFound 判断是否为记录不存在。
func IsNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
