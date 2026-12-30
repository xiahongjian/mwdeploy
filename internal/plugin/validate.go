package plugin

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mwdeploy/mwdeploy/internal/pkg/pathx"
	"github.com/mwdeploy/mwdeploy/internal/pkg/semver"
	"github.com/mwdeploy/mwdeploy/internal/template"
)

// 问题级别。
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Issue 是一条校验问题。
type Issue struct {
	Path     string `json:"path"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
}

func (i Issue) String() string {
	return fmt.Sprintf("[%s] %s: %s", i.Severity, i.Path, i.Message)
}

// ValidateResult 是一次插件校验的完整结果。
type ValidateResult struct {
	Root       string
	Manifest   *Manifest
	Schema     *ParamSchema
	StepFiles  map[string]*StepFile
	Issues     []Issue
	Compatible bool
}

// HasErrors 判断是否存在错误级问题。
func (r *ValidateResult) HasErrors() bool {
	for _, i := range r.Issues {
		if i.Severity == SeverityError {
			return true
		}
	}
	return false
}

func (r *ValidateResult) add(severity, path, format string, args ...any) {
	r.Issues = append(r.Issues, Issue{Path: path, Message: fmt.Sprintf(format, args...), Severity: severity})
}

func (r *ValidateResult) errorf(path, format string, args ...any) {
	r.add(SeverityError, path, format, args...)
}

func (r *ValidateResult) warnf(path, format string, args ...any) {
	r.add(SeverityWarning, path, format, args...)
}

var (
	nameRe     = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)
	stepIDRe   = regexp.MustCompile(`^[a-z][a-z0-9-]{2,63}$`)
	sha256Re   = regexp.MustCompile(`^[a-f0-9]{64}$`)
	paramRefRe = regexp.MustCompile(`params\.([a-zA-Z_][a-zA-Z0-9_]*)`)
)

var actionWhitelist = map[string]bool{
	"command": true, "script": true, "upload": true, "template": true,
	"wait": true, "assert": true, "sleep": true, "baseline": true,
}

var baselineModules = map[string]bool{
	"hosts": true, "selinux": true, "swap": true, "ulimit": true, "sysctl": true,
	"firewalld": true, "chrony": true, "timezone": true, "thp": true, "users": true,
}

var categories = map[string]bool{
	"database": true, "cache": true, "message": true, "web": true,
	"search": true, "storage": true, "other": true,
}

var osFamilies = map[string]bool{"rhel": true, "debian": true, "suse": true, "generic": true}

// ValidateDir 校验一个插件目录。
func ValidateDir(root, platformVersion string) (*ValidateResult, error) {
	res := &ValidateResult{
		Root:       root,
		StepFiles:  map[string]*StepFile{},
		Compatible: true,
	}
	m, err := ParseManifest(root)
	if err != nil {
		return nil, err
	}
	res.Manifest = m

	// JSON Schema 结构校验（内嵌 schema，不依赖插件目录相对路径）
	if raw, rerr := os.ReadFile(StepFilePath(root, "manifest.yaml")); rerr == nil {
		if schemaIssues, serr := validateManifestDoc(raw); serr != nil {
			res.warnf("manifest.yaml", "JSON Schema 校验跳过: %v", serr)
		} else {
			res.Issues = append(res.Issues, schemaIssues...)
		}
	}

	res.validateMetadata()
	res.validatePlatform(platformVersion)
	res.validateSoftware()
	res.validateParams()
	res.validateTopologies()
	res.validateHealth()
	return res, nil
}

func (r *ValidateResult) validateMetadata() {
	m := r.Manifest
	if m.APIVersion != APIVersion {
		r.errorf("apiVersion", "必须为 %s，当前为 %q", APIVersion, m.APIVersion)
	}
	if m.Kind != KindPlugin {
		r.errorf("kind", "必须为 %s，当前为 %q", KindPlugin, m.Kind)
	}
	if !nameRe.MatchString(m.Metadata.Name) {
		r.errorf("metadata.name", "必须匹配 ^[a-z][a-z0-9-]{1,31}$，当前为 %q", m.Metadata.Name)
	}
	if _, err := semver.Parse(m.Metadata.Version); err != nil {
		r.errorf("metadata.version", "不是合法 SemVer: %s", m.Metadata.Version)
	}
	if strings.TrimSpace(m.Metadata.DisplayName) == "" {
		r.errorf("metadata.displayName", "不能为空")
	}
	if !categories[m.Metadata.Category] {
		r.errorf("metadata.category", "取值非法: %q", m.Metadata.Category)
	}
	if m.Metadata.Icon != "" {
		if _, err := pathx.SafeRel(m.Metadata.Icon); err != nil {
			r.errorf("metadata.icon", "%v", err)
		} else if !fileExists(StepFilePath(r.Root, m.Metadata.Icon)) {
			r.errorf("metadata.icon", "图标文件不存在: %s", m.Metadata.Icon)
		}
	}
}

func (r *ValidateResult) validatePlatform(platformVersion string) {
	m := r.Manifest
	if strings.TrimSpace(m.Platform.Compat) == "" {
		r.errorf("platform.compat", "不能为空")
	} else {
		constraints, err := semver.ParseConstraints(m.Platform.Compat)
		if err != nil {
			r.errorf("platform.compat", "约束表达式非法: %v", err)
		} else if pv, perr := semver.Parse(platformVersion); perr == nil {
			if !constraints.Check(pv) {
				r.Compatible = false
				r.warnf("platform.compat", "插件要求 %s，当前平台 %s 不满足", m.Platform.Compat, pv)
			}
		}
	}
	if len(m.Platform.OS) == 0 {
		r.errorf("platform.os", "至少声明一个受支持的操作系统")
	}
	for i, os := range m.Platform.OS {
		path := fmt.Sprintf("platform.os[%d]", i)
		if !osFamilies[os.Family] {
			r.errorf(path+".family", "取值非法: %q", os.Family)
		}
		if len(os.Versions) == 0 {
			r.warnf(path+".versions", "未声明版本，将匹配该家族全部版本")
		}
	}
	if len(m.Platform.Arch) == 0 {
		r.errorf("platform.arch", "至少声明一种架构")
	}
}

func (r *ValidateResult) validateSoftware() {
	m := r.Manifest
	if len(m.Software) == 0 {
		r.errorf("software", "至少声明一个软件版本")
		return
	}
	defaults := 0
	for i, s := range m.Software {
		path := fmt.Sprintf("software[%d]", i)
		if strings.TrimSpace(s.Version) == "" {
			r.errorf(path+".version", "不能为空")
		}
		if s.Default {
			defaults++
		}
		if s.Source.Type == "" {
			r.errorf(path+".source.type", "不能为空（url、file 或 package）")
		}
		if s.Source.SHA256 != "" && !sha256Re.MatchString(strings.ToLower(s.Source.SHA256)) {
			r.errorf(path+".source.sha256", "必须是 64 位十六进制")
		}
		if s.Source.Type == "url" && s.Source.URL == "" {
			r.errorf(path+".source.url", "type=url 时必须提供 url")
		}
		if s.Source.Type == "file" {
			if s.Source.File == "" {
				r.errorf(path+".source.file", "type=file 时必须提供 file")
			} else if _, err := pathx.SafeRel(s.Source.File); err != nil {
				r.errorf(path+".source.file", "%v", err)
			} else if !fileExists(StepFilePath(r.Root, s.Source.File)) {
				r.errorf(path+".source.file", "文件不存在: %s", s.Source.File)
			}
		}
	}
	if defaults != 1 {
		r.errorf("software", "必须且只能有一个 default: true，当前 %d 个", defaults)
	}
}

func (r *ValidateResult) validateParams() {
	m := r.Manifest
	if m.Params.Schema == "" {
		r.errorf("params.schema", "不能为空")
		return
	}
	rel, err := pathx.SafeRel(m.Params.Schema)
	if err != nil {
		r.errorf("params.schema", "%v", err)
		return
	}
	data, err := os.ReadFile(StepFilePath(r.Root, rel))
	if err != nil {
		r.errorf("params.schema", "文件不存在: %s", rel)
		return
	}
	schema, err := ParseParamSchema(data)
	if err != nil {
		r.errorf("params.schema", "%v", err)
		return
	}
	r.Schema = schema
	for name, p := range schema.Properties {
		if p.Title == "" {
			r.errorf("params."+name+".title", "缺少 title，前端无法渲染")
		}
	}
}

func (r *ValidateResult) validateTopologies() {
	m := r.Manifest
	if len(m.Topologies) == 0 {
		r.errorf("topologies", "至少声明一个拓扑")
		return
	}
	seen := map[string]bool{}
	for i := range m.Topologies {
		t := &m.Topologies[i]
		path := fmt.Sprintf("topologies[%d]", i)
		if !nameRe.MatchString(t.Name) {
			r.errorf(path+".name", "名称非法: %q", t.Name)
		}
		if seen[t.Name] {
			r.errorf(path+".name", "拓扑名称重复: %q", t.Name)
		}
		seen[t.Name] = true
		if strings.TrimSpace(t.DisplayName) == "" {
			r.errorf(path+".displayName", "不能为空")
		}
		r.validateTopologyRoles(path, t)
		r.validatePorts(path, t)
		r.validateTopologySteps(path, t)
	}
}

func (r *ValidateResult) validateTopologyRoles(path string, t *Topology) {
	if t.NodeRange.Min < 1 {
		r.errorf(path+".nodeRange.min", "必须大于等于 1")
	}
	if t.NodeRange.Max < t.NodeRange.Min {
		r.errorf(path+".nodeRange.max", "不得小于 min")
	}
	if len(t.Roles) == 0 {
		r.errorf(path+".roles", "至少声明一个角色")
		return
	}
	if len(t.RoleOrder) != len(t.Roles) {
		r.warnf(path+".roles", "未能确定声明顺序，将使用随机顺序分配")
	}

	primaries := 0
	dedicatedMin, dedicatedMax := 0, 0
	colocated := map[string]Role{}

	for name, role := range t.Roles {
		rp := path + ".roles." + name
		if strings.TrimSpace(role.DisplayName) == "" {
			r.errorf(rp+".displayName", "不能为空")
		}
		if role.Assign != "" && role.Assign != "dedicated" && role.Assign != "colocated" {
			r.errorf(rp+".assign", "仅支持 dedicated 或 colocated")
		}
		if role.Min < 0 || role.Max < role.Min {
			r.errorf(rp, "min/max 非法：min=%d max=%d", role.Min, role.Max)
		}
		if role.Primary {
			primaries++
			if role.IsColocated() {
				r.errorf(rp+".primary", "共置角色不能作为 primary")
			}

		}
		if role.IsColocated() {
			colocated[name] = role
		} else {
			dedicatedMin += role.Min
			dedicatedMax += role.Max
		}
	}

	if primaries != 1 {
		r.errorf(path+".roles", "必须且只能有一个 primary 角色，当前 %d 个", primaries)
	}
	if dedicatedMin > t.NodeRange.Max {
		r.errorf(path+".roles", "独立角色的最少节点数之和 %d 超过 nodeRange.max %d", dedicatedMin, t.NodeRange.Max)
	}
	if dedicatedMax < t.NodeRange.Min {
		r.errorf(path+".roles", "独立角色的最多节点数之和 %d 小于 nodeRange.min %d", dedicatedMax, t.NodeRange.Min)
	}

	// 共置角色必须被某个独立角色引用，且实例数落在范围内
	for name, role := range colocated {
		var sumMin, sumMax int
		referenced := false
		for _, other := range t.Roles {
			if other.IsColocated() {
				continue
			}
			for _, run := range other.AlsoRuns {
				if run == name {
					referenced = true
					sumMin += other.Min
					sumMax += other.Max
				}
			}
		}
		if !referenced {
			r.errorf(path+".roles."+name, "共置角色必须被某个独立角色的 alsoRuns 引用")
			continue
		}
		if sumMin < role.Min || sumMax > role.Max {
			r.errorf(path+".roles."+name,
				"共置实例数 %d-%d 超出声明范围 %d-%d", sumMin, sumMax, role.Min, role.Max)
		}
		if role.RequireOdd && sumMin%2 == 0 {
			r.errorf(path+".roles."+name, "要求实例数为奇数，当前最少 %d", sumMin)
		}
	}

	// 引用的共置角色必须存在
	for name, role := range t.Roles {
		for _, run := range role.AlsoRuns {
			target, ok := t.Roles[run]
			if !ok {
				r.errorf(path+".roles."+name+".alsoRuns", "引用了不存在的角色 %q", run)
				continue
			}
			if !target.IsColocated() {
				r.errorf(path+".roles."+name+".alsoRuns", "被引用角色 %q 必须声明 assign: colocated", run)
			}
		}
	}
}

func (r *ValidateResult) validatePorts(path string, t *Topology) {
	if len(t.Ports) == 0 && r.topologyUsesPorts(t) {
		// 纯配置类插件（如系统基线）不占用端口，步骤也没引用时不告警
		r.warnf(path+".ports", "未声明端口，但步骤引用了 cluster.ports.*，将无法做冲突校验与防火墙放行")
	}
	seenName := map[string]bool{}
	seenPort := map[string]bool{}
	for i, p := range t.Ports {
		pp := fmt.Sprintf("%s.ports[%d]", path, i)
		if p.Name == "" {
			r.errorf(pp+".name", "不能为空")
		} else if seenName[p.Name] {
			r.errorf(pp+".name", "端口名称重复: %q", p.Name)
		}
		seenName[p.Name] = true
		if p.Port < 1 || p.Port > 65535 {
			r.errorf(pp+".port", "端口必须在 1-65535 之间，当前 %d", p.Port)
		}
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		if proto != "tcp" && proto != "udp" {
			r.errorf(pp+".protocol", "仅支持 tcp 或 udp")
		}
		key := fmt.Sprintf("%s/%d", proto, p.Port)
		if seenPort[key] {
			r.errorf(pp+".port", "同一拓扑内端口重复: %s", key)
		}
		seenPort[key] = true
		if p.Scope != "" && p.Scope != "perNode" && p.Scope != "vip" {
			r.errorf(pp+".scope", "仅支持 perNode 或 vip")
		}
	}
}

func (r *ValidateResult) validateTopologySteps(path string, t *Topology) {
	multiNode := t.NodeRange.Max > 1
	required := []string{"precheck", "baseline", "install", "configure", "start", "verify"}
	if multiNode {
		required = append(required, "cluster")
	}
	for _, phase := range required {
		rel, ok := t.Steps[phase]
		if !ok || rel == "" {
			r.errorf(path+".steps."+phase, "多节点拓扑必须声明该阶段（除单机拓扑外）")
		}
	}
	for phase, rel := range t.Steps {
		if !isPhase(phase) {
			r.errorf(path+".steps."+phase, "未知阶段: %q", phase)
			continue
		}
		sf, ok := r.loadStepFile(path, t.Name, phase, rel)
		if !ok {
			continue
		}
		if sf.Phase != phase {
			r.errorf(path+".steps."+phase, "文件内 phase 为 %q，与声明不一致", sf.Phase)
		}
		r.validateStepFile(t.Name, phase, sf)
	}
}

func (r *ValidateResult) loadStepFile(path, topology, phase, rel string) (*StepFile, bool) {
	clean, err := pathx.SafeRel(rel)
	if err != nil {
		r.errorf(fmt.Sprintf("%s.steps.%s", path, phase), "%v", err)
		return nil, false
	}
	cacheKey := topology + "|" + phase
	if cached, ok := r.StepFiles[cacheKey]; ok {
		return cached, true
	}
	sf, err := ParseStepFile(StepFilePath(r.Root, clean))
	if err != nil {
		r.errorf(fmt.Sprintf("%s.steps.%s", path, phase), "%v", err)
		return nil, false
	}
	r.StepFiles[cacheKey] = sf
	return sf, true
}

func (r *ValidateResult) validateStepFile(topology, phase string, sf *StepFile) {
	if len(sf.Steps) == 0 {
		r.errorf("steps."+phase, "至少包含一个步骤")
		return
	}
	seen := map[string]bool{}
	for i, step := range sf.Steps {
		sp := fmt.Sprintf("steps[%s].steps[%d]", phase, i)
		if !stepIDRe.MatchString(step.ID) {
			r.errorf(sp+".id", "ID 非法: %q", step.ID)
		}
		if seen[step.ID] {
			r.errorf(sp+".id", "步骤 ID 重复: %q", step.ID)
		}
		seen[step.ID] = true
		if strings.TrimSpace(step.Name) == "" {
			r.errorf(sp+".name", "不能为空")
		}
		if phase != "baseline" && !step.AlwaysRun && step.Check == nil {
			r.errorf(sp+".check", "必须声明 check，或设置 alwaysRun: true")
		}
		if step.Check != nil {
			if step.Check.Type != "command" {
				r.errorf(sp+".check.type", "check 必须是 command 动作，当前为 %q", step.Check.Type)
			}
			r.validateAction(sp+".check", *step.Check, true)
		}
		if len(step.Actions) == 0 {
			r.errorf(sp+".actions", "至少包含一个动作")
		}
		for j, act := range step.Actions {
			r.validateAction(fmt.Sprintf("%s.actions[%d]", sp, j), act, false)
		}
		for j, act := range step.Verify {
			r.validateAction(fmt.Sprintf("%s.verify[%d]", sp, j), act, false)
		}
		switch step.OnFailure {
		case "", "abort", "continue":
		default:
			r.errorf(sp+".onFailure", "仅支持 abort 或 continue")
		}
		switch step.Scope.Order {
		case "", "parallel", "serial", "rolling":
		default:
			r.errorf(sp+".scope.order", "仅支持 parallel、serial 或 rolling")
		}
		r.validateTargets(sp+".scope.targets", step.Scope.Targets, topology)
		// 带 when 的步骤可能只在特定拓扑执行，跳过端口引用检查
		if strings.TrimSpace(step.When) == "" {
			r.validatePortRefs(sp, topology, step)
		}
	}
}

// topologyUsesPorts 判断拓扑的步骤文件是否引用了 cluster.ports.*。
func (r *ValidateResult) topologyUsesPorts(t *Topology) bool {
	for _, rel := range t.Steps {
		if rel == "" {
			continue
		}
		raw, err := os.ReadFile(StepFilePath(r.Root, rel))
		if err != nil {
			continue
		}
		if strings.Contains(string(raw), "cluster.ports.") {
			return true
		}
	}
	return false
}

var portRefRe = regexp.MustCompile(`cluster\.ports\.([A-Za-z][A-Za-z0-9]*)`)

// topologyPorts 返回指定拓扑声明的端口名集合。
func (r *ValidateResult) topologyPorts(topology string) []string {
	for i := range r.Manifest.Topologies {
		t := &r.Manifest.Topologies[i]
		if t.Name != topology {
			continue
		}
		names := make([]string, 0, len(t.Ports))
		for _, p := range t.Ports {
			names = append(names, p.Name)
		}
		return names
	}
	return nil
}

// validatePortRefs 检查步骤引用的 cluster.ports.X 是否在当前拓扑声明，
// 避免单机拓扑因引用哨兵/Router 端口而在渲染期失败。
func (r *ValidateResult) validatePortRefs(path, topology string, step Step) {
	declared := r.topologyPorts(topology)
	if len(declared) == 0 {
		return
	}
	known := make(map[string]bool, len(declared))
	for _, n := range declared {
		known[n] = true
	}

	var texts []string
	collect := func(a Action) {
		texts = append(texts, a.Run, a.Stdin, a.Src, a.Dst, a.Validate, a.Expr, a.Message, a.Dir, a.RemoteDir)
		for _, v := range a.Env {
			texts = append(texts, v)
		}
		texts = append(texts, a.Args...)
		for _, v := range a.Params {
			texts = append(texts, fmt.Sprint(v))
		}
	}
	if step.Check != nil {
		collect(*step.Check)
	}
	for _, a := range step.Actions {
		collect(a)
	}
	for _, a := range step.Verify {
		collect(a)
	}

	reported := map[string]bool{}
	for _, text := range texts {
		for _, m := range portRefRe.FindAllStringSubmatch(text, -1) {
			name := m[1]
			if known[name] || reported[name] {
				continue
			}
			reported[name] = true
			r.errorf(path, "引用了拓扑 %s 未声明的端口 cluster.ports.%s（已声明: %s）",
				topology, name, strings.Join(declared, ", "))
		}
	}
}

func (r *ValidateResult) validateAction(path string, a Action, isCheck bool) {
	if !actionWhitelist[a.Type] {
		r.errorf(path+".type", "不支持的动作类型: %q", a.Type)
		return
	}
	switch a.Type {
	case "command":
		if strings.TrimSpace(a.Run) == "" {
			r.errorf(path+".run", "command 动作必须提供 run")
		}
	case "script":
		if a.Src == "" {
			r.errorf(path+".src", "script 动作必须提供 src")
		} else {
			r.checkRelFile(path+".src", a.Src)
		}
	case "upload":
		if a.Dst == "" {
			r.errorf(path+".dst", "upload 动作必须提供 dst")
		}
		if a.Src == "" {
			r.errorf(path+".src", "upload 动作必须提供 src")
		} else if !strings.HasPrefix(a.Src, "artifacts://") {
			r.checkRelFile(path+".src", a.Src)
		}
	case "template":
		if a.Src == "" {
			r.errorf(path+".src", "template 动作必须提供 src")
		} else {
			r.checkRelFile(path+".src", a.Src)
		}
		if a.Dst == "" {
			r.errorf(path+".dst", "template 动作必须提供 dst")
		}
	case "wait":
		switch a.Until {
		case "port", "process", "file", "command", "cluster":
		default:
			r.errorf(path+".until", "仅支持 port、process、file、command 或 cluster")
		}
	case "assert":
		if strings.TrimSpace(a.Expr) == "" {
			r.errorf(path+".expr", "assert 动作必须提供 expr")
		}
	case "sleep":
		if a.Duration == "" {
			r.errorf(path+".duration", "sleep 动作必须提供 duration")
		}
	case "baseline":
		if !baselineModules[a.Module] {
			r.errorf(path+".module", "未知基线模块: %q", a.Module)
		}
	}
	if isCheck && a.Type != "command" {
		r.errorf(path, "check 只能使用 command 动作")
	}
	r.checkTemplates(path, a)
	r.scanParamRefs(path, a)
}

// checkTemplates 静态校验动作中的模板语法（不执行渲染）。
// 覆盖 message 这类只在失败路径才渲染的字段，避免上线后才暴露语法错误。
func (r *ValidateResult) checkTemplates(path string, a Action) {
	texts := []string{a.Run, a.Stdin, a.Src, a.Dst, a.Validate, a.Message}
	for _, v := range a.Env {
		texts = append(texts, v)
	}
	texts = append(texts, a.Args...)
	for _, text := range texts {
		if !strings.Contains(text, "{{") {
			continue
		}
		if err := template.New().Validate(text); err != nil {
			r.errorf(path, "%v", err)
		}
	}
}

func (r *ValidateResult) scanParamRefs(path string, a Action) {
	if r.Schema == nil {
		return
	}
	texts := []string{a.Run, a.Stdin, a.Src, a.Dst, a.Validate, a.Expr, a.Message}
	for _, v := range a.Env {
		texts = append(texts, v)
	}
	texts = append(texts, a.Args...)
	for _, text := range texts {
		for _, match := range paramRefRe.FindAllStringSubmatch(text, -1) {
			name := match[1]
			if _, ok := r.Schema.Properties[name]; !ok {
				r.warnf(path, "引用了 params.%s，但 Schema 中未定义该参数", name)
			}
		}
	}
}

func (r *ValidateResult) validateTargets(path string, spec TargetSpec, topology string) {
	if spec.IsIndexes() {
		for _, idx := range spec.Indexes {
			if idx < 0 {
				r.errorf(path, "下标不能为负数")
			}
		}
		return
	}
	raw := strings.TrimSpace(spec.Raw)
	switch {
	case raw == "", raw == "all", raw == "primary", raw == "first", raw == "all-except-primary":
		return
	case strings.HasPrefix(raw, "role:"):
		role := strings.TrimPrefix(raw, "role:")
		found := false
		for i := range r.Manifest.Topologies {
			t := &r.Manifest.Topologies[i]
			if topology != "" && t.Name != topology {
				continue
			}
			if _, ok := t.Roles[role]; ok {
				found = true
				break
			}
		}
		if !found {
			r.errorf(path, "引用了未知角色 %q", role)
		}
	default:
		r.errorf(path, "targets 取值非法: %q", raw)
	}
}

func (r *ValidateResult) validateHealth() {
	seen := map[string]bool{}
	for i, h := range r.Manifest.Health {
		path := fmt.Sprintf("health[%d]", i)
		if h.ID == "" {
			r.errorf(path+".id", "不能为空")
		} else if seen[h.ID] {
			r.errorf(path+".id", "ID 重复: %q", h.ID)
		}
		seen[h.ID] = true
		if strings.TrimSpace(h.Name) == "" {
			r.errorf(path+".name", "不能为空")
		}
		if h.Check == nil {
			r.errorf(path+".check", "必须提供检查动作")
		} else {
			r.validateAction(path+".check", *h.Check, false)
		}
		switch h.Severity {
		case "", "critical", "warning":
		default:
			r.errorf(path+".severity", "仅支持 critical 或 warning")
		}
		r.validateTargets(path+".scope.targets", h.Scope.Targets, "")
	}
}

func (r *ValidateResult) checkRelFile(path, rel string) {
	// 含模板变量的路径无法在加载期静态解析，交给运行时读取时报错
	if strings.Contains(rel, "{{") {
		return
	}
	clean, err := pathx.SafeRel(rel)
	if err != nil {
		r.errorf(path, "%v", err)
		return
	}
	if !fileExists(StepFilePath(r.Root, clean)) {
		r.errorf(path, "文件不存在: %s", rel)
	}
}

func isPhase(s string) bool {
	for _, p := range Phases {
		if p == s {
			return true
		}
	}
	return false
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// MarshalIssues 用于把问题列表序列化到数据库。
func MarshalIssues(issues []Issue) string {
	data, _ := json.Marshal(issues)
	return string(data)
}

// Digest 计算文件摘要（供 checksums 使用）。
func Digest(data []byte) string {
	return hex.EncodeToString(data)
}

// PluginDirName 返回插件标识。
func PluginDirName(m *Manifest) string {
	return filepath.Base(m.Root)
}
