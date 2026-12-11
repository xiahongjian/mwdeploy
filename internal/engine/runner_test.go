package engine

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/config"
	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/plugin"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

type testTargets struct{}

func (testTargets) BuildTarget(_ context.Context, h *store.Host, role string,
	meta map[string]string) (executor.Target, error) {
	return executor.Target{
		HostID: h.ID, Name: h.Name, Address: h.IP, Port: 22, User: "root",
		Role: role, Meta: meta,
	}, nil
}

type harness struct {
	ctx     context.Context
	st      *store.Store
	factory *executor.Factory
	runner  *Runner
	hostID  uint64
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Driver = "sqlite"
	cfg.Database.DSN = filepath.Join(dir, "engine.db")
	cfg.Database.MaxOpenConns = 3
	cfg.Database.MaxIdleConns = 1
	cfg.Executor.Mode = "fake"

	st, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	t.Cleanup(func() {
		if raw, derr := st.DB.DB(); derr == nil {
			_ = raw.Close()
		}
	})

	ctx := context.Background()
	host := &store.Host{
		Name: "n1", IP: "10.9.9.1", SSHPort: 22, SSHUser: "root",
		CredentialID: 1, SudoMode: "nopasswd", KnownHostsPolicy: "tofu", Status: "reachable",
	}
	if err := st.Hosts.Create(ctx, host); err != nil {
		t.Fatalf("创建主机失败: %v", err)
	}

	factory := executor.NewFactory(cfg)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runner := NewRunner(st, factory, testTargets{}, NopSink{}, 4, logger)

	return &harness{ctx: ctx, st: st, factory: factory, runner: runner, hostID: host.ID}
}

func (h *harness) plan(phases ...PhasePlan) *Plan {
	return &Plan{
		ClusterID: 1, ClusterName: "it-cluster",
		PluginName: "test", PluginVersion: "1.0.0",
		Topology: "standalone", Software: "1.0",
		Nodes: []Node{{
			Index: 0, HostID: h.hostID, Name: "n1", IP: "10.9.9.1",
			Role: "server", Roles: []string{"server"},
		}},
		Phases: phases,
	}
}

func (h *harness) newTask(t *testing.T, resume string) *store.Task {
	t.Helper()
	task := &store.Task{
		ClusterID:      1,
		Type:           store.TaskTypeDeploy,
		Status:         store.TaskStatusPending,
		ResumeFromJSON: resume,
	}
	if err := h.st.Tasks.Create(h.ctx, task); err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	return task
}

func (h *harness) steps(t *testing.T, taskID uint64) []store.StepExecution {
	t.Helper()
	list, err := h.st.Tasks.ListSteps(h.ctx, taskID)
	if err != nil {
		t.Fatalf("查询步骤失败: %v", err)
	}
	return list
}

func (h *harness) findStep(t *testing.T, taskID uint64, stepID string) store.StepExecution {
	t.Helper()
	for _, s := range h.steps(t, taskID) {
		if s.StepID == stepID {
			return s
		}
	}
	t.Fatalf("未找到步骤 %s", stepID)
	return store.StepExecution{}
}

func cmdStep(phase, id string, run string) StepPlan {
	return StepPlan{
		Phase: phase, StepID: id, Name: id,
		Targets: []int{0}, Order: "serial",
		Check:   &plugin.Action{Type: "command", Run: "test -f /tmp/mwdeploy-" + id},
		Actions: []plugin.Action{{Type: "command", Run: run}},
	}
}

// TestRunnerRetriesFailedStep 验证注入一次失败后重试成功。
func TestRunnerRetriesFailedStep(t *testing.T) {
	h := newHarness(t)
	h.factory.FakeRegistry().AddFault(executor.FaultRule{
		Match: "install-pkg", Times: 1, ExitCode: 1, Stderr: "network unreachable",
	})

	step := cmdStep("install", "install-pkg", "install-pkg --now")
	step.Times = 1
	step.Interval = "10ms"
	plan := h.plan(PhasePlan{Name: "install", Steps: []StepPlan{step}})
	task := h.newTask(t, "")

	if err := h.runner.Run(h.ctx, task, plan, nil); err != nil {
		t.Fatalf("执行返回错误: %v", err)
	}
	if task.Status != store.TaskStatusSucceeded {
		t.Fatalf("任务应成功，实际 %s（%s）", task.Status, task.ErrorMessage)
	}

	rec := h.findStep(t, task.ID, "install-pkg")
	if rec.Status != store.StepStatusSucceeded {
		t.Fatalf("步骤应成功，实际 %s（%s）", rec.Status, rec.ErrorMessage)
	}
	if rec.Attempt != 1 {
		t.Fatalf("应重试 1 次，实际 attempt=%d", rec.Attempt)
	}
}

