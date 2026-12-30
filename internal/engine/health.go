package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/store"
)

// 健康检查严重级别。
const (
	HealthSeverityCritical = "critical"
	HealthSeverityWarning  = "warning"
)

// 健康检查结果状态与快照汇总状态。
const (
	HealthStatusPassed  = "passed"
	HealthStatusFailed  = "failed"
	HealthStatusWarning = "warning"
	HealthStatusSkipped = "skipped"
)

// HealthCheckResult 是某个健康检查在单台主机上的执行结果。
type HealthCheckResult struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Severity   string `json:"severity"`
	Host       string `json:"host"`
	HostID     uint64 `json:"hostId"`
	HostName   string `json:"hostName,omitempty"`
	NodeIndex  int    `json:"nodeIndex"`
	Status     string `json:"status"`
	Message    string `json:"message,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// HealthSummary 汇总一次健康校验的结果分布。
type HealthSummary struct {
	Total   int `json:"total"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Warning int `json:"warning"`
	Skipped int `json:"skipped"`
}

// HealthSnapshot 是实例最近一次 verify/健康校验的结果快照。
type HealthSnapshot struct {
	TaskID    uint64              `json:"taskId"`
	UpdatedAt time.Time           `json:"updatedAt"`
	Status    string              `json:"status"`
	Summary   HealthSummary       `json:"summary"`
	Checks    []HealthCheckResult `json:"checks"`
}

// ParseHealthSnapshot 解析实例上保存的健康快照；为空或损坏时返回 nil。
func ParseHealthSnapshot(raw string) *HealthSnapshot {
	if raw == "" {
		return nil
	}
	var snap HealthSnapshot
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		return nil
	}
	return &snap
}

// Verdict 根据汇总结果得到整体状态：存在 critical 失败为 failed，仅 warning 失败为 warning。
func (s HealthSnapshot) Verdict() string {
	if s.Summary.Failed > 0 {
		return HealthStatusFailed
	}
	if s.Summary.Warning > 0 {
		return HealthStatusWarning
	}
	return HealthStatusPassed
}

// recordHealthSnapshot 汇总 verify 阶段中 manifest.health 检查的执行结果，
// 写入实例的最近一次健康快照（clusters.health_json），供实例详情「健康」展示。
func (r *Runner) recordHealthSnapshot(ctx context.Context, task *store.Task, plan *Plan, execs map[string]*store.StepExecution) {
	if task.ClusterID == 0 {
		return
	}
	results := make([]HealthCheckResult, 0)
	summary := HealthSummary{}
	for _, phase := range plan.Phases {
		if phase.Name != "verify" {
			continue
		}
		for _, sp := range phase.Steps {
			if sp.HealthID == "" {
				continue
			}
			severity := sp.HealthSeverity
			if severity == "" {
				severity = HealthSeverityCritical
			}
			for _, idx := range sp.Targets {
				node := plan.NodeByIndex(idx)
				if node == nil {
					continue
				}
				rec := execs[stepKey(sp.StepID, node.HostID)]
				status := HealthStatusSkipped
				message := "未执行"
				duration := int64(0)
				if rec != nil {
					duration = rec.DurationMS
					switch rec.Status {
					case store.StepStatusSucceeded:
						status, message = HealthStatusPassed, ""
					case store.StepStatusFailed, store.StepStatusCanceled:
						if severity == HealthSeverityWarning {
							status = HealthStatusWarning
						} else {
							status = HealthStatusFailed
						}
						message = rec.ErrorMessage
					case store.StepStatusSkipped:
						status = HealthStatusSkipped
						if rec.SkipReason == "condition_false" {
							message = "条件不满足，跳过"
						} else {
							message = ""
						}
					}
				}
				results = append(results, HealthCheckResult{
					ID:         sp.HealthID,
					Name:       sp.Name,
					Severity:   severity,
					Host:       node.IP,
					HostID:     node.HostID,
					HostName:   node.Name,
					NodeIndex:  node.Index,
					Status:     status,
					Message:    truncate(message, 500),
					DurationMs: duration,
				})
				summary.Total++
				switch status {
				case HealthStatusPassed:
					summary.Passed++
				case HealthStatusFailed:
					summary.Failed++
				case HealthStatusWarning:
					summary.Warning++
				default:
					summary.Skipped++
				}
			}
		}
	}
	if len(results) == 0 {
		return
	}
	snap := HealthSnapshot{
		TaskID:    task.ID,
		UpdatedAt: time.Now().UTC(),
		Summary:   summary,
		Checks:    results,
	}
	snap.Status = snap.Verdict()
	data, err := json.Marshal(snap)
	if err != nil {
		return
	}
	pctx, cancel := persistenceContext(ctx)
	defer cancel()
	if uerr := r.store.Clusters.UpdateHealth(pctx, task.ClusterID, string(data), snap.UpdatedAt); uerr != nil {
		r.log.Warn("写入健康校验快照失败", "taskId", task.ID, "error", uerr)
	}
}

// runRollingGate 在 rolling 顺序步骤完成某个节点后，立即执行该节点的 rolling 健康检查；
// critical 级检查失败会使当前步骤失败，阻止后续节点继续滚动。
func (r *Runner) runRollingGate(ctx context.Context, plan *Plan, node *Node, env *ExecEnvironment, logf func(string, string)) error {
	runner := NewActionRunner(env)
	for _, phase := range plan.Phases {
		if phase.Name != "verify" {
			continue
		}
		for _, sp := range phase.Steps {
			if sp.HealthID == "" || !sp.HealthRolling || !containsNodeIndex(sp.Targets, node.Index) {
				continue
			}
			if sp.When != "" {
				ok, err := r.expr.EvalBool(sp.When, env.Vars)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
			severity := sp.HealthSeverity
			if severity == "" {
				severity = HealthSeverityCritical
			}
			for i := range sp.Actions {
				act := sp.Actions[i]
				if err := runner.RunAction(ctx, &act, false); err != nil {
					if severity == HealthSeverityWarning {
						logf("warn", fmt.Sprintf("滚动发布健康检查告警 [%s]: %s", sp.Name, err))
						continue
					}
					return fmt.Errorf("滚动发布健康检查未通过 [%s]: %w", sp.Name, err)
				}
				logf("info", fmt.Sprintf("滚动发布健康检查通过 [%s]", sp.Name))
			}
		}
	}
	return nil
}

func containsNodeIndex(targets []int, idx int) bool {
	for _, t := range targets {
		if t == idx {
			return true
		}
	}
	return false
}
