package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/plugin"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// memExec 是带内存文件表的执行器桩，用于验证变更收集。
type memExec struct {
	files    map[string][]byte
	commands []string
}

func (m *memExec) Probe(context.Context) (executor.Facts, error) { return executor.Facts{}, nil }

func (m *memExec) Run(_ context.Context, cmd executor.Command) (executor.Result, error) {
	m.commands = append(m.commands, cmd.Cmd)
	return executor.Result{ExitCode: 0}, nil
}

func (m *memExec) Upload(_ context.Context, req executor.UploadRequest) error {
	if m.files == nil {
		m.files = map[string][]byte{}
	}
	m.files[req.Dst] = append([]byte(nil), req.Content...)
	return nil
}

func (m *memExec) Download(_ context.Context, path string, _ int64) ([]byte, error) {
	if b, ok := m.files[path]; ok {
		return append([]byte(nil), b...), nil
	}
	return nil, fmt.Errorf("文件不存在: %s", path)
}

func (m *memExec) Close() error { return nil }

func writeTpl(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("创建模板目录失败: %v", err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("写入模板失败: %v", err)
	}
}

// TestActionRunnerRecordsContextChanges 验证模板备份/渲染文件、基线目录与 systemctl 服务名会被收集进变更快照。
func TestActionRunnerRecordsContextChanges(t *testing.T) {
	root := t.TempDir()
	writeTpl(t, root, "templates/demo1.tmpl", "v1={{ .params.name }}\n")
	writeTpl(t, root, "templates/demo2.tmpl", "v2={{ .params.name }}\n")

	ex := &memExec{}
	rec := NewChangeRecorder()
	env := &ExecEnvironment{
		Exec: ex, Root: root,
		Vars:    map[string]any{"params": map[string]any{"name": "n"}},
		Changes: rec, Host: "10.0.0.1", HostID: 7,
	}
	r := NewActionRunner(env)
	ctx := context.Background()

	tpl1 := plugin.Action{Type: "template", Src: "templates/demo1.tmpl", Dst: "/etc/demo/demo.conf", Mode: "0644"}
	if err := r.RunAction(ctx, &tpl1, false); err != nil {
		t.Fatalf("首次渲染失败: %v", err)
	}
	if snap := rec.Snapshot(); len(snap.Backups) != 0 || len(snap.RenderedFiles) != 1 {
		t.Fatalf("首次写入不应产生备份，实际 backups=%d rendered=%d", len(snap.Backups), len(snap.RenderedFiles))
	}

	tpl2 := plugin.Action{Type: "template", Src: "templates/demo2.tmpl", Dst: "/etc/demo/demo.conf", Mode: "0644"}
	if err := r.RunAction(ctx, &tpl2, false); err != nil {
		t.Fatalf("覆盖渲染失败: %v", err)
	}
	users := plugin.Action{Type: "baseline", Module: "users", Params: map[string]any{
		"user": "demo",
		"dirs": []any{map[string]any{"path": "/data/demo"}, map[string]any{"path": "/var/demo"}},
	}}
	if err := r.RunAction(ctx, &users, false); err != nil {
		t.Fatalf("基线 users 执行失败: %v", err)
	}
	svc := plugin.Action{Type: "command", Run: "systemctl enable --now demo >/dev/null 2>&1 || true; systemctl restart demo"}
	if err := r.RunAction(ctx, &svc, false); err != nil {
		t.Fatalf("命令执行失败: %v", err)
	}

	snap := rec.Snapshot()
	if len(snap.Backups) != 1 {
		t.Fatalf("应记录 1 条备份，实际 %d", len(snap.Backups))
	}
	b := snap.Backups[0]
	if b.Path != "/etc/demo/demo.conf" || !strings.HasPrefix(b.Backup, "/etc/demo/demo.conf.bak.") || b.Host != "10.0.0.1" || b.HostID != 7 {
		t.Fatalf("备份记录异常: %+v", b)
	}
	if len(snap.CreatedDirs) != 2 || snap.CreatedDirs[0].Path != "/data/demo" || snap.CreatedDirs[1].Path != "/var/demo" {
		t.Fatalf("目录记录异常: %+v", snap.CreatedDirs)
	}
	if len(snap.StartedServices) != 1 || snap.StartedServices[0].Name != "demo" {
		t.Fatalf("服务记录异常: %+v", snap.StartedServices)
	}
	if len(snap.RenderedFiles) != 1 {
		t.Fatalf("渲染文件应去重为 1 条，实际 %d", len(snap.RenderedFiles))
	}
	if want := sha256Hex([]byte("v2=n\n")); snap.RenderedFiles[0].SHA256 != want {
		t.Fatalf("渲染文件摘要应为最后一次写入，期望 %s 实际 %s", want, snap.RenderedFiles[0].SHA256)
	}

	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("序列化快照失败: %v", err)
	}
	parsed := ParseContextSnapshot(data)
	if parsed == nil || parsed.Total() != 5 {
		t.Fatalf("快照反序列化异常: %+v", parsed)
	}
}

