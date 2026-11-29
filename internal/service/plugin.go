package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/plugin"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// PluginService 提供插件查询与重载能力。
type PluginService struct {
	registry *plugin.Registry
	repo     *store.PluginRepo
}

// NewPluginService 创建插件服务。
func NewPluginService(registry *plugin.Registry, repo *store.PluginRepo) *PluginService {
	return &PluginService{registry: registry, repo: repo}
}

// RoleVO 是角色的前端视图。
type RoleVO struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"displayName"`
	Assign      string   `json:"assign"`
	Min         int      `json:"min"`
	Max         int      `json:"max"`
	Primary     bool     `json:"primary"`
	AlsoRuns    []string `json:"alsoRuns"`
	RequireOdd  bool     `json:"requireOdd"`
}

// PortVO 是端口声明的前端视图。
type PortVO struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Scope    string `json:"scope"`
}

// TopologyVO 是拓扑的前端视图。
type TopologyVO struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description"`
	NodeMin     int      `json:"nodeMin"`
	NodeMax     int      `json:"nodeMax"`
	Roles       []RoleVO `json:"roles"`
	Ports       []PortVO `json:"ports"`
	MultiNode   bool     `json:"multiNode"`
}

// PluginVersionVO 是插件版本视图。
type PluginVersionVO struct {
	Version          string         `json:"version"`
	Status           string         `json:"status"`
	Source           string         `json:"source"`
	APIVersion       string         `json:"apiVersion"`
	SoftwareVersions []string       `json:"softwareVersions"`
	DefaultSoftware  string         `json:"defaultSoftware"`
	Topologies       []TopologyVO   `json:"topologies"`
	Issues           []plugin.Issue `json:"issues"`
	LoadedAt         time.Time      `json:"loadedAt"`
}

// PluginGroupVO 是同名插件的版本集合。
type PluginGroupVO struct {
	Name          string            `json:"name"`
	DisplayName   string            `json:"displayName"`
	Category      string            `json:"category"`
	Description   string            `json:"description"`
	Icon          string            `json:"icon"`
	LatestVersion string            `json:"latestVersion"`
	Versions      []PluginVersionVO `json:"versions"`
}

// Sync 把内存中的插件状态持久化到数据库。
func (s *PluginService) Sync(ctx context.Context, list []*plugin.Plugin) error {
	if s.repo == nil {
		return nil
	}
	keep := make(map[string]bool, len(list))
	for _, p := range list {
		keep[p.Key()] = true
		rec := toPluginRecord(p)
		if err := s.repo.Upsert(ctx, rec); err != nil {
			return errs.Internal("保存插件信息失败").Wrap(err)
		}
	}
	if err := s.repo.MarkRemoved(ctx, keep); err != nil {
		return errs.Internal("更新插件状态失败").Wrap(err)
	}
	return nil
}

func toPluginRecord(p *plugin.Plugin) *store.Plugin {
	m := p.Manifest
	versions := make([]string, 0, len(m.Software))
	for _, s := range m.Software {
		versions = append(versions, s.Version)
	}
	tops := make([]map[string]any, 0, len(m.Topologies))
	for _, t := range m.Topologies {
		tops = append(tops, map[string]any{
			"name":        t.Name,
			"displayName": t.DisplayName,
			"nodeMin":     t.NodeRange.Min,
			"nodeMax":     t.NodeRange.Max,
		})
	}
	softwareJSON, _ := json.Marshal(versions)
	topJSON, _ := json.Marshal(tops)
	loadedAt := p.LoadedAt
	return &store.Plugin{
		Name:             m.Metadata.Name,
		Version:          m.Metadata.Version,
		APIVersion:       m.APIVersion,
		DisplayName:      m.Metadata.DisplayName,
		Category:         m.Metadata.Category,
		Path:             m.Root,
		ManifestHash:     m.Hash,
		Status:           p.Status,
		ErrorJSON:        plugin.MarshalIssues(p.Issues),
		SoftwareVersions: string(softwareJSON),
		Topologies:       string(topJSON),
		LoadedAt:         &loadedAt,
	}
}

