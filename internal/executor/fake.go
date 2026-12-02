package executor

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// FakeRegistry 维护假执行器的虚拟主机状态。
type FakeRegistry struct {
	mu      sync.Mutex
	seed    int64
	latency time.Duration
	states  map[uint64]*FakeState
	faults  []*faultState
}

// FaultRule 描述一次故障注入：匹配到命令子串时，前 Times 次返回指定退出码。
type FaultRule struct {
	// Match 为命令子串，命中即触发。
	Match string
	// Times 为触发次数，<=0 时按 1 处理。
	Times int
	// ExitCode 为返回的退出码，0 时按 1 处理。
	ExitCode int
	// Stderr 为返回的错误输出。
	Stderr string
}

type faultState struct {
	rule FaultRule
	used int
}

// AddFault 注册一条故障规则（并发安全）。
func (r *FakeRegistry) AddFault(rule FaultRule) {
	if rule.Times <= 0 {
		rule.Times = 1
	}
	if rule.ExitCode == 0 {
		rule.ExitCode = 1
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.faults = append(r.faults, &faultState{rule: rule})
}

// ClearFaults 清空故障规则。
func (r *FakeRegistry) ClearFaults() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.faults = nil
}

// consumeFault 命中并消费一条故障规则。
func (r *FakeRegistry) consumeFault(cmd string) *FaultRule {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, f := range r.faults {
		if f.used >= f.rule.Times {
			continue
		}
		if f.rule.Match != "" && strings.Contains(cmd, f.rule.Match) {
			f.used++
			rule := f.rule
			return &rule
		}
	}
	return nil
}

// FakeState 是一台虚拟主机的状态。
type FakeState struct {
	mu        sync.Mutex
	HostID    uint64
	Facts     Facts
	Satisfied map[string]bool
	Files     map[string][]byte
	Services  map[string]bool
	Commands  []string
}

// NewFakeRegistry 创建假执行器状态表。
func NewFakeRegistry(seed int64, latency time.Duration) *FakeRegistry {
	return &FakeRegistry{seed: seed, latency: latency, states: map[uint64]*FakeState{}}
}

// State 返回指定主机的虚拟状态（不存在则创建）。
func (r *FakeRegistry) State(hostID uint64) *FakeState {
	r.mu.Lock()
	defer r.mu.Unlock()
	if st, ok := r.states[hostID]; ok {
		return st
	}
	st := &FakeState{
		HostID:    hostID,
		Facts:     defaultFakeFacts(),
		Satisfied: map[string]bool{},
		Files:     map[string][]byte{},
		Services:  map[string]bool{},
	}
	r.states[hostID] = st
	return st
}

// Reset 清空全部状态（测试用）。
func (r *FakeRegistry) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.states = map[uint64]*FakeState{}
}

// NewExecutor 为虚拟主机创建执行器。
func (r *FakeRegistry) NewExecutor(t Target) *FakeExecutor {
	return &FakeExecutor{target: t, state: r.State(t.HostID), latency: r.latency, registry: r}
}

// FakeExecutor 模拟远端执行，不做任何真实 IO。
type FakeExecutor struct {
	target   Target
	state    *FakeState
	registry *FakeRegistry
	latency  time.Duration
	closed   bool
}

// Probe 返回虚拟 facts。
func (f *FakeExecutor) Probe(ctx context.Context) (Facts, error) {
	f.sleep(ctx)
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	facts := f.state.Facts
	facts.DiskAvailGB = copyIntMap(facts.DiskAvailGB)
	if facts.Hostname == "" {
		facts.Hostname = hostnameOf(f.target)
	}
	facts.CollectedAt = time.Now().UTC()
	return facts, nil
}

// Run 模拟命令执行：check 命令依据幂等状态返回，其他命令返回成功。
func (f *FakeExecutor) Run(ctx context.Context, cmd Command) (Result, error) {
	start := time.Now()
	f.sleep(ctx)

	f.state.mu.Lock()
	f.state.Commands = append(f.state.Commands, cmd.Cmd)
	satisfied := f.state.Satisfied[cmd.Cmd]
	f.state.mu.Unlock()

	// 故障注入只作用于真实动作，不影响 check 的幂等语义
	if !cmd.IsCheck && f.registry != nil {
		if rule := f.registry.consumeFault(cmd.Cmd); rule != nil {
			return Result{
				ExitCode: rule.ExitCode,
				Stderr:   rule.Stderr,
				Duration: time.Since(start),
			}, nil
		}
	}

	if cmd.IsCheck {
		code := 1
		if satisfied {
			code = 0
		}
		return Result{
			ExitCode: code,
			Duration: time.Since(start),
		}, nil
	}

	stdout, stderr := f.synthesize(cmd)
	return Result{
		ExitCode: 0,
		Stdout:   stdout,
		Stderr:   stderr,
		Duration: time.Since(start),
	}, nil
}

// MarkSatisfied 记录某个 check 命令已满足。
func (f *FakeExecutor) MarkSatisfied(ctx context.Context, checkCommand string) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	f.state.Satisfied[checkCommand] = true
}

// Upload 记录虚拟文件。
func (f *FakeExecutor) Upload(ctx context.Context, req UploadRequest) error {
	f.sleep(ctx)
	if req.Dst == "" {
		return fmt.Errorf("目标路径为空")
	}
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	f.state.Files[req.Dst] = append([]byte(nil), req.Content...)
	return nil
}