// TestRunnerRecordsContextSnapshotOnFailure 验证任务失败时把已产生的变更写入 tasks.context_snapshot。
func TestRunnerRecordsContextSnapshotOnFailure(t *testing.T) {
	h := newHarness(t)
	root := t.TempDir()
	writeTpl(t, root, "templates/demo1.tmpl", "v1={{ .params.name }}\n")
	writeTpl(t, root, "templates/demo2.tmpl", "v2={{ .params.name }}\n")

	cluster := &store.Cluster{
		Name: "snap-cluster", PluginName: "test", PluginVersion: "1.0.0",
		Topology: "standalone", SoftwareVersion: "1.0", NodeCount: 1,
	}
	if err := h.st.Clusters.Create(h.ctx, cluster); err != nil {
		t.Fatalf("创建实例失败: %v", err)
	}
	plan := h.plan(
		PhasePlan{Name: "configure", Steps: []StepPlan{
			{
				Phase: "configure", StepID: "step-one", Name: "写入配置与目录", Targets: []int{0},
				Order: "serial", AlwaysRun: true,
				Actions: []plugin.Action{
					{Type: "template", Src: "templates/demo1.tmpl", Dst: "/etc/demo/demo.conf", Mode: "0644"},
					{Type: "baseline", Module: "users", Params: map[string]any{
						"user": "demo",
						"dirs": []any{map[string]any{"path": "/data/demo"}},
					}},
					{Type: "command", Run: "systemctl enable --now demo >/dev/null 2>&1 || true"},
				},
			},
			{
				Phase: "configure", StepID: "step-two", Name: "覆盖配置", Targets: []int{0},
				Order: "serial", AlwaysRun: true,
				Actions: []plugin.Action{
					{Type: "template", Src: "templates/demo2.tmpl", Dst: "/etc/demo/demo.conf", Mode: "0644"},
				},
			},
		}},
		PhasePlan{Name: "start", Steps: []StepPlan{{
			Phase: "start", StepID: "boom", Name: "启动失败", Targets: []int{0},
			Order: "serial", AlwaysRun: true,
			Actions: []plugin.Action{{Type: "command", Run: "boom-cmd"}},
		}}},
	)
	plan.PluginRoot = root
	plan.ClusterID = cluster.ID

	h.factory.FakeRegistry().AddFault(executor.FaultRule{Match: "boom-cmd", Times: 1})
	task := h.newTask(t, "")
	task.ClusterID = cluster.ID
	if err := h.st.Tasks.Update(h.ctx, task); err != nil {
		t.Fatalf("更新任务失败: %v", err)
	}
	if err := h.runner.Run(h.ctx, task, plan, map[string]any{"name": "hello"}); err == nil {
		t.Fatal("期望任务失败")
	}
	h.factory.FakeRegistry().ClearFaults()

	saved, err := h.st.Tasks.Get(h.ctx, task.ID)
	if err != nil {
		t.Fatalf("读取任务失败: %v", err)
	}
	if saved.Status != store.TaskStatusFailed {
		t.Fatalf("任务状态应为 failed，实际 %s", saved.Status)
	}
	snap := ParseContextSnapshot(saved.ContextSnapshot)
	if snap == nil {
		t.Fatal("失败任务应写入 context_snapshot")
	}
	if len(snap.RenderedFiles) != 1 || snap.RenderedFiles[0].Path != "/etc/demo/demo.conf" ||
		snap.RenderedFiles[0].SHA256 != sha256Hex([]byte("v2=hello\n")) {
		t.Fatalf("渲染文件快照异常: %+v", snap.RenderedFiles)
	}
	if len(snap.Backups) != 1 || snap.Backups[0].Path != "/etc/demo/demo.conf" ||
		!strings.HasPrefix(snap.Backups[0].Backup, "/etc/demo/demo.conf.bak.") {
		t.Fatalf("备份快照异常: %+v", snap.Backups)
	}
	if len(snap.CreatedDirs) != 1 || snap.CreatedDirs[0].Path != "/data/demo" || snap.CreatedDirs[0].Host != "10.9.9.1" {
		t.Fatalf("目录快照异常: %+v", snap.CreatedDirs)
	}
	if len(snap.StartedServices) != 1 || snap.StartedServices[0].Name != "demo" {
		t.Fatalf("服务快照异常: %+v", snap.StartedServices)
	}
}

