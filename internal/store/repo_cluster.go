package store

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// ClusterRepo 集群实仓储。
type ClusterRepo struct{ db *gorm.DB }

// ClusterQuery 是集群列表查询条件。
type ClusterQuery struct {
	Keyword    string
	Status     string
	PluginName string
	Page       int
	PageSize   int
}

func (r *ClusterRepo) Create(ctx context.Context, c *Cluster) error {
	return r.db.WithContext(ctx).Create(c).Error
}

func (r *ClusterRepo) Update(ctx context.Context, c *Cluster) error {
	return r.db.WithContext(ctx).Save(c).Error
}

func (r *ClusterRepo) Get(ctx context.Context, id uint64) (*Cluster, error) {
	var c Cluster
	if err := r.db.WithContext(ctx).First(&c, id).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *ClusterRepo) GetByName(ctx context.Context, name string) (*Cluster, error) {
	var c Cluster
	if err := r.db.WithContext(ctx).Where("name = ?", name).First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *ClusterRepo) List(ctx context.Context, q ClusterQuery) ([]Cluster, int64, error) {
	tx := r.db.WithContext(ctx).Model(&Cluster{})
	if q.Keyword != "" {
		tx = tx.Where("name LIKE ?", "%"+q.Keyword+"%")
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.PluginName != "" {
		tx = tx.Where("plugin_name = ?", q.PluginName)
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
	var items []Cluster
	err := tx.Order("id desc").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&items).Error
	return items, total, err
}

func (r *ClusterRepo) Delete(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Delete(&Cluster{}, id).Error
}

// UpdateStatus 更新集群状态。
func (r *ClusterRepo) UpdateStatus(ctx context.Context, id uint64, status string) error {
	return r.db.WithContext(ctx).Model(&Cluster{}).Where("id = ?", id).Update("status", status).Error
}

// UpdateHealth 写入实例最近一次健康校验快照。
func (r *ClusterRepo) UpdateHealth(ctx context.Context, id uint64, snapshot string, at time.Time) error {
	return r.db.WithContext(ctx).Model(&Cluster{}).Where("id = ?", id).
		Updates(map[string]any{"health_json": snapshot, "health_at": at}).Error
}

// SetLastTask 记录最近任务。
func (r *ClusterRepo) SetLastTask(ctx context.Context, id, taskID uint64, status string) error {
	return r.db.WithContext(ctx).Model(&Cluster{}).Where("id = ?", id).
		Updates(map[string]any{"last_task_id": taskID, "status": status}).Error
}

// ReplaceNodes 覆盖写入集群节点。
func (r *ClusterRepo) ReplaceNodes(ctx context.Context, clusterID uint64, nodes []ClusterNode) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("cluster_id = ?", clusterID).Delete(&ClusterNode{}).Error; err != nil {
			return err
		}
		if len(nodes) == 0 {
			return nil
		}
		for i := range nodes {
			nodes[i].ClusterID = clusterID
		}
		return tx.Create(&nodes).Error
	})
}

func (r *ClusterRepo) ListNodes(ctx context.Context, clusterID uint64) ([]ClusterNode, error) {
	var nodes []ClusterNode
	err := r.db.WithContext(ctx).Where("cluster_id = ?", clusterID).Order("node_index asc").Find(&nodes).Error
	return nodes, err
}

// CountByHost 统计引用该主机的集群节点数。
func (r *ClusterRepo) CountByHost(ctx context.Context, hostID uint64) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&ClusterNode{}).Where("host_id = ?", hostID).Count(&n).Error
	return n, err
}

func (r *ClusterRepo) CountByStatus(ctx context.Context, status string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&Cluster{}).Where("status = ?", status).Count(&n).Error
	return n, err
}

func (r *ClusterRepo) Count(ctx context.Context) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&Cluster{}).Count(&n).Error
	return n, err
}
