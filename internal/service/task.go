package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/engine"
	"github.com/mwdeploy/mwdeploy/internal/metrics"
	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/store"
	"github.com/mwdeploy/mwdeploy/internal/ws"
)

// TaskService 管理部署任务。
type TaskService struct {
	store    *store.Store
	clusters *ClusterService
	runner   *engine.Runner
	bus      *ws.Bus
	metrics  *metrics.Registry
}

// NewTaskService 创建任务服务。
func NewTaskService(st *store.Store, clusters *ClusterService, runner *engine.Runner, bus *ws.Bus) *TaskService {
	return &TaskService{store: st, clusters: clusters, runner: runner, bus: bus}
}

// SetMetrics 绑定指标注册表（可选），用于统计任务创建数。
func (s *TaskService) SetMetrics(m *metrics.Registry) { s.metrics = m }

func (s *TaskService) incTaskCreated(taskType string) {
	if s.metrics != nil {
		s.metrics.TaskCreated.WithLabelValues(taskType).Inc()
	}
}

// CreateTaskInput 是创建任务的入参。
type CreateTaskInput struct {
	Type             string `json:"type"`
	Force            bool   `json:"force"`
	ConfirmDangerous bool   `json:"confirmDangerous"`
	OperatorNote     string `json:"operatorNote"`
}

// RetryInput 是续跑参数。
type RetryInput struct {
	Phase           string `json:"phase"`
	Step            string `json:"step"`
	OnlyFailedNodes bool   `json:"onlyFailedNodes"`
	Force           bool   `json:"force"`
}

// Create 创建并启动任务。
func (s *TaskService) Create(ctx context.Context, clusterID, operatorID uint64, in CreateTaskInput) (*store.Task, error) {
	cluster, err := s.store.Clusters.Get(ctx, clusterID)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, errs.NotFound("实例不存在")
		}
		return nil, errs.Internal("查询实例失败").Wrap(err)
	}
	if running, rerr := s.store.Tasks.RunningByCluster(ctx, clusterID); rerr == nil && running != nil {
		return nil, errs.Conflict("该实例存在运行中的任务")
	}

	taskType := in.Type
	if taskType == "" {
		taskType = store.TaskTypeDeploy
	}
	switch taskType {
	case store.TaskTypeDeploy, store.TaskTypeVerify:
	default:
		return nil, errs.BadRequest("任务类型仅支持 deploy 或 verify")
	}

	plan, issues, perr := s.clusters.BuildPlan(ctx, cluster)
	if perr != nil {
		return nil, perr
	}
	if engine.HasErrors(issues) {
		app := errs.PlanInvalid("部署计划校验未通过")
		for _, i := range issues {
			if i.Severity == "error" {
				app.WithDetail(i.Path, i.Message)
			}
		}
		return nil, app
	}

	if taskType == store.TaskTypeVerify {
		plan = verifyOnly(plan)
	}

	// 计划中的参数已由 Schema 填充默认值，执行时使用完整参数；
	// 快照中把敏感字段脱敏，避免明文入库。
	params := plan.Params
	snapshot, merr := sanitizePlan(plan, s.secretFields(plan)).Marshal()
	if merr != nil {
		return nil, errs.Internal("生成计划快照失败").Wrap(merr)
	}

	task := &store.Task{
		ClusterID:    cluster.ID,
		Type:         taskType,
		Status:       store.TaskStatusPending,
		Force:        in.Force,
		PlanSnapshot: snapshot,
		OperatorID:   operatorID,
	}
	if err := s.store.Tasks.Create(ctx, task); err != nil {
		return nil, errs.Internal("创建任务失败").Wrap(err)
	}
	s.incTaskCreated(task.Type)
	_ = s.store.Clusters.SetLastTask(ctx, cluster.ID, task.ID, store.ClusterStatusDeploying)

	maxSeq, _ := s.store.Tasks.MaxSeq(ctx, task.ID)
	s.bus.InitSeq(task.ID, maxSeq)

	s.runner.Start(context.Background(), task, plan, params)
	return task, nil
}

