package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/exprx"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// LogEntry 是一条任务日志。
type LogEntry struct {
	TaskID     uint64
	StepExecID uint64
	HostID     uint64
	Level      string
	Stream     string
	Line       string
	TS         time.Time
}

// HostStats 是阶段内主机执行统计。
type HostStats struct {
	OK   int
	Fail int
	Skip int
}

// Sink 接收运行期事件（日志、状态），由上层决定持久化与推送。
type Sink interface {
	TaskChanged(ctx context.Context, task *store.Task)
	PhaseChanged(ctx context.Context, taskID uint64, phase, status string, stats HostStats)
	StepChanged(ctx context.Context, step *store.StepExecution)
	Log(ctx context.Context, entry LogEntry)
}

// NopSink 丢弃全部事件。
type NopSink struct{}

func (NopSink) TaskChanged(context.Context, *store.Task)                        {}
func (NopSink) PhaseChanged(context.Context, uint64, string, string, HostStats) {}
func (NopSink) StepChanged(context.Context, *store.StepExecution)               {}
func (NopSink) Log(context.Context, LogEntry)                                   {}

// TargetBuilder 把主机记录转换为执行器目标。
type TargetBuilder interface {
	BuildTarget(ctx context.Context, h *store.Host, role string, meta map[string]string) (executor.Target, error)
}

// Runner 驱动计划执行。
type Runner struct {
	store   *store.Store
	factory *executor.Factory
	targets TargetBuilder
	sink    Sink
	log     *slog.Logger
	sem     chan struct{}
	expr    *exprx.Engine

	mu      sync.Mutex
	running map[uint64]context.CancelFunc
}

// NewRunner 创建执行器。
func NewRunner(st *store.Store, factory *executor.Factory, targets TargetBuilder,
	sink Sink, maxParallel int, logger *slog.Logger) *Runner {
	if sink == nil {
		sink = NopSink{}
	}
	if logger == nil {
		logger = slog.Default()
	}
	if maxParallel <= 0 {
		maxParallel = 20
	}
	return &Runner{
		store:   st,
		factory: factory,
		targets: targets,
		sink:    sink,
		log:     logger,
		sem:     make(chan struct{}, maxParallel),
		expr:    exprx.New(),
		running: map[uint64]context.CancelFunc{},
	}
}

// Start 异步执行任务。
func (r *Runner) Start(parent context.Context, task *store.Task, plan *Plan, params map[string]any) {
	ctx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	r.running[task.ID] = cancel
	r.mu.Unlock()

	go func() {
		defer func() {
			r.mu.Lock()
			delete(r.running, task.ID)
			r.mu.Unlock()
			cancel()
		}()
		if err := r.Run(ctx, task, plan, params); err != nil {
			r.log.Error("任务执行失败", "taskId", task.ID, "error", err)
		}
	}()
}

// IsRunning 判断任务是否在执行中。
func (r *Runner) IsRunning(taskID uint64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.running[taskID]
	return ok
}

// Cancel 取消任务。
func (r *Runner) Cancel(taskID uint64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cancel, ok := r.running[taskID]; ok {
		cancel()
		return true
	}
	return false
}

type resumeSpec struct {
	Phase           string `json:"phase"`
	Step            string `json:"step"`
	OnlyFailedNodes bool   `json:"onlyFailedNodes"`
}