// TestRunnerContinuesOnFailure 验证 onFailure=continue 时后续步骤仍执行，任务标记失败。
func TestRunnerContinuesOnFailure(t *testing.T) {
	h := newHarness(t)
	h.factory.FakeRegistry().AddFault(executor.FaultRule{
		Match: "always-fail", Times: 5, ExitCode: 1, Stderr: "boom",
	})

	broken := cmdStep("install", "broken", "always-fail")
	broken.OnFailure = "continue"
	after := cmdStep("install", "after", "echo after-ok")

	plan := h.plan(PhasePlan{Name: "install", Steps: []StepPlan{broken, after}})
	task := h.newTask(t, "")

	if err := h.runner.Run(h.ctx, task, plan, nil); err != nil {
		t.Fatalf("continue 策略下不应返回错误: %v", err)
	}
	if task.Status != store.TaskStatusFailed {
		t.Fatalf("存在失败步骤时任务应标记失败，实际 %s", task.Status)
	}

	if rec := h.findStep(t, task.ID, "broken"); rec.Status != store.StepStatusFailed {
		t.Fatalf("broken 应为 failed，实际 %s", rec.Status)
	}
	rec := h.findStep(t, task.ID, "after")
	if rec.Status != store.StepStatusSucceeded {
		t.Fatalf("after 应在失败后继续执行并成功，实际 %s（%s）", rec.Status, rec.ErrorMessage)
	}
}

// TestRunnerAbortStopsFollowingSteps 验证默认 abort 策略会中断后续步骤。
func TestRunnerAbortStopsFollowingSteps(t *testing.T) {
	h := newHarness(t)
	h.factory.FakeRegistry().AddFault(executor.FaultRule{
		Match: "always-fail", Times: 5, ExitCode: 1, Stderr: "boom",
	})

	broken := cmdStep("install", "broken", "always-fail")
	after := cmdStep("install", "after", "echo after-ok")
	plan := h.plan(PhasePlan{Name: "install", Steps: []StepPlan{broken, after}})
	task := h.newTask(t, "")

	err := h.runner.Run(h.ctx, task, plan, nil)
	if err == nil {
		t.Fatal("abort 策略下应返回错误")
	}
	if task.Status != store.TaskStatusFailed {
		t.Fatalf("任务应为 failed，实际 %s", task.Status)
	}
	if rec := h.findStep(t, task.ID, "after"); rec.Status != store.StepStatusPending {
		t.Fatalf("后续步骤应保持 pending，实际 %s", rec.Status)
	}
}

// TestRunnerResumeFromFailedPhase 验证断点续跑：前置阶段标记沿用，失败步骤重跑后成功。
func TestRunnerResumeFromFailedPhase(t *testing.T) {
	h := newHarness(t)
	h.factory.FakeRegistry().AddFault(executor.FaultRule{
		Match: "start-svc", Times: 5, ExitCode: 1, Stderr: "port busy",
	})

	plan := h.plan(
		PhasePlan{Name: "install", Steps: []StepPlan{cmdStep("install", "prepare", "echo prepared")}},
		PhasePlan{Name: "start", Steps: []StepPlan{cmdStep("start", "start-svc", "start-svc --daemon")}},
	)

	first := h.newTask(t, "")
	if err := h.runner.Run(h.ctx, first, plan, nil); err == nil {
		t.Fatal("首次执行应失败")
	}
	if first.Status != store.TaskStatusFailed {
		t.Fatalf("首次任务应为 failed，实际 %s", first.Status)
	}
	if rec := h.findStep(t, first.ID, "start-svc"); rec.Status != store.StepStatusFailed {
		t.Fatalf("start-svc 应为 failed，实际 %s", rec.Status)
	}

	// 清除故障后从 start 阶段续跑
	h.factory.FakeRegistry().ClearFaults()
	second := h.newTask(t, `{"phase":"start","step":"start-svc","onlyFailedNodes":false}`)
	if err := h.runner.Run(h.ctx, second, plan, nil); err != nil {
		t.Fatalf("续跑失败: %v", err)
	}
	if second.Status != store.TaskStatusSucceeded {
		t.Fatalf("续跑应成功，实际 %s（%s）", second.Status, second.ErrorMessage)
	}

	carried := h.findStep(t, second.ID, "prepare")
	if carried.Status != store.StepStatusSkipped {
		t.Fatalf("前置阶段步骤应跳过，实际 %s", carried.Status)
	}
	if carried.SkipReason != "carried_over" {
		t.Fatalf("跳过原因应为 carried_over，实际 %q", carried.SkipReason)
	}
	if rec := h.findStep(t, second.ID, "start-svc"); rec.Status != store.StepStatusSucceeded {
		t.Fatalf("续跑后 start-svc 应成功，实际 %s（%s）", rec.Status, rec.ErrorMessage)
	}
}