// Retry 基于历史任务创建续跑任务。
func (s *TaskService) Retry(ctx context.Context, parentID, operatorID uint64, in RetryInput) (*store.Task, error) {
	parent, err := s.store.Tasks.Get(ctx, parentID)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, errs.NotFound("任务不存在")
		}
		return nil, errs.Internal("查询任务失败").Wrap(err)
	}
	if running, rerr := s.store.Tasks.RunningByCluster(ctx, parent.ClusterID); rerr == nil && running != nil {
		return nil, errs.Conflict("该实例存在运行中的任务")
	}
	plan, uerr := engine.UnmarshalPlan(parent.PlanSnapshot)
	if uerr != nil {
		return nil, errs.Internal("计划快照损坏").Wrap(uerr)
	}
	cluster, cerr := s.store.Clusters.Get(ctx, parent.ClusterID)
	if cerr != nil {
		return nil, errs.Internal("查询实例失败").Wrap(cerr)
	}
	// 快照中的参数已脱敏，需要用实例存储的敏感参数覆盖回来
	secrets, perr := s.clusters.Params(ctx, cluster)
	if perr != nil {
		return nil, perr
	}
	params := make(map[string]any, len(plan.Params))
	for k, v := range plan.Params {
		params[k] = v
	}
	for k, v := range secrets {
		params[k] = v
	}

	// 未显式指定续跑点时，从父任务的步骤记录中自动定位第一个失败/未完成的步骤，
	// 否则 resume 为空会导致整条流水线从头执行。
	phase, step := in.Phase, in.Step
	if phase == "" {
		var derr error
		phase, step, derr = s.firstIncompleteStep(ctx, parent.ID)
		if derr != nil {
			return nil, derr
		}
		if phase == "" {
			return nil, errs.Conflict("该任务没有失败的步骤，无需续跑")
		}
	}

	resumeJSON, _ := json.Marshal(map[string]any{
		"phase":           phase,
		"step":            step,
		"onlyFailedNodes": in.OnlyFailedNodes,
	})

	task := &store.Task{
		ClusterID:      parent.ClusterID,
		Type:           store.TaskTypeRetry,
		Status:         store.TaskStatusPending,
		Force:          in.Force,
		PlanSnapshot:   parent.PlanSnapshot,
		ParentTaskID:   parent.ID,
		ResumeFromJSON: string(resumeJSON),
		OperatorID:     operatorID,
	}
	if err := s.store.Tasks.Create(ctx, task); err != nil {
		return nil, errs.Internal("创建续跑任务失败").Wrap(err)
	}
	s.incTaskCreated(task.Type)
	_ = s.store.Clusters.SetLastTask(ctx, cluster.ID, task.ID, store.ClusterStatusDeploying)
	s.bus.InitSeq(task.ID, 0)
	s.runner.Start(context.Background(), task, plan, params)
	return task, nil
}

// firstIncompleteStep 返回父任务中第一个失败（优先）或未完成的阶段与步骤。
func (s *TaskService) firstIncompleteStep(ctx context.Context, taskID uint64) (string, string, error) {
	steps, err := s.store.Tasks.ListSteps(ctx, taskID)
	if err != nil {
		return "", "", errs.Internal("查询步骤执行记录失败").Wrap(err)
	}
	for _, rec := range steps {
		if rec.Status == store.StepStatusFailed {
			return rec.Phase, rec.StepID, nil
		}
	}
	for _, rec := range steps {
		switch rec.Status {
		case store.StepStatusSucceeded, store.StepStatusSkipped:
			continue
		}
		return rec.Phase, rec.StepID, nil
	}
	return "", "", nil
}

// Cancel 取消任务。
func (s *TaskService) Cancel(ctx context.Context, id uint64) error {
	task, err := s.store.Tasks.Get(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("任务不存在")
		}
		return errs.Internal("查询任务失败").Wrap(err)
	}
	switch task.Status {
	case store.TaskStatusRunning, store.TaskStatusPending, store.TaskStatusCanceling:
	default:
		return errs.Conflict("任务已结束，无法取消")
	}
	if !s.runner.Cancel(id) {
		// Runner 已退出或任务尚未注册：直接把任务与未完成步骤收尾。
		now := time.Now().UTC()
		task.Status = store.TaskStatusCanceled
		task.ErrorCode = "canceled"
		task.ErrorMessage = "任务已取消"
		task.FinishedAt = &now
		if uerr := s.store.Tasks.Update(ctx, task); uerr != nil {
			return errs.Internal("更新任务状态失败").Wrap(uerr)
		}
		if uerr := s.store.Tasks.CancelUnfinishedSteps(ctx, id); uerr != nil {
			return errs.Internal("更新步骤状态失败").Wrap(uerr)
		}
		return nil
	}
	if task.Status == store.TaskStatusCanceling {
		// Runner 仍在处理取消信号，保持 canceling，避免重复写库。
		return nil
	}
	task.Status = store.TaskStatusCanceling
	return s.store.Tasks.Update(ctx, task)
}

