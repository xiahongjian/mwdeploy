package store

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// KnownHostRepo 主机密钥仓储。
type KnownHostRepo struct{ db *gorm.DB }

func (r *KnownHostRepo) ListByHost(ctx context.Context, hostID uint64) ([]KnownHost, error) {
	var list []KnownHost
	err := r.db.WithContext(ctx).Where("host_id = ?", hostID).Find(&list).Error
	return list, err
}

func (r *KnownHostRepo) Upsert(ctx context.Context, k *KnownHost) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "host_id"}, {Name: "key_type"}},
		DoUpdates: clause.AssignmentColumns([]string{"fingerprint", "public_key"}),
	}).Create(k).Error
}

func (r *KnownHostRepo) DeleteByHost(ctx context.Context, hostID uint64) error {
	return r.db.WithContext(ctx).Where("host_id = ?", hostID).Delete(&KnownHost{}).Error
}
