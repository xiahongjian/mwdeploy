package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/config"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// StartRetentionLoop 按配置定期清理过期审计日志与任务日志，直到 ctx 取消。
// 保留天数 <= 0 时跳过对应类型的清理。
func StartRetentionLoop(ctx context.Context, st *store.Store, cfg config.SecurityConfig, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	interval := 6 * time.Hour
	run := func() {
		now := time.Now().UTC()
		if cfg.AuditRetentionDays > 0 {
			before := now.AddDate(0, 0, -cfg.AuditRetentionDays)
			if n, err := st.Audits.PurgeBefore(ctx, before); err != nil {
				logger.Warn("清理过期审计日志失败", "error", err)
			} else if n > 0 {
				logger.Info("已清理过期审计日志", "count", n, "before", before.Format(time.RFC3339))
			}
		}
		if cfg.LogRetentionDays > 0 {
			before := now.AddDate(0, 0, -cfg.LogRetentionDays)
			if n, err := st.Tasks.PurgeLogsBefore(ctx, before); err != nil {
				logger.Warn("清理过期任务日志失败", "error", err)
			} else if n > 0 {
				logger.Info("已清理过期任务日志", "count", n, "before", before.Format(time.RFC3339))
			}
		}
	}
	run()
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}