// Delete 删除已结束的任务及其步骤与日志。
func (s *TaskService) Delete(ctx context.Context, id uint64) error {
	task, err := s.store.Tasks.Get(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("任务不存在")
		}
		return errs.Internal("查询任务失败").Wrap(err)
	}
	switch task.Status {
	case store.TaskStatusSucceeded, store.TaskStatusFailed,
		store.TaskStatusCanceled, store.TaskStatusPartial:
	default:
		return errs.Conflict("任务尚未结束，请先取消后再删除")
	}
	if derr := s.store.Tasks.Delete(ctx, id); derr != nil {
		return errs.Internal("删除任务失败").Wrap(derr)
	}
	return nil
}

// Get 查询任务详情。
func (s *TaskService) Get(ctx context.Context, id uint64) (*store.Task, error) {
	task, err := s.store.Tasks.Get(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, errs.NotFound("任务不存在")
		}
		return nil, errs.Internal("查询任务失败").Wrap(err)
	}
	return task, nil
}

// List 查询任务列表。
func (s *TaskService) List(ctx context.Context, q store.TaskQuery) ([]store.Task, int64, error) {
	return s.store.Tasks.List(ctx, q)
}

// Steps 查询任务步骤执行明细。
func (s *TaskService) Steps(ctx context.Context, taskID uint64) ([]store.StepExecution, error) {
	if _, err := s.Get(ctx, taskID); err != nil {
		return nil, err
	}
	return s.store.Tasks.ListSteps(ctx, taskID)
}

// Logs 按 seq 增量查询日志。
func (s *TaskService) Logs(ctx context.Context, taskID uint64, afterSeq int64, limit int) ([]store.TaskLog, error) {
	if _, err := s.Get(ctx, taskID); err != nil {
		return nil, err
	}
	return s.store.Tasks.ListLogs(ctx, taskID, afterSeq, limit)
}

// Diagnostics 导出诊断信息。
func (s *TaskService) Diagnostics(ctx context.Context, taskID uint64) (map[string]any, error) {
	task, err := s.Get(ctx, taskID)
	if err != nil {
		return nil, err
	}
	steps, _ := s.store.Tasks.ListSteps(ctx, taskID)
	logs, _ := s.store.Tasks.ListLogs(ctx, taskID, 0, 200)
	var plan *engine.Plan
	if p, perr := engine.UnmarshalPlan(task.PlanSnapshot); perr == nil {
		plan = p
	}
	return map[string]any{
		"task":            task,
		"plan":            plan,
		"steps":           steps,
		"logs":            logs,
		"contextSnapshot": engine.ParseContextSnapshot(task.ContextSnapshot),
	}, nil
}

// Plan 返回任务对应的计划快照。
func (s *TaskService) Plan(ctx context.Context, taskID uint64) (*engine.Plan, error) {
	task, err := s.Get(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return engine.UnmarshalPlan(task.PlanSnapshot)
}

// PreviewPlan 为实例生成计划预览。
func (s *TaskService) PreviewPlan(ctx context.Context, clusterID uint64) (*engine.Plan, []map[string]string, error) {
	cluster, err := s.store.Clusters.Get(ctx, clusterID)
	if err != nil {
		return nil, nil, errs.Internal("查询实例失败").Wrap(err)
	}
	plan, issues, err := s.clusters.BuildPlan(ctx, cluster)
	if err != nil {
		return nil, nil, err
	}
	out := make([]map[string]string, 0, len(issues))
	for _, i := range issues {
		out = append(out, map[string]string{"path": i.Path, "message": i.Message, "severity": i.Severity})
	}
	return plan, out, nil
}

// Runner 暴露执行器（用于取消等）。
func (s *TaskService) Runner() *engine.Runner { return s.runner }

func (s *TaskService) secretFields(plan *engine.Plan) []string {
	p, ok := s.clusters.plugins.Registry().Get(plan.PluginName, plan.PluginVersion)
	if !ok || p.Schema == nil {
		return nil
	}
	return p.Schema.SecretFields()
}

// sanitizePlan 返回脱敏后的计划副本（不修改原计划）。
func sanitizePlan(plan *engine.Plan, fields []string) *engine.Plan {
	out := *plan
	if len(fields) == 0 || plan.Params == nil {
		return &out
	}
	params := make(map[string]any, len(plan.Params))
	for k, v := range plan.Params {
		params[k] = v
	}
	for _, f := range fields {
		if _, ok := params[f]; ok {
			params[f] = "******"
		}
	}
	out.Params = params
	return &out
}

func verifyOnly(plan *engine.Plan) *engine.Plan {
	filtered := make([]engine.PhasePlan, 0, 1)
	for _, p := range plan.Phases {
		if p.Name == "verify" {
			filtered = append(filtered, p)
		}
	}
	out := *plan
	out.Phases = filtered
	return &out
}
