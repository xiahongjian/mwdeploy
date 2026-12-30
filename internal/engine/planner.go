package engine

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/plugin"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// PlanRequest 是生成计划的输入。
type PlanRequest struct {
	Cluster  *store.Cluster
	Plugin   *plugin.Plugin
	Topology *plugin.Topology
	Hosts    []store.Host
	Params   map[string]any
	Facts    map[uint64]executor.Facts
	// Roles 可选：hostID → 角色名，未指定则按 roleOrder 自动分配。
	Roles map[uint64]string
}

// Planner 把插件声明展开为执行计划。
type Planner struct{}

// NewPlanner 创建计划生成器。
func NewPlanner() *Planner { return &Planner{} }

// Build 生成计划并返回全部校验问题。
// portValue 允许用 <name>Port 顶层参数或 ports.<name> 覆盖拓扑默认端口。
func portValue(params map[string]any, name string, def int) int {
	if v, ok := params[name+"Port"]; ok {
		if n, ok := toInt(v); ok {
			return n
		}
	}
	if raw, ok := params["ports"].(map[string]any); ok {
		if v, ok := raw[name]; ok {
			if n, ok := toInt(v); ok {
				return n
			}
		}
	}
	return def
}

func (p *Planner) Build(req PlanRequest) (*Plan, []plugin.Issue, error) {
	var issues []plugin.Issue

	params := req.Params
	if params == nil {
		params = map[string]any{}
	}
	if req.Plugin.Schema != nil {
		clean, schemaIssues := req.Plugin.Schema.Apply(params)
		issues = append(issues, schemaIssues...)
		params = clean
	}

	topo := req.Topology
	if topo == nil {
		issues = append(issues, plugin.Issue{Path: "topology", Message: "拓扑不存在", Severity: plugin.SeverityError})
		return nil, issues, nil
	}
	if len(req.Hosts) < topo.NodeRange.Min || len(req.Hosts) > topo.NodeRange.Max {
		issues = append(issues, plugin.Issue{
			Path: "nodes",
			Message: fmt.Sprintf("节点数必须在 %d-%d 之间，当前 %d",
				topo.NodeRange.Min, topo.NodeRange.Max, len(req.Hosts)),
			Severity: plugin.SeverityError,
		})
		return nil, issues, nil
	}

	nodes, err := assignRoles(topo, req.Hosts, req.Facts, req.Roles)
	if err != nil {
		issues = append(issues, plugin.Issue{Path: "nodes", Message: err.Error(), Severity: plugin.SeverityError})
		return nil, issues, nil
	}

	portDefs := make([]PortDef, 0, len(topo.Ports))
	portsMap := map[string]int{}
	for _, pc := range topo.Ports {
		proto := pc.Protocol
		if proto == "" {
			proto = "tcp"
		}
		scope := pc.Scope
		if scope == "" {
			scope = "perNode"
		}
		port := portValue(params, pc.Name, pc.Port)
		portDefs = append(portDefs, PortDef{Name: pc.Name, Port: port, Protocol: proto, Scope: scope})
		portsMap[pc.Name] = port
	}

	// 端口占用只做告警：重复部署时端口必然被本集群占用。
	for _, n := range nodes {
		f := req.Facts[n.HostID]
		for _, pd := range portDefs {
			if pd.Scope == "vip" {
				continue
			}
			for _, used := range f.UsedPorts {
				if used.Port == pd.Port {
					issues = append(issues, plugin.Issue{
						Path:     "nodes",
						Message:  fmt.Sprintf("主机 %s 的端口 %d 已被占用（若为本集群既有进程可忽略）", n.IP, pd.Port),
						Severity: plugin.SeverityWarning,
					})
					break
				}
			}
		}
	}

	sw := req.Plugin.Software(req.Cluster.SoftwareVersion)
	if sw == nil {
		issues = append(issues, plugin.Issue{
			Path:     "softwareVersion",
			Message:  fmt.Sprintf("插件未提供软件版本 %q", req.Cluster.SoftwareVersion),
			Severity: plugin.SeverityError,
		})
	}

	softwareMeta := map[string]any{}
	if sw != nil {
		filename := path.Base(sw.Source.URL)
		if filename == "." || filename == "" || filename == "/" {
			filename = fmt.Sprintf("%s-%s.tar.gz", req.Plugin.Name(), sw.Version)
		}
		softwareMeta = map[string]any{
			"version":      sw.Version,
			"sha256":       sw.Source.SHA256,
			"artifactPath": fmt.Sprintf("artifacts://%s/%s/%s", req.Plugin.Name(), sw.Version, filename),
			"fileName":     filename,
		}
	}

	plan := &Plan{
		ClusterID:     req.Cluster.ID,
		ClusterName:   req.Cluster.Name,
		PluginName:    req.Plugin.Name(),
		PluginVersion: req.Plugin.Version(),
		PluginRoot:    req.Plugin.Manifest.Root,
		Topology:      topo.Name,
		Software:      req.Cluster.SoftwareVersion,
		SoftwareMeta:  softwareMeta,
		Params:        params,
		Ports:         portsMap,
		PortDefs:      portDefs,
		Nodes:         nodes,
		CreatedAt:     time.Now().UTC(),
	}

	for _, phase := range plugin.Phases {
		if _, ok := topo.Steps[phase]; !ok {
			continue
		}
		sf := req.Plugin.StepFile(topo.Name, phase)
		if sf == nil {
			issues = append(issues, plugin.Issue{
				Path:     "topologies." + topo.Name + ".steps." + phase,
				Message:  "步骤文件未加载",
				Severity: plugin.SeverityError,
			})
			continue
		}
		pp := PhasePlan{Name: phase}
		for _, step := range sf.Steps {
			pp.Steps = append(pp.Steps, buildStepPlan(topo, sf, phase, step, nodes))
		}
		if len(pp.Steps) > 0 {
			plan.Phases = append(plan.Phases, pp)
		}
	}

	// manifest.health 中的健康检查统一展开为 verify 阶段末尾的步骤：
	// 部署时的 verify 阶段与单独的“健康校验”任务都会执行并按检查项汇总。
	if healthSteps := buildHealthSteps(req.Plugin.Manifest.Health, topo, nodes, plan.Phases); len(healthSteps) > 0 {
		attachHealthSteps(plan, healthSteps)
	}

	return plan, issues, nil
}

