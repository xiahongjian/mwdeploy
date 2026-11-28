// Package plugin 负责声明式插件包的解析、校验与注册。
package plugin

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// APIVersion 是当前支持的插件契约版本。
const APIVersion = "mwdeploy.io/v1alpha1"

// KindPlugin 是清单类型。
const KindPlugin = "MiddlewarePlugin"

// Phases 是固定的七个执行阶段。
var Phases = []string{"precheck", "baseline", "install", "configure", "start", "cluster", "verify"}

// Manifest 是 manifest.yaml 的完整结构。
type Manifest struct {
	APIVersion string             `yaml:"apiVersion" json:"apiVersion"`
	Kind       string             `yaml:"kind" json:"kind"`
	Metadata   Metadata           `yaml:"metadata" json:"metadata"`
	Platform   Platform           `yaml:"platform" json:"platform"`
	Software   []Software         `yaml:"software" json:"software"`
	Topologies []Topology         `yaml:"topologies" json:"topologies"`
	Params     ParamsRef          `yaml:"params" json:"params"`
	Health     []Check            `yaml:"health" json:"health"`
	Reserved   map[string]any     `yaml:"reserved" json:"reserved,omitempty"`

	// Root 是插件包在磁盘上的根目录。
	Root string `yaml:"-" json:"-"`
	// Hash 是 manifest.yaml 的 SHA256。
	Hash string `yaml:"-" json:"-"`
}

// Metadata 描述插件身份。
type Metadata struct {
	Name        string       `yaml:"name" json:"name"`
	Version     string       `yaml:"version" json:"version"`
	DisplayName string       `yaml:"displayName" json:"displayName"`
	Category    string       `yaml:"category" json:"category"`
	Description string       `yaml:"description" json:"description"`
	Vendor      string       `yaml:"vendor" json:"vendor"`
	Homepage    string       `yaml:"homepage" json:"homepage"`
	Icon        string       `yaml:"icon" json:"icon"`
	Maintainers []Maintainer `yaml:"maintainers" json:"maintainers"`
	Tags        []string     `yaml:"tags" json:"tags"`
}

// Maintainer 维护者信息。
type Maintainer struct {
	Name  string `yaml:"name" json:"name"`
	Email string `yaml:"email" json:"email"`
}

// Platform 声明插件对平台与操作系统的要求。
type Platform struct {
	Compat           string      `yaml:"compat" json:"compat"`
	OS               []OSSupport `yaml:"os" json:"os"`
	Arch             []string    `yaml:"arch" json:"arch"`
	MinMemoryMB      int         `yaml:"minMemoryMB" json:"minMemoryMB"`
	MinDiskGB        int         `yaml:"minDiskGB" json:"minDiskGB"`
	RequiresPackages []string    `yaml:"requiresPackages" json:"requiresPackages"`
}

// OSSupport 支持的操作系统家族。
type OSSupport struct {
	Family   string   `yaml:"family" json:"family"`
	Versions []string `yaml:"versions" json:"versions"`
	IDLike   []string `yaml:"idLike" json:"idLike"`
}

// Software 声明一个可部署的软件版本。
type Software struct {
	Version string         `yaml:"version" json:"version"`
	Default bool           `yaml:"default" json:"default"`
	Source  SoftwareSource `yaml:"source" json:"source"`
	Install InstallSpec    `yaml:"install" json:"install"`
}

// SoftwareSource 描述安装包来源。
type SoftwareSource struct {
	Type    string   `yaml:"type" json:"type"`
	URL     string   `yaml:"url" json:"url"`
	File    string   `yaml:"file" json:"file"`
	SHA256  string   `yaml:"sha256" json:"sha256"`
	Proxies []string `yaml:"proxies" json:"proxies"`
}

// InstallSpec 描述解包方式。
type InstallSpec struct {
	Type            string    `yaml:"type" json:"type"`
	StripComponents int       `yaml:"stripComponents" json:"stripComponents"`
	Build           BuildSpec `yaml:"build" json:"build"`
}

// BuildSpec 描述目标机编译参数。
type BuildSpec struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	Command string `yaml:"command" json:"command"`
	Timeout string `yaml:"timeout" json:"timeout"`
}