// Run 同步执行任务。
func (r *Runner) Run(ctx context.Context, task *store.Task, plan *Plan, params map[string]any) error {
	if ctx.Err() != nil {
		r.finish(ctx, task, store.TaskStatusCanceled, "", "任务已取消", nil)
		return ctx.Err()
	}
	now := time.Now().UTC()
	task.Status = store.TaskStatusRunning
	task.StartedAt = &now
	task.Phase = ""
	pctx, pcancel := persistenceContext(ctx)
	err := r.store.Tasks.Update(pctx, task)
	if err == nil {
		r.sink.TaskChanged(pctx, task)
	}
	pcancel()
	if err != nil {
		return err
	}

	var resume *resumeSpec
	if task.ResumeFromJSON != "" {
		var rs resumeSpec
		if err := json.Unmarshal([]byte(task.ResumeFromJSON), &rs); err == nil {
			resume = &rs
		}
	}

	recorder := NewChangeRecorder()

	execs, err := r.prepareSteps(ctx, task, plan)
	if err != nil {
		status := store.TaskStatusFailed
		code := "internal_error"
		message := err.Error()
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			status = store.TaskStatusCanceled
			code = ""
			message = "任务已取消"
		}
		r.finish(ctx, task, status, code, message, recorder)
		return err
	}

	totalFailed := 0
	failedHosts := map[uint64]bool{}
	if resume != nil && resume.OnlyFailedNodes && task.ParentTaskID > 0 {
		failedHosts = r.failedHostsOf(ctx, task.ParentTaskID)
	}

	startPhase := 0
	if resume != nil && resume.Phase != "" {
		if idx := plan.PhaseIndex(resume.Phase); idx >= 0 {
			startPhase = idx
		}
	}

	for pi, phase := range plan.Phases {
		if ctx.Err() != nil {
			r.finish(ctx, task, store.TaskStatusCanceled, "", "任务已取消", recorder)
			return ctx.Err()
		}

		if pi < startPhase {
			r.markCarriedOver(ctx, execs, phase)
			r.sink.PhaseChanged(ctx, task.ID, phase.Name, "succeeded", HostStats{Skip: len(phase.Steps)})
			continue
		}

		task.Phase = phase.Name
		task.Progress = pi * 100 / max(1, len(plan.Phases))
		_ = r.store.Tasks.Update(ctx, task)
		r.sink.TaskChanged(ctx, task)
		r.sink.PhaseChanged(ctx, task.ID, phase.Name, "running", HostStats{})

		stats, perr := r.runPhase(ctx, task, plan, params, phase, execs, resume, failedHosts, recorder)
		totalFailed += stats.Fail
		if phase.Name == "verify" {
			// 健康校验阶段结束后汇总按检查项的结果，写入实例的最近一次健康快照
			r.recordHealthSnapshot(ctx, task, plan, execs)
		}
		if perr != nil {
			status := store.TaskStatusFailed
			if errors.Is(perr, context.Canceled) {
				status = store.TaskStatusCanceled
			}
			r.sink.PhaseChanged(ctx, task.ID, phase.Name, "failed", stats)
			r.finish(ctx, task, status, "step_failed", perr.Error(), recorder)
			return perr
		}
		if stats.Fail > 0 {
			r.sink.PhaseChanged(ctx, task.ID, phase.Name, "partial", stats)
		} else {
			r.sink.PhaseChanged(ctx, task.ID, phase.Name, "succeeded", stats)
		}
	}

	// onFailure=continue 时流程继续，但存在失败步骤的任务不能标记为成功
	if totalFailed > 0 {
		r.finish(ctx, task, store.TaskStatusFailed, "step_failed",
			fmt.Sprintf("%d 个步骤执行失败，已按 onFailure 策略继续执行其余步骤", totalFailed), recorder)
		return nil
	}

	r.finish(ctx, task, store.TaskStatusSucceeded, "", "", recorder)
	return nil
}