// buildHealthSteps 把 manifest.health 展开为步骤计划（仅追加到 verify 阶段）。
func buildHealthSteps(checks []plugin.Check, topo *plugin.Topology, nodes []Node, existing []PhasePlan) []StepPlan {
	used := map[string]bool{}
	for _, p := range existing {
		for _, s := range p.Steps {
			used[s.StepID] = true
		}
	}
	primary := primaryRole(topo)
	out := make([]StepPlan, 0, len(checks))
	for _, c := range checks {
		if c.Check == nil {
			continue
		}
		targets := resolveTargets(c.Scope.Targets, nodes, primary)
		if len(targets) == 0 {
			continue
		}
		id := "health-" + c.ID
		for n := 1; used[id]; n++ {
			id = fmt.Sprintf("health-%s-%d", c.ID, n)
		}
		used[id] = true
		severity := firstNonEmpty(c.Severity, HealthSeverityCritical)
		act := *c.Check
		timeout := firstNonEmpty(c.Timeout, "30s")
		if act.Timeout == "" {
			act.Timeout = timeout
		}
		out = append(out, StepPlan{
			Phase:          "verify",
			StepID:         id,
			Name:           "健康检查: " + c.Name,
			Description:    "manifest.health/" + c.ID,
			Order:          "parallel",
			Concurrency:    10,
			Targets:        targets,
			When:           c.When,
			Timeout:        timeout,
			OnFailure:      "abort",
			AlwaysRun:      true,
			Actions:        []plugin.Action{act},
			HealthID:       c.ID,
			HealthSeverity: severity,
			HealthRolling:  c.Rolling,
		})
	}
	return out
}

