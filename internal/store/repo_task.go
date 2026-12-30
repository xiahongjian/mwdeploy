package store

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// TaskRepo 任务与步骤执行仓储。
type TaskRepo struct{ db *gorm.DB }

// DeleteByCluster 删除实例下的全部任务及其步骤与日志（删除实例时级联清理）。
func (r *TaskRepo) DeleteByCluster(ctx context.Context, clusterID uint64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ids []uint64
		if err := tx.Model(&Task{}).Where("cluster_id = ?", clusterID).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := tx.Where("task_id IN ?", ids).Delete(&TaskLog{}).Error; err != nil {
			return err
		}
		if err := tx.Where("task_id IN ?", ids).Delete(&StepExecution{}).Error; err != nil {
			return err
		}
		return tx.Where("cluster_id = ?", clusterID).Delete(&Task{}).Error
	})
}

// Delete 删除任务及其步骤执行记录与日志，并解除与实例、子任务的关联。
func (r *TaskRepo) Delete(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("task_id = ?", id).Delete(&TaskLog{}).Error; err != nil {
			return err
		}
		if err := tx.Where("task_id = ?", id).Delete(&StepExecution{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&Task{}).Where("parent_task_id = ?", id).
			Update("parent_task_id", 0).Error; err != nil {
			return err
		}
		if err := tx.Model(&Cluster{}).Where("last_task_id = ?", id).
			Update("last_task_id", 0).Error; err != nil {
			return err
		}
		return tx.Delete(&Task{}, id).Error
	})
}

// TaskQuery 是任务列表查询条件。
type TaskQuery struct {
	ClusterID uint64
	Status    string
	Type      string
	Page      int
	PageSize  int
}

func (r *TaskRepo) Create(ctx context.Context, t *Task) error {
	return r.db.WithContext(ctx).Create(t).Error
}

func (r *TaskRepo) Update(ctx context.Context, t *Task) error {
	return r.db.WithContext(ctx).Save(t).Error
}

func (r *TaskRepo) Get(ctx context.Context, id uint64) (*Task, error) {
	var t Task
	if err := r.db.WithContext(ctx).First(&t, id).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *TaskRepo) List(ctx context.Context, q TaskQuery) ([]Task, int64, error) {
	tx := r.db.WithContext(ctx).Model(&Task{})
	if q.ClusterID > 0 {
		tx = tx.Where("cluster_id = ?", q.ClusterID)
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.Type != "" {
		tx = tx.Where("type = ?", q.Type)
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
	var items []Task
	err := tx.Order("id desc").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&items).Error
	return items, total, err
}

// RunningByCluster 返回该集群正在执行的任务。
func (r *TaskRepo) RunningByCluster(ctx context.Context, clusterID uint64) (*Task, error) {
	var t Task
	err := r.db.WithContext(ctx).
		Where("cluster_id = ? AND status IN ?", clusterID, []string{TaskStatusPending, TaskStatusRunning, TaskStatusCanceling}).
		Order("id desc").First(&t).Error
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// MarkInterrupted 把进程重启后残留的运行中任务标记为失败。
func (r *TaskRepo) MarkInterrupted(ctx context.Context) (int64, error) {
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&Task{}).
		Where("status IN ?", []string{TaskStatusRunning, TaskStatusCanceling}).
		Updates(map[string]any{
			"status":        TaskStatusFailed,
			"error_code":    "interrupted",
			"error_message": "平台进程重启，任务被中断",
			"finished_at":   now,
		})
	return res.RowsAffected, res.Error
}

func (r *TaskRepo) CountByStatus(ctx context.Context, statuses ...string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&Task{}).Where("status IN ?", statuses).Count(&n).Error
	return n, err
}

func (r *TaskRepo) CountFailedSince(ctx context.Context, since time.Time) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&Task{}).
		Where("status = ? AND created_at >= ?", TaskStatusFailed, since).Count(&n).Error
	return n, err
}

// ---- 步骤执行 ----