// Download 返回虚拟文件内容。
func (f *FakeExecutor) Download(ctx context.Context, path string, maxBytes int64) ([]byte, error) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	data, ok := f.state.Files[path]
	if !ok {
		return nil, fmt.Errorf("文件不存在: %s", path)
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return data[:maxBytes], nil
	}
	return append([]byte(nil), data...), nil
}

// Close 释放执行器。
func (f *FakeExecutor) Close() error {
	f.closed = true
	return nil
}

func (f *FakeExecutor) sleep(ctx context.Context) {
	if f.latency <= 0 {
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(f.latency):
	}
}

// synthesize 根据命令内容与期望提示合成 stdout/stderr。
func (f *FakeExecutor) synthesize(cmd Command) (string, string) {
	stderr := ""
	if len(cmd.StderrHints) > 0 {
		stderr = strings.Join(cmd.StderrHints, "\n")
	}
	if len(cmd.ExpectHints) > 0 {
		return strings.Join(cmd.ExpectHints, "\n"), stderr
	}
	c := cmd.Cmd
	role := f.target.Role
	switch {
	case strings.Contains(c, "id -u"):
		return "0", stderr
	case strings.Contains(c, "hostname"):
		return hostnameOf(f.target), stderr
	case strings.Contains(c, "INFO replication") && strings.Contains(c, "role"):
		if role == "master" || role == "server" || role == "" {
			return "master", stderr
		}
		return "slave", stderr
	case strings.Contains(c, "master_link_status"):
		return "master_link_status:up", stderr
	case strings.Contains(c, "INFO server") && strings.Contains(c, "redis_version"):
		return metaOr(f.target, "software.version", "7.2.5"), stderr
	case strings.Contains(c, "mysql") && strings.Contains(c, "@@server_id"):
		return metaOr(f.target, "server.id", "101"), stderr
	case strings.Contains(c, "@@global.gtid_mode"):
		return "ON", stderr
	case strings.Contains(c, "MEMBER_STATE"):
		return "ONLINE", stderr
	case strings.Contains(c, "number_of_nodes"):
		return metaOr(f.target, "cluster.nodeCount", "3"), stderr
	case strings.Contains(c, "unassigned_primary_shards"):
		return "0", stderr
	case strings.Contains(c, "_cluster/health"):
		return `{"status":"green","number_of_nodes":` + metaOr(f.target, "cluster.nodeCount", "3") + `,"unassigned_primary_shards":0}`, stderr
	case strings.Contains(c, "SENTINEL get-master-addr-by-name"):
		return metaOr(f.target, "cluster.primaryIp", f.target.Address), stderr
	case strings.Contains(c, "ss -lntp") || strings.Contains(c, "ss -lntu"):
		return "", stderr
	case strings.Contains(c, "command -v"):
		return "", stderr
	case strings.Contains(c, "getenforce"):
		return "Permissive", stderr
	case strings.Contains(c, "transparent_hugepage"):
		return "always [never] never", stderr
	case strings.Contains(c, "baseline-ready"):
		return "baseline-ready", stderr
	case strings.Contains(c, "swapon"):
		return "", stderr
	case strings.Contains(c, "df -P"):
		return "42", stderr
	case strings.Contains(c, "uname -r"):
		return "5", stderr
	case strings.Contains(c, "otp_release") || strings.Contains(c, "erlang:system_info"):
		return "27", stderr
	case strings.Contains(c, "rabbit_nodes:all_running()"):
		return metaOr(f.target, "cluster.nodeCount", "3"), stderr
	case strings.Contains(c, "http_code") || strings.Contains(c, "curl"):
		return "200", stderr
	}
	return "", stderr
}

func hostnameOf(t Target) string {
	if t.Name != "" {
		return t.Name
	}
	if t.Address != "" {
		return strings.ReplaceAll(t.Address, ".", "-")
	}
	return "fake-host"
}

func metaOr(t Target, key, fallback string) string {
	if t.Meta != nil {
		if v, ok := t.Meta[key]; ok && v != "" {
			return v
		}
	}
	return fallback
}

func copyIntMap(in map[string]int) map[string]int {
	out := make(map[string]int, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func defaultFakeFacts() Facts {
	return Facts{
		OS: OSInfo{
			Family:     "rhel",
			ID:         "rocky",
			VersionID:  "9.3",
			PrettyName: "Rocky Linux 9.3 (Blue Onyx)",
			IDLike:     []string{"rhel", "centos"},
		},
		Kernel:      "5.14.0-362.el9.x86_64",
		Arch:        "amd64",
		CPUCores:    8,
		MemTotalMB:  16384,
		DiskAvailGB: map[string]int{"/": 60, "/var": 45, "/data": 480},
		SELinux:     "enforcing",
		SwapEnabled: true,
		ULimits:     ULimits{Nofile: 1024, Nproc: 63488},
		Timezone:    "Asia/Shanghai",
		TimeSynced:  true,
		InitSystem:  "systemd",
		PkgManager:  "dnf",
		UsedPorts:   []UsedPort{{Proto: "tcp", Port: 22}},
	}
}