// TestRunnerIdempotentSecondRun 验证同一计划第二次执行全部走 already_done。
func TestRunnerIdempotentSecondRun(t *testing.T) {
	h := newHarness(t)
	plan := h.plan(PhasePlan{Name: "install", Steps: []StepPlan{cmdStep("install", "install-pkg", "install-pkg --now")}})

	first := h.newTask(t, "")
	if err := h.runner.Run(h.ctx, first, plan, nil); err != nil {
		t.Fatalf("首次执行失败: %v", err)
	}

	second := h.newTask(t, "")
	if err := h.runner.Run(h.ctx, second, plan, nil); err != nil {
		t.Fatalf("二次执行失败: %v", err)
	}
	rec := h.findStep(t, second.ID, "install-pkg")
	if rec.Status != store.StepStatusSkipped || rec.SkipReason != "already_done" {
		t.Fatalf("二次执行应命中幂等跳过，实际 status=%s reason=%s", rec.Status, rec.SkipReason)
	}
}

// TestRunnerForceIgnoresIdempotentCheck 验证 force=true 时不执行 check，直接重新执行步骤。
func TestRunnerCancelPersistsCanceledState(t *testing.T) {
	h := newHarness(t)
	plan := h.plan(PhasePlan{Name: "install", Steps: []StepPlan{{
		Phase:   "install",
		StepID:  "slow-step",
		Name:    "slow-step",
		Targets: []int{0},
		Order:   "serial",
		Check:   &plugin.Action{Type: "command", Run: "test -f /tmp/never"},
		Actions: []plugin.Action{{Type: "sleep", Duration: "5s"}},
	}}})

	task := h.newTask(t, "")
	h.runner.Start(h.ctx, task, plan, nil)

	deadline := time.Now().Add(2 * time.Second)
	running := false
	for time.Now().Before(deadline) {
		current, err := h.st.Tasks.Get(h.ctx, task.ID)
		if err != nil {
			t.Fatalf("读取任务失败: %v", err)
		}
		steps, err := h.st.Tasks.ListSteps(h.ctx, task.ID)
		if err != nil {
			t.Fatalf("读取步骤失败: %v", err)
		}
		for _, step := range steps {
			if step.StepID == "slow-step" && step.Status == store.StepStatusRunning {
				running = true
			}
		}
		if current.Status == store.TaskStatusRunning && running && h.runner.IsRunning(task.ID) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !running {
		t.Fatal("任务未进入运行状态")
	}
	if !h.runner.Cancel(task.ID) {
		t.Fatal("取消任务失败")
	}

	deadline = time.Now().Add(3 * time.Second)
	var got *store.Task
	for time.Now().Before(deadline) {
		var err error
		got, err = h.st.Tasks.Get(h.ctx, task.ID)
		if err != nil {
			t.Fatalf("读取任务失败: %v", err)
		}
		if got.Status == store.TaskStatusCanceled {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got == nil || got.Status != store.TaskStatusCanceled {
		t.Fatalf("任务应落库为 canceled，实际 %v", got)
	}
	rec := h.findStep(t, task.ID, "slow-step")
	if rec.Status != store.StepStatusCanceled {
		t.Fatalf("步骤应落库为 canceled，实际 %s", rec.Status)
	}
}

func TestRunnerForceIgnoresIdempotentCheck(t *testing.T) {
	h := newHarness(t)
	plan := h.plan(PhasePlan{Name: "install", Steps: []StepPlan{cmdStep("install", "install-pkg", "install-pkg --now")}})

	first := h.newTask(t, "")
	if err := h.runner.Run(h.ctx, first, plan, nil); err != nil {
		t.Fatalf("首次执行失败: %v", err)
	}

	second := h.newTask(t, "")
	second.Force = true
	if err := h.st.Tasks.Update(h.ctx, second); err != nil {
		t.Fatalf("更新任务失败: %v", err)
	}
	if err := h.runner.Run(h.ctx, second, plan, nil); err != nil {
		t.Fatalf("强制执行失败: %v", err)
	}
	rec := h.findStep(t, second.ID, "install-pkg")
	if rec.Status != store.StepStatusSucceeded {
		t.Fatalf("force=true 应重新执行并成功，实际 status=%s reason=%s", rec.Status, rec.SkipReason)
	}
}

var _ = fmt.Sprintf