func (r *TaskRepo) CreateSteps(ctx context.Context, steps []StepExecution) error {
	if len(steps) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).CreateInBatches(&steps, 100).Error
}

func (r *TaskRepo) UpdateStep(ctx context.Context, s *StepExecution) error {
	return r.db.WithContext(ctx).Save(s).Error
}

// CancelUnfinishedSteps 把任务下未完成的步骤标记为已取消。
func (r *TaskRepo) CancelUnfinishedSteps(ctx context.Context, taskID uint64) error {
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Model(&StepExecution{}).
		Where("task_id = ? AND status IN ?", taskID,
			[]string{StepStatusPending, StepStatusRunning, StepStatusRetrying}).
		Updates(map[string]any{
			"status":        StepStatusCanceled,
			"error_code":    "canceled",
			"error_message": "任务已取消",
			"finished_at":   &now,
		}).Error
}

func (r *TaskRepo) ListSteps(ctx context.Context, taskID uint64) ([]StepExecution, error) {
	var items []StepExecution
	err := r.db.WithContext(ctx).Where("task_id = ?", taskID).
		Order("id asc").Find(&items).Error
	return items, err
}

// ---- 日志 ----

func (r *TaskRepo) AppendLogs(ctx context.Context, logs []TaskLog) error {
	if len(logs) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).CreateInBatches(&logs, 200).Error
}

// ListLogs 按 seq 升序返回日志。
func (r *TaskRepo) ListLogs(ctx context.Context, taskID uint64, afterSeq int64, limit int) ([]TaskLog, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	var items []TaskLog
	err := r.db.WithContext(ctx).
		Where("task_id = ? AND seq > ?", taskID, afterSeq).
		Order("seq asc").Limit(limit).Find(&items).Error
	return items, err
}

// MaxSeq 返回任务当前最大日志序号。
func (r *TaskRepo) MaxSeq(ctx context.Context, taskID uint64) (int64, error) {
	var seq int64
	err := r.db.WithContext(ctx).Model(&TaskLog{}).
		Where("task_id = ?", taskID).
		Select("COALESCE(MAX(seq), 0)").Scan(&seq).Error
	return seq, err
}

// TaskStatusCount 是某状态的任务计数。
type TaskStatusCount struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

// TaskStatusCounts 统计各状态任务数量；since 非零时只统计该时间之后创建的任务。
func (r *TaskRepo) TaskStatusCounts(ctx context.Context, since time.Time) ([]TaskStatusCount, error) {
	tx := r.db.WithContext(ctx).Model(&Task{}).Select("status, COUNT(*) AS count").Group("status")
	if !since.IsZero() {
		tx = tx.Where("created_at >= ?", since)
	}
	var out []TaskStatusCount
	err := tx.Scan(&out).Error
	return out, err
}

// SlowStep 是慢步骤 Top N 的一条记录。
type SlowStep struct {
	ID         uint64    `json:"id"`
	TaskID     uint64    `json:"taskId"`
	Phase      string    `json:"phase"`
	StepID     string    `json:"stepId"`
	StepName   string    `json:"stepName"`
	HostID     uint64    `json:"hostId"`
	Status     string    `json:"status"`
	DurationMS int64     `json:"durationMs"`
	StartedAt  *time.Time `json:"startedAt"`
}

// SlowSteps 按耗时降序返回前 limit 条步骤执行记录。
func (r *TaskRepo) SlowSteps(ctx context.Context, limit int) ([]SlowStep, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	var out []SlowStep
	err := r.db.WithContext(ctx).Model(&StepExecution{}).
		Select("id, task_id, phase, step_id, step_name, host_id, status, duration_ms, started_at").
		Where("duration_ms > 0").Order("duration_ms desc").Limit(limit).Scan(&out).Error
	return out, err
}

// PurgeLogsBefore 清理过期日志。
func (r *TaskRepo) PurgeLogsBefore(ctx context.Context, before time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Where("ts < ?", before).Delete(&TaskLog{})
	return res.RowsAffected, res.Error
}