// Topology 描述一种部署形态。
type Topology struct {
	Name        string          `yaml:"name" json:"name"`
	DisplayName string          `yaml:"displayName" json:"displayName"`
	Description string          `yaml:"description" json:"description"`
	NodeRange   NodeRange       `yaml:"nodeRange" json:"nodeRange"`
	Inherit     string          `yaml:"inherit" json:"inherit"`
	Roles       map[string]Role `yaml:"roles" json:"roles"`
	Ports       []PortClaim     `yaml:"ports" json:"ports"`
	Steps       map[string]string `yaml:"steps" json:"steps"`

	// RoleOrder 保持 manifest 中 roles 的声明顺序。
	RoleOrder []string `yaml:"-" json:"roleOrder"`
}

// NodeRange 是节点数范围。
type NodeRange struct {
	Min int `yaml:"min" json:"min"`
	Max int `yaml:"max" json:"max"`
}

// Role 是拓扑中的一种节点角色。
type Role struct {
	DisplayName string   `yaml:"displayName" json:"displayName"`
	Assign      string   `yaml:"assign" json:"assign"`
	Min         int      `yaml:"min" json:"min"`
	Max         int      `yaml:"max" json:"max"`
	Primary     bool     `yaml:"primary" json:"primary"`
	AlsoRuns    []string `yaml:"alsoRuns" json:"alsoRuns"`
	RequireOdd  bool     `yaml:"requireOdd" json:"requireOdd"`
}

// IsColocated 判断角色是否与其它角色共置。
func (r Role) IsColocated() bool { return r.Assign == "colocated" }

// PortClaim 声明端口占用。
type PortClaim struct {
	Name     string `yaml:"name" json:"name"`
	Port     int    `yaml:"port" json:"port"`
	Protocol string `yaml:"protocol" json:"protocol"`
	Scope    string `yaml:"scope" json:"scope"`
}

// ParamsRef 指向参数 Schema。
type ParamsRef struct {
	Schema  string       `yaml:"schema" json:"schema"`
	Groups  []ParamGroup `yaml:"groups" json:"groups"`
	Presets []Preset     `yaml:"presets" json:"presets"`
}

// ParamGroup 是表单分组。
type ParamGroup struct {
	Key       string `yaml:"key" json:"key"`
	Title     string `yaml:"title" json:"title"`
	Collapsed bool   `yaml:"collapsed" json:"collapsed"`
}

// Preset 是参数预设。
type Preset struct {
	Name   string         `yaml:"name" json:"name"`
	Values map[string]any `yaml:"values" json:"values"`
}

// Check 是健康检查定义。
type Check struct {
	ID       string  `yaml:"id" json:"id"`
	Name     string  `yaml:"name" json:"name"`
	When     string  `yaml:"when" json:"when"`
	Scope    Scope   `yaml:"scope" json:"scope"`
	Rolling  bool    `yaml:"rolling" json:"rolling"`
	Timeout  string  `yaml:"timeout" json:"timeout"`
	Severity string  `yaml:"severity" json:"severity"`
	Check    *Action `yaml:"check" json:"check"`
}

// StepFile 是一个阶段文件。
type StepFile struct {
	Phase    string       `yaml:"phase" json:"phase"`
	Defaults StepDefaults `yaml:"defaults" json:"defaults"`
	Steps    []Step       `yaml:"steps" json:"steps"`
}

// StepDefaults 是阶段内步骤的默认值。
type StepDefaults struct {
	Timeout   string `yaml:"timeout" json:"timeout"`
	Retry     Retry  `yaml:"retry" json:"retry"`
	Scope     Scope  `yaml:"scope" json:"scope"`
	OnFailure string `yaml:"onFailure" json:"onFailure"`
}

// Step 是一个可执行步骤。
type Step struct {
	ID          string   `yaml:"id" json:"id"`
	Name        string   `yaml:"name" json:"name"`
	Description string   `yaml:"description" json:"description"`
	Scope       Scope    `yaml:"scope" json:"scope"`
	When        string   `yaml:"when" json:"when"`
	Timeout     string   `yaml:"timeout" json:"timeout"`
	Retry       Retry    `yaml:"retry" json:"retry"`
	OnFailure   string   `yaml:"onFailure" json:"onFailure"`
	Sensitive   bool     `yaml:"sensitive" json:"sensitive"`
	AlwaysRun   bool     `yaml:"alwaysRun" json:"alwaysRun"`
	Check       *Action  `yaml:"check" json:"check"`
	Actions     []Action `yaml:"actions" json:"actions"`
	Verify      []Action `yaml:"verify" json:"verify"`
}

// Scope 描述执行范围与顺序。
type Scope struct {
	Targets     TargetSpec `yaml:"targets" json:"targets"`
	Order       string     `yaml:"order" json:"order"`
	Concurrency int        `yaml:"concurrency" json:"concurrency"`
}