func (r *Runner) finish(ctx context.Context, task *store.Task, status, code, message string, rec *ChangeRecorder) {
	now := time.Now().UTC()
	task.Status = status
	task.ErrorCode = code
	task.ErrorMessage = truncate(message, 1000)
	task.FinishedAt = &now
	// 失败/取消时把已产生的变更清单写入 tasks.context_snapshot，供 UI 展示与人工回退/诊断
	if rec != nil && !rec.Empty() &&
		(status == store.TaskStatusFailed || status == store.TaskStatusCanceled || status == store.TaskStatusPartial) {
		snap := rec.Snapshot()
		if data, merr := json.Marshal(snap); merr == nil {
			task.ContextSnapshot = data
			r.log.Info("已记录失败现场快照", "taskId", task.ID, "changes", snap.Total())
		}
	}
	// 只有成功才置 100%；失败/取消保留失败点进度，
	// 否则会出现「第一个阶段就失败，进度却显示 100%」。
	if status == store.TaskStatusSucceeded {
		task.Progress = 100
	}
	// 取消任务时 ctx 已经 canceled，直接写库会失败并导致任务停在 canceling。
	// 终态落库使用脱离取消信号的短超时上下文。
	pctx, cancel := persistenceContext(ctx)
	defer cancel()
	_ = r.store.Tasks.Update(pctx, task)
	r.sink.TaskChanged(pctx, task)
	r.syncClusterStatus(pctx, task)
}

func persistenceContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
}

// syncClusterStatus 把任务结果回写到实例状态，
// 避免任务结束后实例一直停留在「部署中」。
func (r *Runner) syncClusterStatus(ctx context.Context, task *store.Task) {
	if task.ClusterID == 0 {
		return
	}
	switch task.Status {
	case store.TaskStatusSucceeded:
		_ = r.store.Clusters.UpdateStatus(ctx, task.ClusterID, store.ClusterStatusRunning)
	case store.TaskStatusPartial:
		_ = r.store.Clusters.UpdateStatus(ctx, task.ClusterID, store.ClusterStatusPartial)
	case store.TaskStatusFailed, store.TaskStatusCanceled:
		_ = r.store.Clusters.UpdateStatus(ctx, task.ClusterID, store.ClusterStatusFailed)
	}
}

