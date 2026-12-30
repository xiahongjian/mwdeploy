package service

import (
	"context"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/store"
)

// TaskStatusCount 与 store 对齐。
type TaskStatusCount = store.TaskStatusCount

// SlowStep 与 store 对齐。
type SlowStep = store.SlowStep

// ObservabilitySummary 是可观测性汇总响应。
type ObservabilitySummary struct {
	WindowDays  int               `json:"windowDays"`
	Total       int64             `json:"total"`
	Succeeded   int64             `json:"succeeded"`
	Failed      int64             `json:"failed"`
	Canceled    int64             `json:"canceled"`
	SuccessRate float64           `json:"successRate"` // 终态任务中成功占比（0-100）
	ByStatus    []TaskStatusCount `json:"byStatus"`
	SlowSteps   []SlowStep        `json:"slowSteps"`
}

// Summary 统计任务成功率与慢步骤 Top N。
func (s *TaskService) Summary(ctx context.Context, days, topN int) (*ObservabilitySummary, error) {
	if days <= 0 || days > 365 {
		days = 30
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	counts, err := s.store.Tasks.TaskStatusCounts(ctx, since)
	if err != nil {
		return nil, err
	}
	sum := &ObservabilitySummary{
		WindowDays: days,
		ByStatus:   counts,
	}
	var terminal, succ int64
	for _, c := range counts {
		sum.Total += c.Count
		switch c.Status {
		case store.TaskStatusSucceeded:
			succ += c.Count
			sum.Succeeded += c.Count
		case store.TaskStatusFailed, store.TaskStatusPartial:
			sum.Failed += c.Count
		case store.TaskStatusCanceled:
			sum.Canceled += c.Count
		}
		if c.Status == store.TaskStatusSucceeded || c.Status == store.TaskStatusFailed ||
			c.Status == store.TaskStatusPartial || c.Status == store.TaskStatusCanceled {
			terminal += c.Count
		}
	}
	if terminal > 0 {
		sum.SuccessRate = float64(succ) * 100 / float64(terminal)
	}
	slow, err := s.store.Tasks.SlowSteps(ctx, topN)
	if err != nil {
		return nil, err
	}
	sum.SlowSteps = slow
	return sum, nil
}