func healthStep(id, severity string, cmd string, rolling bool) StepPlan {
	return StepPlan{
		Phase: "verify", StepID: "health-" + id, Name: "健康检查: " + id, Targets: []int{0},
		Order: "parallel", AlwaysRun: true,
		HealthID: id, HealthSeverity: severity, HealthRolling: rolling,
		Actions: []plugin.Action{{Type: "command", Run: cmd, Expect: &plugin.Expect{StdoutContains: "OK"}}},
	}
}

// TestRunnerHealthSnapshot 验证 verify 阶段执行 manifest.health 步骤并写入实例健康快照。
func TestRunnerHealthSnapshot(t *testing.T) {
	h := newHarness(t)
	cluster := &store.Cluster{
		Name: "health-cluster", PluginName: "test", PluginVersion: "1.0.0",
		Topology: "standalone", SoftwareVersion: "1.0", NodeCount: 1,
	}
	if err := h.st.Clusters.Create(h.ctx, cluster); err != nil {
		t.Fatalf("创建实例失败: %v", err)
	}
	plan := h.plan(PhasePlan{Name: "verify", Steps: []StepPlan{
		healthStep("ping", HealthSeverityCritical, "ping-cmd", true),
	}})
	plan.ClusterID = cluster.ID

	task := h.newTask(t, "")
	task.ClusterID = cluster.ID
	if err := h.st.Tasks.Update(h.ctx, task); err != nil {
		t.Fatalf("更新任务失败: %v", err)
	}
	if err := h.runner.Run(h.ctx, task, plan, map[string]any{}); err != nil {
		t.Fatalf("任务执行失败: %v", err)
	}

	saved, _ := h.st.Tasks.Get(h.ctx, task.ID)
	if saved.Status != store.TaskStatusSucceeded {
		t.Fatalf("任务应成功，实际 %s", saved.Status)
	}
	step := h.findStep(t, task.ID, "health-ping")
	if step.Status != store.StepStatusSucceeded || step.Phase != "verify" {
		t.Fatalf("健康检查步骤异常: %+v", step)
	}

	got, err := h.st.Clusters.Get(h.ctx, cluster.ID)
	if err != nil {
		t.Fatalf("读取实例失败: %v", err)
	}
	snap := ParseHealthSnapshot(got.HealthJSON)
	if snap == nil {
		t.Fatal("应写入健康快照")
	}
	if snap.Status != HealthStatusPassed || snap.Summary.Total != 1 || snap.Summary.Passed != 1 {
		t.Fatalf("健康快照汇总异常: %+v", snap)
	}
	if len(snap.Checks) != 1 || snap.Checks[0].ID != "ping" || snap.Checks[0].Host != "10.9.9.1" ||
		snap.Checks[0].Status != HealthStatusPassed || snap.Checks[0].Severity != HealthSeverityCritical {
		t.Fatalf("健康检查明细异常: %+v", snap.Checks)
	}
	if got.HealthAt == nil {
		t.Fatal("应记录健康快照时间")
	}
}