func (r *Runner) prepareSteps(ctx context.Context, task *store.Task, plan *Plan) (map[string]*store.StepExecution, error) {
	var records []store.StepExecution
	index := map[string]*store.StepExecution{}
	for _, phase := range plan.Phases {
		for _, sp := range phase.Steps {
			for _, idx := range sp.Targets {
				node := plan.NodeByIndex(idx)
				if node == nil {
					continue
				}
				records = append(records, store.StepExecution{
					TaskID:    task.ID,
					Phase:     phase.Name,
					StepID:    sp.StepID,
					StepName:  sp.Name,
					HostID:    node.HostID,
					NodeIndex: idx,
					Status:    store.StepStatusPending,
				})
			}
		}
	}
	if err := r.store.Tasks.CreateSteps(ctx, records); err != nil {
		return nil, err
	}
	saved, err := r.store.Tasks.ListSteps(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	for i := range saved {
		key := stepKey(saved[i].StepID, saved[i].HostID)
		index[key] = &saved[i]
	}
	return index, nil
}

func stepKey(stepID string, hostID uint64) string {
	return fmt.Sprintf("%s|%d", stepID, hostID)
}

func (r *Runner) markCarriedOver(ctx context.Context, execs map[string]*store.StepExecution, phase PhasePlan) {
	for range phase.Steps {
		for _, rec := range execs {
			if rec.Phase != phase.Name {
				continue
			}
			rec.Status = store.StepStatusSkipped
			rec.SkipReason = "carried_over"
			_ = r.store.Tasks.UpdateStep(ctx, rec)
			r.sink.StepChanged(ctx, rec)
		}
	}
}

func (r *Runner) runPhase(ctx context.Context, task *store.Task, plan *Plan, params map[string]any,
	phase PhasePlan, execs map[string]*store.StepExecution, resume *resumeSpec, failedHosts map[uint64]bool,
	recorder *ChangeRecorder) (HostStats, error) {
	var stats HostStats
	resumeStepReached := resume == nil || resume.Phase != phase.Name

	for si, sp := range phase.Steps {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		if !resumeStepReached {
			if sp.StepID == resume.Step {
				resumeStepReached = true
			} else {
				for _, idx := range sp.Targets {
					node := plan.NodeByIndex(idx)
					if node == nil {
						continue
					}
					if rec := execs[stepKey(sp.StepID, node.HostID)]; rec != nil && rec.Status == store.StepStatusPending {
						rec.Status = store.StepStatusSkipped
						rec.SkipReason = "carried_over"
						_ = r.store.Tasks.UpdateStep(ctx, rec)
						r.sink.StepChanged(ctx, rec)
					}
				}
				continue
			}
		}
		_ = si

		targets := sp.Targets
		if len(failedHosts) > 0 {
			filtered := make([]int, 0, len(targets))
			for _, idx := range targets {
				node := plan.NodeByIndex(idx)
				if node != nil && failedHosts[node.HostID] {
					filtered = append(filtered, idx)
				}
			}
			if len(filtered) > 0 {
				targets = filtered
			}
		}

		stepStats, err := r.runStep(ctx, task, plan, params, sp, targets, execs, recorder)
		stats.OK += stepStats.OK
		stats.Fail += stepStats.Fail
		stats.Skip += stepStats.Skip
		if err != nil {
			if sp.OnFailure == "continue" {
				r.log.Warn("步骤失败但策略为 continue", "taskId", task.ID, "step", sp.StepID, "error", err)
				continue
			}
			return stats, err
		}
	}
	return stats, nil
}

func (r *Runner) runStep(ctx context.Context, task *store.Task, plan *Plan, params map[string]any,
	sp StepPlan, targets []int, execs map[string]*store.StepExecution, recorder *ChangeRecorder) (HostStats, error) {
	var stats HostStats
	runOne := func(idx int) error {
		node := plan.NodeByIndex(idx)
		if node == nil {
			return nil
		}
		rec := execs[stepKey(sp.StepID, node.HostID)]
		if rec == nil {
			return nil
		}
		err := r.runStepOnTarget(ctx, task, plan, params, sp, node, rec, recorder)
		if err != nil && sp.HealthID != "" && sp.HealthSeverity == HealthSeverityWarning {
			// warning 级健康检查失败仅告警，不阻断阶段与任务
			stats.OK++
			return nil
		}
		switch rec.Status {
		case store.StepStatusSucceeded:
			stats.OK++
		case store.StepStatusSkipped:
			stats.Skip++
		case store.StepStatusFailed, store.StepStatusCanceled:
			stats.Fail++
		}
		return err
	}

	switch sp.Order {
	case "serial", "rolling":
		for _, idx := range targets {
			if err := ctx.Err(); err != nil {
				return stats, err
			}
			if err := runOne(idx); err != nil {
				return stats, err
			}
		}
		return stats, nil
	default:
		var (
			wg       sync.WaitGroup
			mu       sync.Mutex
			firstErr error
		)
		for _, idx := range targets {
			if err := ctx.Err(); err != nil {
				return stats, err
			}
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				select {
				case r.sem <- struct{}{}:
					defer func() { <-r.sem }()
				case <-ctx.Done():
					return
				}
				if err := runOne(i); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
				}
			}(idx)
		}
		wg.Wait()
		return stats, firstErr
	}
}

