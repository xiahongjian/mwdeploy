// Package engine 负责把插件声明展开为可执行计划并驱动执行。
package engine

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/plugin"
)

// Plan 是一次部署的只读执行计划。
type Plan struct {
	ClusterID     uint64         `json:"clusterId"`
	ClusterName   string         `json:"clusterName"`
	PluginName    string         `json:"pluginName"`
	PluginVersion string         `json:"pluginVersion"`
	PluginRoot    string         `json:"pluginRoot"`
	Topology      string         `json:"topology"`
	Software      string         `json:"software"`
	SoftwareMeta  map[string]any `json:"softwareMeta"`
	Params        map[string]any `json:"params"`
	Ports         map[string]int `json:"ports"`
	PortDefs      []PortDef      `json:"portDefs"`
	Nodes         []Node         `json:"nodes"`
	Phases        []PhasePlan    `json:"phases"`
	CreatedAt     time.Time      `json:"createdAt"`
}

// Node 是计划中的一台节点。
type Node struct {
	Index  int               `json:"index"`
	HostID uint64            `json:"hostId"`
	Name   string            `json:"name"`
	IP     string            `json:"ip"`
	Role   string            `json:"role"`
	Roles  []string          `json:"roles"`
	Labels map[string]string `json:"labels,omitempty"`
	Facts  map[string]any    `json:"facts,omitempty"`
}

// PortDef 是拓扑声明的端口。
type PortDef struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Scope    string `json:"scope"`
}

// PhasePlan 是一个阶段的步骤集合。
type PhasePlan struct {
	Name  string     `json:"name"`
	Steps []StepPlan `json:"steps"`
}

// StepPlan 是展开后的步骤（Targets 已解析为节点下标）。
type StepPlan struct {
	Phase       string          `json:"phase"`
	StepID      string          `json:"stepId"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Order       string          `json:"order"`
	Concurrency int             `json:"concurrency"`
	Targets     []int           `json:"targets"`
	When        string          `json:"when"`
	Timeout     string          `json:"timeout"`
	Times       int             `json:"times"`
	Interval    string          `json:"interval"`
	MaxInterval string          `json:"maxInterval"`
	RetryOn     string          `json:"retryOn"`
	OnFailure   string          `json:"onFailure"`
	Sensitive   bool            `json:"sensitive"`
	AlwaysRun   bool            `json:"alwaysRun"`
	Check       *plugin.Action  `json:"check,omitempty"`
	Actions     []plugin.Action `json:"actions"`
	Verify      []plugin.Action `json:"verify,omitempty"`

	// 以下字段仅由 manifest.health 展开的健康检查步骤使用（追加在 verify 阶段）。
	HealthID       string `json:"healthId,omitempty"`
	HealthSeverity string `json:"healthSeverity,omitempty"`
	HealthRolling  bool   `json:"healthRolling,omitempty"`
}

// Marshal 序列化为 gzip JSON。
func (p *Plan) Marshal() ([]byte, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// UnmarshalPlan 从 gzip JSON 反序列化。
func UnmarshalPlan(data []byte) (*Plan, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("计划快照为空")
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("解压计划快照失败: %w", err)
	}
	defer zr.Close()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("读取计划快照失败: %w", err)
	}
	var p Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("解析计划快照失败: %w", err)
	}
	return &p, nil
}

// NodeByIndex 按下标查找节点。
func (p *Plan) NodeByIndex(idx int) *Node {
	for i := range p.Nodes {
		if p.Nodes[i].Index == idx {
			return &p.Nodes[i]
		}
	}
	return nil
}

// PhaseIndex 返回阶段在计划中的位置。
func (p *Plan) PhaseIndex(name string) int {
	for i, ph := range p.Phases {
		if ph.Name == name {
			return i
		}
	}
	return -1
}

// TotalSteps 返回步骤总数（用于进度估算）。
func (p *Plan) TotalSteps() int {
	n := 0
	for _, ph := range p.Phases {
		n += len(ph.Steps)
	}
	return n
}
