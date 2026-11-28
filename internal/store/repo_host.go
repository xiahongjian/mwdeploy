package store

import (
	"context"

	"gorm.io/gorm"
)

// HostRepo 主机仓储。
type HostRepo struct{ db *gorm.DB }

// HostQuery 是主机列表查询条件。
type HostQuery struct {
	Keyword  string
	Status   string
	Label    string
	Disabled *bool
	Page     int
	PageSize int
}

func (r *HostRepo) Create(ctx context.Context, h *Host) error {
	return r.db.WithContext(ctx).Create(h).Error
}

func (r *HostRepo) Update(ctx context.Context, h *Host) error {
	return r.db.WithContext(ctx).Save(h).Error
}

func (r *HostRepo) Get(ctx context.Context, id uint64) (*Host, error) {
	var h Host
	if err := r.db.WithContext(ctx).First(&h, id).Error; err != nil {
		return nil, err
	}
	return &h, nil
}

func (r *HostRepo) GetByIP(ctx context.Context, ip string) (*Host, error) {
	var h Host
	if err := r.db.WithContext(ctx).Where("ip = ?", ip).First(&h).Error; err != nil {
		return nil, err
	}
	return &h, nil
}

func (r *HostRepo) List(ctx context.Context, q HostQuery) ([]Host, int64, error) {
	tx := r.db.WithContext(ctx).Model(&Host{})
	if q.Keyword != "" {
		like := "%" + q.Keyword + "%"
		tx = tx.Where("name LIKE ? OR ip LIKE ? OR hostname LIKE ?", like, like, like)
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.Label != "" {
		tx = tx.Where("labels LIKE ?", "%"+q.Label+"%")
	}
	if q.Disabled != nil {
		tx = tx.Where("disabled = ?", *q.Disabled)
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
	var items []Host
	err := tx.Order("id asc").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&items).Error
	return items, total, err
}

// ListAll 返回全部未删除主机（供 Planner 使用）。
func (r *HostRepo) ListAll(ctx context.Context) ([]Host, error) {
	var items []Host
	err := r.db.WithContext(ctx).Where("disabled = ?", false).Order("id asc").Find(&items).Error
	return items, err
}

func (r *HostRepo) ListByIDs(ctx context.Context, ids []uint64) ([]Host, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var items []Host
	err := r.db.WithContext(ctx).Where("id IN ?", ids).Order("id asc").Find(&items).Error
	return items, err
}

func (r *HostRepo) CountByCredential(ctx context.Context, credentialID uint64) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&Host{}).Where("credential_id = ?", credentialID).Count(&n).Error
	return n, err
}

func (r *HostRepo) CountByStatus(ctx context.Context, status string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&Host{}).Where("status = ? AND disabled = ?", status, false).Count(&n).Error
	return n, err
}

func (r *HostRepo) Delete(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Delete(&Host{}, id).Error
}