// List 返回按名称聚合的插件列表。
func (s *PluginService) List() []PluginGroupVO {
	all := s.registry.List()
	groups := map[string]*PluginGroupVO{}
	var order []string
	for _, p := range all {
		m := p.Manifest
		group, ok := groups[p.Name()]
		if !ok {
			group = &PluginGroupVO{
				Name:        p.Name(),
				DisplayName: m.Metadata.DisplayName,
				Category:    m.Metadata.Category,
				Description: m.Metadata.Description,
				Icon:        m.Metadata.Icon,
				Versions:    []PluginVersionVO{},
			}
			groups[p.Name()] = group
			order = append(order, p.Name())
		}
		if group.LatestVersion == "" {
			group.LatestVersion = p.Version()
		}
		group.Versions = append(group.Versions, toVersionVO(p))
	}
	out := make([]PluginGroupVO, 0, len(order))
	for _, name := range order {
		out = append(out, *groups[name])
	}
	return out
}

// nonNilIssues 保证切片字段序列化为 [] 而不是 null。
// 前端把 issues 声明为必填数组，接口契约需要与之一致。
func nonNilIssues(issues []plugin.Issue) []plugin.Issue {
	if issues == nil {
		return []plugin.Issue{}
	}
	return issues
}

func toVersionVO(p *plugin.Plugin) PluginVersionVO {
	m := p.Manifest
	source := p.Source
	if source == "" {
		source = plugin.SourceExternal
	}
	vo := PluginVersionVO{
		Version:          p.Version(),
		Status:           p.Status,
		Source:           source,
		APIVersion:       m.APIVersion,
		Issues:           nonNilIssues(p.Issues),
		LoadedAt:         p.LoadedAt,
		SoftwareVersions: []string{},
		Topologies:       []TopologyVO{},
	}
	for _, s := range m.Software {
		vo.SoftwareVersions = append(vo.SoftwareVersions, s.Version)
		if s.Default {
			vo.DefaultSoftware = s.Version
		}
	}
	for i := range m.Topologies {
		t := &m.Topologies[i]
		tv := TopologyVO{
			Name:        t.Name,
			DisplayName: t.DisplayName,
			Description: t.Description,
			NodeMin:     t.NodeRange.Min,
			NodeMax:     t.NodeRange.Max,
			MultiNode:   t.NodeRange.Max > 1,
		}
		order := t.RoleOrder
		if len(order) == 0 {
			for name := range t.Roles {
				order = append(order, name)
			}
		}
		for _, name := range order {
			role, ok := t.Roles[name]
			if !ok {
				continue
			}
			assign := role.Assign
			if assign == "" {
				assign = "dedicated"
			}
			tv.Roles = append(tv.Roles, RoleVO{
				Name:        name,
				DisplayName: role.DisplayName,
				Assign:      assign,
				Min:         role.Min,
				Max:         role.Max,
				Primary:     role.Primary,
				AlsoRuns:    role.AlsoRuns,
				RequireOdd:  role.RequireOdd,
			})
		}
		for _, port := range t.Ports {
			proto := port.Protocol
			if proto == "" {
				proto = "tcp"
			}
			scope := port.Scope
			if scope == "" {
				scope = "perNode"
			}
			tv.Ports = append(tv.Ports, PortVO{Name: port.Name, Port: port.Port, Protocol: proto, Scope: scope})
		}
		vo.Topologies = append(vo.Topologies, tv)
	}
	return vo
}

// Get 返回插件详情。
func (s *PluginService) Get(name, version string) (*plugin.Plugin, error) {
	p, ok := s.registry.Get(name, version)
	if !ok {
		return nil, errs.New(404, errs.CodePluginNotFound, "插件不存在")
	}
	return p, nil
}

// Schema 返回参数 Schema 原始 JSON。
func (s *PluginService) Schema(name, version string) (map[string]any, error) {
	p, err := s.Get(name, version)
	if err != nil {
		return nil, err
	}
	if p.Schema == nil {
		return nil, errs.PluginInvalid("插件缺少参数 Schema")
	}
	return p.Schema.Raw, nil
}

// Reload 重新扫描插件目录。
func (s *PluginService) Reload(ctx context.Context) ([]PluginGroupVO, error) {
	list, err := s.registry.LoadAll()
	if err != nil {
		return nil, errs.Internal("重新加载插件失败").Wrap(err)
	}
	if err := s.Sync(ctx, list); err != nil {
		return nil, err
	}
	return s.List(), nil
}

// Registry 暴露底层注册表（供 Planner 使用）。
func (s *PluginService) Registry() *plugin.Registry { return s.registry }