// attachHealthSteps 把健康检查步骤并入 verify 阶段；没有 verify 阶段时补一个。
func attachHealthSteps(plan *Plan, steps []StepPlan) {
	for i := range plan.Phases {
		if plan.Phases[i].Name == "verify" {
			plan.Phases[i].Steps = append(plan.Phases[i].Steps, steps...)
			return
		}
	}
	plan.Phases = append(plan.Phases, PhasePlan{Name: "verify", Steps: steps})
}

func buildStepPlan(topo *plugin.Topology, sf *plugin.StepFile, phase string, s plugin.Step, nodes []Node) StepPlan {
	timeout := firstNonEmpty(s.Timeout, sf.Defaults.Timeout, "300s")
	order := firstNonEmpty(s.Scope.Order, sf.Defaults.Scope.Order, "parallel")
	concurrency := s.Scope.Concurrency
	if concurrency == 0 {
		concurrency = sf.Defaults.Scope.Concurrency
	}
	onFailure := firstNonEmpty(s.OnFailure, sf.Defaults.OnFailure, "abort")

	retry := s.Retry
	if retry.Times == 0 && retry.Interval == "" && retry.On == "" {
		retry = sf.Defaults.Retry
	}

	targetsSpec := s.Scope.Targets
	if targetsSpec.IsIndexes() == false && targetsSpec.Raw == "" {
		targetsSpec = sf.Defaults.Scope.Targets
	}

	return StepPlan{
		Phase:       phase,
		StepID:      s.ID,
		Name:        s.Name,
		Description: s.Description,
		Order:       order,
		Concurrency: concurrency,
		Targets:     resolveTargets(targetsSpec, nodes, primaryRole(topo)),
		When:        s.When,
		Timeout:     timeout,
		Times:       retry.Times,
		Interval:    firstNonEmpty(retry.Interval, "5s"),
		MaxInterval: firstNonEmpty(retry.MaxInterval, "60s"),
		RetryOn:     retry.On,
		OnFailure:   onFailure,
		Sensitive:   s.Sensitive,
		AlwaysRun:   s.AlwaysRun,
		Check:       s.Check,
		Actions:     s.Actions,
		Verify:      s.Verify,
	}
}