func (r *Runner) runStepOnTarget(ctx context.Context, task *store.Task, plan *Plan, params map[string]any,
	sp StepPlan, node *Node, rec *store.StepExecution, recorder *ChangeRecorder) error {
	if rec.Status == store.StepStatusSucceeded || rec.Status == store.StepStatusSkipped {
		return nil
	}

	vars := BuildVars(plan, params, node.Index, task.ID)
	logf := func(level, line string) {
		r.sink.Log(ctx, LogEntry{
			TaskID:     task.ID,
			StepExecID: rec.ID,
			HostID:     node.HostID,
			Level:      level,
			Stream:     streamOf(level),
			Line:       line,
			TS:         time.Now().UTC(),
		})
	}

	// when 条件
	if sp.When != "" {
		ok, err := r.expr.EvalBool(sp.When, vars)
		if err != nil {
			r.failStep(ctx, rec, "expression_error", err.Error(), logf)
			return err
		}
		if !ok {
			rec.Status = store.StepStatusSkipped
			rec.SkipReason = "condition_false"
			now := time.Now().UTC()
			rec.FinishedAt = &now
			_ = r.store.Tasks.UpdateStep(ctx, rec)
			r.sink.StepChanged(ctx, rec)
			return nil
		}
	}

	host, err := r.store.Hosts.Get(ctx, node.HostID)
	if err != nil {
		r.failStep(ctx, rec, "host_missing", "主机不存在", logf)
		return fmt.Errorf("主机 %d 不存在: %w", node.HostID, err)
	}
	meta := map[string]string{
		"software.version":  plan.Software,
		"cluster.nodeCount": fmt.Sprint(len(plan.Nodes)),
		"cluster.name":      plan.ClusterName,
		"server.id":         fmt.Sprint(100 + node.Index),
	}
	if len(plan.Nodes) > 0 {
		meta["cluster.primaryIp"] = plan.Nodes[0].IP
	}
	target, err := r.targets.BuildTarget(ctx, host, node.Role, meta)
	if err != nil {
		r.failStep(ctx, rec, "credential_error", err.Error(), logf)
		return err
	}
	ex, err := r.factory.New(target)
	if err != nil {
		r.failStep(ctx, rec, "executor_error", err.Error(), logf)
		return err
	}
	defer ex.Close()

	env := &ExecEnvironment{
		Exec:       ex,
		Vars:       vars,
		Root:       plan.PluginRoot,
		PluginName: plan.PluginName,
		IsFake:     r.factory.Mode() == "fake",
		Logger:     logf,
		Changes:    recorder,
		Host:       node.IP,
		HostID:     node.HostID,
	}

	now := time.Now().UTC()
	rec.Status = store.StepStatusRunning
	rec.StartedAt = &now
	rec.Attempt = 0
	_ = r.store.Tasks.UpdateStep(ctx, rec)
	r.sink.StepChanged(ctx, rec)

	attempts := sp.Times + 1
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		rec.Attempt = attempt
		if attempt > 0 {
			rec.Status = store.StepStatusRetrying
			_ = r.store.Tasks.UpdateStep(ctx, rec)
			r.sink.StepChanged(ctx, rec)
			logf("warn", fmt.Sprintf("第 %d 次重试，原因: %s", attempt, lastErr))
			select {
			case <-ctx.Done():
				lastErr = ctx.Err()
				break
			case <-time.After(parseDuration(sp.Interval, 5*time.Second)):
			}
			if ctx.Err() != nil {
				lastErr = ctx.Err()
				break
			}
			rec.Status = store.StepStatusRunning
			_ = r.store.Tasks.UpdateStep(ctx, rec)
			r.sink.StepChanged(ctx, rec)
		}

		lastErr = r.executeAttempt(ctx, env, sp, rec, task.Force, logf)
		if lastErr == nil {
			break
		}
		if !shouldRetry(lastErr) {
			break
		}
	}

	// rolling 顺序：该节点步骤成功后立即执行 rolling 健康检查作为推进闸门
	if lastErr == nil && sp.Order == "rolling" && sp.Phase != "verify" && sp.HealthID == "" && ctx.Err() == nil {
		if gateErr := r.runRollingGate(ctx, plan, node, env, logf); gateErr != nil {
			lastErr = gateErr
		}
	}

	finished := time.Now().UTC()
	rec.FinishedAt = &finished
	if rec.StartedAt != nil {
		rec.DurationMS = finished.Sub(*rec.StartedAt).Milliseconds()
	}
	if lastErr == nil {
		// check 命中时 executeAttempt 已标记为 skipped，这里不能覆盖
		if rec.Status != store.StepStatusSkipped {
			rec.Status = store.StepStatusSucceeded
		}
		rec.ErrorCode = ""
		rec.ErrorMessage = ""
	} else {
		rec.Status = store.StepStatusFailed
		if errors.Is(lastErr, context.Canceled) {
			rec.Status = store.StepStatusCanceled
		}
		rec.ErrorCode = errorCodeOf(lastErr)
		if sp.HealthID != "" && sp.HealthSeverity == HealthSeverityWarning {
			rec.ErrorCode = "health_warning"
		}
		rec.ErrorMessage = truncate(lastErr.Error(), 1000)
	}
	pctx, cancel := persistenceContext(ctx)
	defer cancel()
	_ = r.store.Tasks.UpdateStep(pctx, rec)
	r.sink.StepChanged(pctx, rec)
	return lastErr
}