// Retry 描述重试策略。
type Retry struct {
	Times       int    `yaml:"times" json:"times"`
	Interval    string `yaml:"interval" json:"interval"`
	MaxInterval string `yaml:"maxInterval" json:"maxInterval"`
	On          string `yaml:"on" json:"on"`
}

// Action 是步骤内的原子动作。
type Action struct {
	Type string `yaml:"type" json:"type"`
	Name string `yaml:"name" json:"name"`

	// command
	Run            string            `yaml:"run" json:"run"`
	Sudo           bool              `yaml:"sudo" json:"sudo"`
	Env            map[string]string `yaml:"env" json:"env"`
	Dir            string            `yaml:"dir" json:"dir"`
	Stdin          string            `yaml:"stdin" json:"stdin"`
	Timeout        string            `yaml:"timeout" json:"timeout"`
	IgnoreExitCode bool              `yaml:"ignoreExitCode" json:"ignoreExitCode"`
	RedactStdin    *bool             `yaml:"redactStdin" json:"redactStdin"`
	Expect         *Expect           `yaml:"expect" json:"expect"`

	// script
	Src         string   `yaml:"src" json:"src"`
	Interpreter string   `yaml:"interpreter" json:"interpreter"`
	Args        []string `yaml:"args" json:"args"`
	Cleanup     *bool    `yaml:"cleanup" json:"cleanup"`
	RemoteDir   string   `yaml:"remoteDir" json:"remoteDir"`
	Checksum    string   `yaml:"checksum" json:"checksum"`

	// upload / template
	Dst             string `yaml:"dst" json:"dst"`
	Mode            string `yaml:"mode" json:"mode"`
	Owner           string `yaml:"owner" json:"owner"`
	Backup          *bool  `yaml:"backup" json:"backup"`
	KeepBackups     int    `yaml:"keepBackups" json:"keepBackups"`
	CreateDirs      *bool  `yaml:"createDirs" json:"createDirs"`
	SkipIfUnchanged *bool  `yaml:"skipIfUnchanged" json:"skipIfUnchanged"`
	Validate        string `yaml:"validate" json:"validate"`

	// wait
	Until    string         `yaml:"until" json:"until"`
	Params   map[string]any `yaml:"params" json:"params"`
	Interval string         `yaml:"interval" json:"interval"`

	// assert
	Expr    string `yaml:"expr" json:"expr"`
	Message string `yaml:"message" json:"message"`

	// sleep
	Duration string `yaml:"duration" json:"duration"`

	// baseline
	Module string         `yaml:"module" json:"module"`

	// When 是动作级条件，为 false 时跳过该动作。
	When string `yaml:"when" json:"when"`
}

// Expect 是命令结果的断言条件。
type Expect struct {
	ExitCode         *int   `yaml:"exitCode" json:"exitCode"`
	StdoutContains   string `yaml:"stdoutContains" json:"stdoutContains"`
	StdoutMatches    string `yaml:"stdoutMatches" json:"stdoutMatches"`
	StderrContains   string `yaml:"stderrContains" json:"stderrContains"`
	StderrNotMatches string `yaml:"stderrNotMatches" json:"stderrNotMatches"`
}

// TargetSpec 支持 `all`、`role:x`、`primary`、`[0,1]` 三种写法。
type TargetSpec struct {
	Raw     string
	Indexes []int
}

// String 返回可读表示。
func (t TargetSpec) String() string {
	if len(t.Indexes) > 0 {
		return fmt.Sprintf("%v", t.Indexes)
	}
	if t.Raw == "" {
		return "all"
	}
	return t.Raw
}

// IsIndexes 判断是否按下标指定。
func (t TargetSpec) IsIndexes() bool { return len(t.Indexes) > 0 }

// UnmarshalYAML 处理字符串与数组两种写法。
func (t *TargetSpec) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		t.Raw = node.Value
		return nil
	case yaml.SequenceNode:
		var idx []int
		if err := node.Decode(&idx); err != nil {
			return fmt.Errorf("targets 数组必须是整数下标: %w", err)
		}
		t.Indexes = idx
		return nil
	default:
		return fmt.Errorf("targets 必须是字符串或整数数组")
	}
}

// MarshalYAML 输出原始写法。
func (t TargetSpec) MarshalYAML() (any, error) {
	if len(t.Indexes) > 0 {
		return t.Indexes, nil
	}
	if t.Raw == "" {
		return "all", nil
	}
	return t.Raw, nil
}