func assignRoles(topo *plugin.Topology, hosts []store.Host, facts map[uint64]executor.Facts, preset map[uint64]string) ([]Node, error) {
	order := make([]string, 0, len(topo.Roles))
	for _, name := range topo.RoleOrder {
		role, ok := topo.Roles[name]
		if !ok {
			continue
		}
		if role.IsColocated() {
			continue
		}
		order = append(order, name)
	}
	for name, role := range topo.Roles {
		if role.IsColocated() {
			continue
		}
		found := false
		for _, existing := range order {
			if existing == name {
				found = true
				break
			}
		}
		if !found {
			order = append(order, name)
		}
	}
	if len(order) == 0 {
		return nil, fmt.Errorf("拓扑没有可分配的角色")
	}

	quota := map[string]int{}
	assigned := map[string][]store.Host{}
	if len(preset) > 0 {
		byRole := map[string][]store.Host{}
		for _, h := range hosts {
			role, ok := preset[h.ID]
			if !ok {
				return nil, fmt.Errorf("主机 %s 未指定角色", h.Name)
			}
			if _, exists := topo.Roles[role]; !exists {
				return nil, fmt.Errorf("主机 %s 指定的角色 %q 不存在", h.Name, role)
			}
			byRole[role] = append(byRole[role], h)
		}
		for _, name := range order {
			role := topo.Roles[name]
			list := byRole[name]
			if len(list) < role.Min {
				return nil, fmt.Errorf("角色 %s 至少需要 %d 个节点，当前 %d 个", name, role.Min, len(list))
			}
			if len(list) > role.Max {
				return nil, fmt.Errorf("角色 %s 最多允许 %d 个节点，当前 %d 个", name, role.Max, len(list))
			}
			quota[name] = len(list)
			assigned[name] = list
		}
	} else {
		total := 0
		for _, name := range order {
			role := topo.Roles[name]
			quota[name] = role.Min
			total += role.Min
		}
		if total > len(hosts) {
			return nil, fmt.Errorf("角色最少节点数之和 %d 超过所选主机数 %d", total, len(hosts))
		}
		for total < len(hosts) {
			progress := false
			for _, name := range order {
				if total >= len(hosts) {
					break
				}
				if quota[name] < topo.Roles[name].Max {
					quota[name]++
					total++
					progress = true
				}
			}
			if !progress {
				return nil, fmt.Errorf("所选主机数 %d 超过角色容量上限", len(hosts))
			}
		}
		idx := 0
		for _, name := range order {
			n := quota[name]
			assigned[name] = hosts[idx : idx+n]
			idx += n
		}
	}

	var nodes []Node
	for _, name := range order {
		role := topo.Roles[name]
		for _, h := range assigned[name] {
			roles := []string{name}
			roles = append(roles, role.AlsoRuns...)
			node := Node{
				Index:  len(nodes),
				HostID: h.ID,
				Name:   hostName(h),
				IP:     h.IP,
				Role:   name,
				Roles:  roles,
			}
			if f, ok := facts[h.ID]; ok {
				node.Facts = FactsToMap(f)
			}
			nodes = append(nodes, node)
		}
	}

	if primary := primaryRole(topo); primary != "" {
		for i := range nodes {
			if nodes[i].Role == primary {
				nodes[0], nodes[i] = nodes[i], nodes[0]
				break
			}
		}
	}
	for i := range nodes {
		nodes[i].Index = i
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("没有可用节点")
	}
	return nodes, nil
}

func resolveTargets(spec plugin.TargetSpec, nodes []Node, primary string) []int {
	all := make([]int, 0, len(nodes))
	for _, n := range nodes {
		all = append(all, n.Index)
	}
	if spec.IsIndexes() {
		out := make([]int, 0, len(spec.Indexes))
		for _, idx := range spec.Indexes {
			for _, n := range nodes {
				if n.Index == idx {
					out = append(out, idx)
				}
			}
		}
		return out
	}
	switch strings.TrimSpace(spec.Raw) {
	case "", "all":
		return all
	case "first":
		if len(all) == 0 {
			return nil
		}
		return all[:1]
	case "primary":
		return filterNodes(nodes, func(n Node) bool { return n.Role == primary })
	case "all-except-primary":
		return filterNodes(nodes, func(n Node) bool { return n.Role != primary })
	default:
		if strings.HasPrefix(spec.Raw, "role:") {
			role := strings.TrimPrefix(spec.Raw, "role:")
			return filterNodes(nodes, func(n Node) bool {
				for _, r := range n.Roles {
					if r == role {
						return true
					}
				}
				return false
			})
		}
		return all
	}
}

func filterNodes(nodes []Node, keep func(Node) bool) []int {
	out := make([]int, 0, len(nodes))
	for _, n := range nodes {
		if keep(n) {
			out = append(out, n.Index)
		}
	}
	return out
}

func primaryRole(topo *plugin.Topology) string {
	for name, role := range topo.Roles {
		if role.Primary {
			return name
		}
	}
	return ""
}

func hostName(h store.Host) string {
	if h.Hostname != "" {
		return h.Hostname
	}
	if h.Name != "" {
		return h.Name
	}
	return h.IP
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// HasErrors 判断问题列表中是否包含错误。
func HasErrors(issues []plugin.Issue) bool {
	for _, i := range issues {
		if i.Severity == plugin.SeverityError {
			return true
		}
	}
	return false
}
