package store

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PluginRepo 插件注册信息仓储。
type PluginRepo struct{ db *gorm.DB }

func (r *PluginRepo) Upsert(ctx context.Context, p *Plugin) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "name"}, {Name: "version"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"api_version", "display_name", "category", "path", "manifest_hash",
			"status", "error_json", "software_versions", "topologies", "loaded_at", "updated_at",
		}),
	}).Create(p).Error
}

func (r *PluginRepo) List(ctx context.Context) ([]Plugin, error) {
	var list []Plugin
	err := r.db.WithContext(ctx).Order("name asc, version desc").Find(&list).Error
	return list, err
}

func (r *PluginRepo) Get(ctx context.Context, name, version string) (*Plugin, error) {
	var p Plugin
	if err := r.db.WithContext(ctx).Where("name = ? AND version = ?", name, version).First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// MarkRemoved 把不在给定 key 集合中的插件标记为 removed。
func (r *PluginRepo) MarkRemoved(ctx context.Context, keep map[string]bool) error {
	var list []Plugin
	if err := r.db.WithContext(ctx).Find(&list).Error; err != nil {
		return err
	}
	for _, p := range list {
		if keep[p.Name+"@"+p.Version] {
			continue
		}
		if p.Status == PluginStatusRemoved {
			continue
		}
		if err := r.db.WithContext(ctx).Model(&Plugin{}).
			Where("id = ?", p.ID).Update("status", PluginStatusRemoved).Error; err != nil {
			return err
		}
	}
	return nil
}

// CountByStatus 统计某状态插件数量。
func (r *PluginRepo) CountByStatus(ctx context.Context, status string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&Plugin{}).Where("status = ?", status).Count(&n).Error
	return n, err
}