func (r *Runner) executeAttempt(ctx context.Context, env *ExecEnvironment, sp StepPlan,
	rec *store.StepExecution, force bool, logf func(level, line string)) error {
	runner := NewActionRunner(env)

	// 幂等探测
	if !force && !sp.AlwaysRun && sp.Check != nil {
		checkCmd := *sp.Check
		if err := runner.RunAction(ctx, &checkCmd, true); err == nil {
			SetResult(env.Vars, executor.Result{ExitCode: 0})
			rec.Status = store.StepStatusSkipped
			rec.SkipReason = "already_done"
			logf("info", "检查通过，该步骤已完成，跳过")
			return nil
		}
	}
	if force && sp.Check != nil && !sp.AlwaysRun {
		logf("warn", "强制重新部署：忽略幂等检查，重新执行该步骤")
	}

	logf("info", fmt.Sprintf("开始执行: %s", sp.Name))
	if err := runner.RunAll(ctx, sp.Actions, false); err != nil {
		return err
	}
	if len(sp.Verify) > 0 {
		if err := runner.RunAll(ctx, sp.Verify, false); err != nil {
			return err
		}
	}
	if sp.Check != nil && !sp.AlwaysRun {
		if sat, ok := env.Exec.(executor.Satisfier); ok {
			if rendered, err := runner.Render(sp.Check.Run); err == nil {
				sat.MarkSatisfied(ctx, rendered)
			}
		}
	}
	return nil
}

func (r *Runner) failStep(ctx context.Context, rec *store.StepExecution, code, msg string, logf func(string, string)) {
	now := time.Now().UTC()
	rec.Status = store.StepStatusFailed
	rec.ErrorCode = code
	rec.ErrorMessage = truncate(msg, 1000)
	rec.FinishedAt = &now
	pctx, cancel := persistenceContext(ctx)
	defer cancel()
	_ = r.store.Tasks.UpdateStep(pctx, rec)
	r.sink.StepChanged(pctx, rec)
	logf("error", msg)
}

func (r *Runner) failedHostsOf(ctx context.Context, taskID uint64) map[uint64]bool {
	steps, err := r.store.Tasks.ListSteps(ctx, taskID)
	if err != nil {
		return nil
	}
	out := map[uint64]bool{}
	for _, s := range steps {
		if s.Status == store.StepStatusFailed {
			out[s.HostID] = true
		}
	}
	return out
}

func errorCodeOf(err error) string {
	var ae *AssertionError
	if errors.As(err, &ae) {
		return "assert_failed"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	if errors.Is(err, executor.ErrTimeout) {
		return "timeout"
	}
	if errors.Is(err, executor.ErrAuth) {
		return "host_auth_failed"
	}
	if errors.Is(err, executor.ErrConnect) || errors.Is(err, executor.ErrTransport) {
		return "host_unreachable"
	}
	return "command_failed"
}

func shouldRetry(err error) bool {
	var ae *AssertionError
	if errors.As(err, &ae) {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	return true
}

func streamOf(level string) string {
	switch level {
	case "warn", "error":
		return "stderr"
	default:
		return "stdout"
	}
}