// TestRunnerHealthWarningIsNotFatal 验证 warning 级健康检查失败仅告警，不使任务失败。
func TestRunnerHealthWarningIsNotFatal(t *testing.T) {
	h := newHarness(t)
	cluster := &store.Cluster{
		Name: "warn-cluster", PluginName: "test", PluginVersion: "1.0.0",
		Topology: "standalone", SoftwareVersion: "1.0", NodeCount: 1,
	}
	if err := h.st.Clusters.Create(h.ctx, cluster); err != nil {
		t.Fatalf("创建实例失败: %v", err)
	}
	plan := h.plan(PhasePlan{Name: "verify", Steps: []StepPlan{
		healthStep("ping", HealthSeverityCritical, "ping-cmd", false),
		healthStep("disk", HealthSeverityWarning, "warn-cmd", false),
	}})
	plan.ClusterID = cluster.ID

	h.factory.FakeRegistry().AddFault(executor.FaultRule{Match: "warn-cmd", Times: 1})
	task := h.newTask(t, "")
	task.ClusterID = cluster.ID
	if err := h.st.Tasks.Update(h.ctx, task); err != nil {
		t.Fatalf("更新任务失败: %v", err)
	}
	if err := h.runner.Run(h.ctx, task, plan, map[string]any{}); err != nil {
		t.Fatalf("warning 级失败不应使任务失败: %v", err)
	}
	h.factory.FakeRegistry().ClearFaults()

	saved, _ := h.st.Tasks.Get(h.ctx, task.ID)
	if saved.Status != store.TaskStatusSucceeded {
		t.Fatalf("任务应成功，实际 %s", saved.Status)
	}
	warnStep := h.findStep(t, task.ID, "health-disk")
	if warnStep.Status != store.StepStatusFailed || warnStep.ErrorCode != "health_warning" {
		t.Fatalf("warning 步骤应标记 health_warning，实际 %+v", warnStep)
	}
	got, _ := h.st.Clusters.Get(h.ctx, cluster.ID)
	snap := ParseHealthSnapshot(got.HealthJSON)
	if snap == nil || snap.Status != HealthStatusWarning || snap.Summary.Passed != 1 || snap.Summary.Warning != 1 {
		t.Fatalf("健康快照应为 warning，实际 %+v", snap)
	}
}

// TestRunnerRollingGate 验证 rolling 顺序步骤在节点完成后执行 rolling 健康检查，
// critical 失败会阻断当前步骤。
func TestRunnerRollingGate(t *testing.T) {
	h := newHarness(t)
	cluster := &store.Cluster{
		Name: "gate-cluster", PluginName: "test", PluginVersion: "1.0.0",
		Topology: "standalone", SoftwareVersion: "1.0", NodeCount: 1,
	}
	if err := h.st.Clusters.Create(h.ctx, cluster); err != nil {
		t.Fatalf("创建实例失败: %v", err)
	}
	plan := h.plan(
		PhasePlan{Name: "start", Steps: []StepPlan{{
			Phase: "start", StepID: "roll", Name: "滚动启动", Targets: []int{0},
			Order: "rolling", AlwaysRun: true,
			Actions: []plugin.Action{{Type: "command", Run: "roll-cmd"}},
		}}},
		PhasePlan{Name: "verify", Steps: []StepPlan{
			healthStep("gate", HealthSeverityCritical, "gate-cmd", true),
		}},
	)
	plan.ClusterID = cluster.ID

	h.factory.FakeRegistry().AddFault(executor.FaultRule{Match: "gate-cmd", Times: 1})
	task := h.newTask(t, "")
	task.ClusterID = cluster.ID
	if err := h.st.Tasks.Update(h.ctx, task); err != nil {
		t.Fatalf("更新任务失败: %v", err)
	}
	if err := h.runner.Run(h.ctx, task, plan, map[string]any{}); err == nil {
		t.Fatal("rolling 健康闸门失败应使任务失败")
	}
	h.factory.FakeRegistry().ClearFaults()

	step := h.findStep(t, task.ID, "roll")
	if step.Status != store.StepStatusFailed || !strings.Contains(step.ErrorMessage, "滚动发布健康检查未通过") {
		t.Fatalf("滚动步骤应因闸门失败: %+v", step)
	}
	saved, _ := h.st.Tasks.Get(h.ctx, task.ID)
	if saved.Status != store.TaskStatusFailed {
		t.Fatalf("任务状态应为 failed，实际 %s", saved.Status)
	}
}
