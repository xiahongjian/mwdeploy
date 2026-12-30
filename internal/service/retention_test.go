package service

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/config"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// TestRetentionPurge 验证保留策略按天数清理过期审计与任务日志。
func TestRetentionPurge(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Driver = "sqlite"
	cfg.Database.DSN = filepath.Join(dir, "retention.db")
	cfg.Database.MaxOpenConns = 3
	cfg.Database.MaxIdleConns = 1

	st, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	if raw, derr := st.DB.DB(); derr == nil {
		t.Cleanup(func() { _ = raw.Close() })
	}
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.AddDate(0, 0, -40)
	recent := now.AddDate(0, 0, -1)

	for _, ts := range []time.Time{old, recent} {
		if err := st.Audits.Create(ctx, &store.AuditLog{Action: "POST /x", ActorName: "admin", CreatedAt: ts}); err != nil {
			t.Fatal(err)
		}
		if err := st.Tasks.AppendLogs(ctx, []store.TaskLog{{TaskID: 1, Seq: 1, TS: ts, Line: "hello"}}); err != nil {
			t.Fatal(err)
		}
	}

	sec := config.SecurityConfig{AuditRetentionDays: 30, LogRetentionDays: 7}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	StartRetentionLoop(ctx, st, sec, logger)

	_, totalAudits, err := st.Audits.List(ctx, store.AuditQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if totalAudits != 1 {
		t.Fatalf("过期审计应被清理，剩 1 条，实际 %d", totalAudits)
	}
	logs, err := st.Tasks.ListLogs(ctx, 1, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || !logs[0].TS.Equal(recent) {
		t.Fatalf("过期任务日志应被清理，保留最近 1 条，实际 %+v", logs)
	}
}
