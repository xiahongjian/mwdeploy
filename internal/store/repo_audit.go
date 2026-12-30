package store

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// AuditRepo 审计日志仓储。
type AuditRepo struct{ db *gorm.DB }

// AuditQuery 审计查询条件。
type AuditQuery struct {
	Action    string
	ActorName string
	From      *time.Time
	To        *time.Time
	Page      int
	PageSize  int
}

func (r *AuditRepo) Create(ctx context.Context, a *AuditLog) error {
	return r.db.WithContext(ctx).Create(a).Error
}

func (r *AuditRepo) List(ctx context.Context, q AuditQuery) ([]AuditLog, int64, error) {
	tx := r.db.WithContext(ctx).Model(&AuditLog{})
	if q.Action != "" {
		tx = tx.Where("action = ?", q.Action)
	}
	if q.ActorName != "" {
		tx = tx.Where("actor_name = ?", q.ActorName)
	}
	if q.From != nil {
		tx = tx.Where("created_at >= ?", *q.From)
	}
	if q.To != nil {
		tx = tx.Where("created_at <= ?", *q.To)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 || q.PageSize > 200 {
		q.PageSize = 20
	}
	var items []AuditLog
	err := tx.Order("id desc").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&items).Error
	return items, total, err
}

// Actions 返回审计动作去重列表。
func (r *AuditRepo) Actions(ctx context.Context) ([]string, error) {
	var actions []string
	err := r.db.WithContext(ctx).Model(&AuditLog{}).
		Distinct("action").Order("action asc").Pluck("action", &actions).Error
	return actions, err
}

// PurgeBefore 删除指定时间之前的审计日志。
func (r *AuditRepo) PurgeBefore(ctx context.Context, t time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Where("created_at < ?", t).Delete(&AuditLog{})
	return res.RowsAffected, res.Error
}
