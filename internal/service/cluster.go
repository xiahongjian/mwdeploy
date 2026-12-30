package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mwdeploy/mwdeploy/internal/engine"
	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/pkg/cryptoutil"
	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/plugin"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// ClusterService 管理部署实例。
type ClusterService struct {
	store   *store.Store
	plugins *PluginService
	planner *engine.Planner
	keyring *cryptoutil.Keyring
}

// NewClusterService 创建实例服务。
func NewClusterService(st *store.Store, plugins *PluginService, keyring *cryptoutil.Keyring) *ClusterService {
	return &ClusterService{store: st, plugins: plugins, planner: engine.NewPlanner(), keyring: keyring}
}

// CreateClusterInput 是创建实例的入参。
type CreateClusterInput struct {
	Name            string            `json:"name"`
	PluginName      string            `json:"pluginName"`
	PluginVersion   string            `json:"pluginVersion"`
	Topology        string            `json:"topology"`
	SoftwareVersion string            `json:"softwareVersion"`
	HostIDs         []uint64          `json:"hostIds"`
	Roles           map[uint64]string `json:"roles"`
	Params          map[string]any    `json:"params"`
	DryRun          bool              `json:"dryRun"`
}

// NodeView 是节点视图。
type NodeView struct {
	ID        uint64          `json:"id"`
	HostID    uint64          `json:"hostId"`
	NodeIndex int             `json:"nodeIndex"`
	Role      string          `json:"role"`
	Roles     []string        `json:"roles"`
	Status    string          `json:"status"`
	Host      *serviceHostRef `json:"host,omitempty"`
}

type serviceHostRef struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
}

// ClusterView 是实例视图。
type ClusterView struct {
	Cluster *store.Cluster `json:"cluster"`
	Nodes   []NodeView     `json:"nodes"`
	Params  map[string]any `json:"params"`
}

// ClusterDetail 是实例详情。
type ClusterDetail struct {
	ClusterView
	LastTask *store.Task            `json:"lastTask,omitempty"`
	Health   *engine.HealthSnapshot `json:"health,omitempty"`
}

// Create 校验并创建实例；DryRun 时只返回计划校验结果。
func (s *ClusterService) Create(ctx context.Context, userID uint64, in CreateClusterInput) (*engine.Plan, []plugin.Issue, *ClusterView, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, nil, nil, errs.BadRequest("实例名称不能为空")
	}
	if _, err := s.store.Clusters.GetByName(ctx, name); err == nil {
		return nil, nil, nil, errs.Conflict("实例名称已存在")
	}

	pl, issues, err := s.prepare(ctx, in)
	if err != nil {
		return nil, nil, nil, err
	}
	if engine.HasErrors(issues) {
		return pl, issues, nil, nil
	}
	if in.DryRun {
		return pl, issues, nil, nil
	}

	// 用计划中的参数而非原始输入：Schema 默认值已在这里补齐，
	// 保证落库与接口返回都能看到实际生效的目录等默认值。
	plain, secret, err := s.splitSecrets(pl, pl.Params)
	if err != nil {
		return nil, nil, nil, err
	}
	paramsJSON, _ := json.Marshal(plain)

	cluster := &store.Cluster{
		Name:            name,
		PluginName:      pl.PluginName,
		PluginVersion:   pl.PluginVersion,
		Topology:        pl.Topology,
		SoftwareVersion: pl.Software,
		ParamsJSON:      string(paramsJSON),
		NodeCount:       len(pl.Nodes),
		Status:          store.ClusterStatusDraft,
		CreatedBy:       userID,
	}
	if err := s.store.Clusters.Create(ctx, cluster); err != nil {
		return nil, nil, nil, errs.Internal("创建实例失败").Wrap(err)
	}
	if len(secret) > 0 {
		raw, _ := json.Marshal(secret)
		enc, eerr := s.keyring.Encrypt(raw, fmt.Sprintf("cluster:%d", cluster.ID))
		if eerr != nil {
			return nil, nil, nil, errs.Internal("加密敏感参数失败").Wrap(eerr)
		}
		cluster.SecretParamsEnc = enc
		if uerr := s.store.Clusters.Update(ctx, cluster); uerr != nil {
			return nil, nil, nil, errs.Internal("保存敏感参数失败").Wrap(uerr)
		}
	}

	nodes := make([]store.ClusterNode, 0, len(pl.Nodes))
	for _, n := range pl.Nodes {
		rolesJSON, _ := json.Marshal(n.Roles)
		nodes = append(nodes, store.ClusterNode{
			HostID:    n.HostID,
			NodeIndex: n.Index,
			Role:      n.Role,
			RolesJSON: string(rolesJSON),
			Status:    "pending",
		})
	}
	if err := s.store.Clusters.ReplaceNodes(ctx, cluster.ID, nodes); err != nil {
		return nil, nil, nil, errs.Internal("保存节点失败").Wrap(err)
	}

	view, verr := s.Get(ctx, cluster.ID)
	if verr != nil {
		return nil, nil, nil, verr
	}
	return pl, issues, view, nil
}

// NameExists 判断实例名称是否已被占用。
func (s *ClusterService) NameExists(ctx context.Context, name string) (bool, error) {
	if strings.TrimSpace(name) == "" {
		return false, nil
	}
	if _, err := s.store.Clusters.GetByName(ctx, name); err == nil {
		return true, nil
	} else if !store.IsNotFound(err) {
		return false, errs.Internal("查询实例名称失败").Wrap(err)
	}
	return false, nil
}

// UpdateClusterInput 是修改实例参数的入参。
type UpdateClusterInput struct {
	Params map[string]any `json:"params"`
	DryRun bool           `json:"dryRun"`
}

// Update 修改实例参数并重建计划；拓扑、主机与软件版本不可变。
// 部署中的实例不允许修改。
func (s *ClusterService) Update(ctx context.Context, id uint64, in UpdateClusterInput) (*engine.Plan, []plugin.Issue, *ClusterView, error) {
	c, err := s.store.Clusters.Get(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, nil, nil, errs.NotFound("实例不存在")
		}
		return nil, nil, nil, errs.Internal("查询实例失败").Wrap(err)
	}
	if running, rerr := s.store.Tasks.RunningByCluster(ctx, id); rerr == nil && running != nil {
		return nil, nil, nil, errs.Conflict("实例正在部署中，无法修改")
	}

	nodes, nerr := s.store.Clusters.ListNodes(ctx, id)
	if nerr != nil {
		return nil, nil, nil, errs.Internal("查询实例节点失败").Wrap(nerr)
	}
	hostIDs := make([]uint64, 0, len(nodes))
	roles := make(map[uint64]string, len(nodes))
	for _, n := range nodes {
		hostIDs = append(hostIDs, n.HostID)
		roles[n.HostID] = n.Role
	}

	// 前端回传的脱敏占位值（******）沿用已保存的敏感参数
	params := make(map[string]any, len(in.Params))
	for k, v := range in.Params {
		params[k] = v
	}
	if secrets, perr := s.Params(ctx, c); perr == nil {
		for k, v := range secrets {
			if str, ok := params[k].(string); ok && str == "******" {
				params[k] = v
			}
		}
	}

	pl, issues, err := s.prepare(ctx, CreateClusterInput{
		Name:            c.Name,
		PluginName:      c.PluginName,
		PluginVersion:   c.PluginVersion,
		Topology:        c.Topology,
		SoftwareVersion: c.SoftwareVersion,
		HostIDs:         hostIDs,
		Roles:           roles,
		Params:          params,
	})
	if err != nil {
		return nil, nil, nil, err
	}
	if engine.HasErrors(issues) {
		return pl, issues, nil, nil
	}
	if in.DryRun {
		return pl, issues, nil, nil
	}

	plain, secret, serr := s.splitSecrets(pl, pl.Params)
	if serr != nil {
		return nil, nil, nil, serr
	}
	paramsJSON, _ := json.Marshal(plain)
	c.ParamsJSON = string(paramsJSON)
	if len(secret) > 0 {
		raw, _ := json.Marshal(secret)
		enc, eerr := s.keyring.Encrypt(raw, fmt.Sprintf("cluster:%d", c.ID))
		if eerr != nil {
			return nil, nil, nil, errs.Internal("加密敏感参数失败").Wrap(eerr)
		}
		c.SecretParamsEnc = enc
	}
	if uerr := s.store.Clusters.Update(ctx, c); uerr != nil {
		return nil, nil, nil, errs.Internal("更新实例失败").Wrap(uerr)
	}

	view, verr := s.Get(ctx, c.ID)
	if verr != nil {
		return nil, nil, nil, verr
	}
	return pl, issues, view, nil
}

// prepare 构建计划（共用逻辑）。
func (s *ClusterService) prepare(ctx context.Context, in CreateClusterInput) (*engine.Plan, []plugin.Issue, error) {
	p, err := s.plugins.Registry().GetLoaded(in.PluginName, in.PluginVersion)
	if err != nil {
		return nil, nil, errs.PluginInvalid(err.Error())
	}
	topo := p.Topology(in.Topology)
	if topo == nil {
		return nil, nil, errs.PlanInvalid("拓扑不存在: " + in.Topology)
	}
	software := in.SoftwareVersion
	if software == "" {
		if sw := p.DefaultSoftware(); sw != nil {
			software = sw.Version
		}
	}
	hosts, err := s.store.Hosts.ListByIDs(ctx, in.HostIDs)
	if err != nil {
		return nil, nil, errs.Internal("查询主机失败").Wrap(err)
	}
	if len(hosts) != len(in.HostIDs) {
		return nil, nil, errs.BadRequest("部分主机不存在")
	}
	ordered := make([]store.Host, 0, len(hosts))
	byID := map[uint64]store.Host{}
	for _, h := range hosts {
		byID[h.ID] = h
	}
	for _, id := range in.HostIDs {
		h, ok := byID[id]
		if !ok {
			return nil, nil, errs.BadRequest("主机不存在")
		}
		if h.Disabled {
			return nil, nil, errs.BadRequest("主机 " + h.Name + " 已下线")
		}
		ordered = append(ordered, h)
	}

	facts := map[uint64]executor.Facts{}
	for _, h := range ordered {
		var f executor.Facts
		if h.FactsJSON != "" {
			_ = json.Unmarshal([]byte(h.FactsJSON), &f)
		}
		facts[h.ID] = f
	}

	cluster := &store.Cluster{
		Name:            in.Name,
		PluginName:      in.PluginName,
		PluginVersion:   p.Version(),
		Topology:        in.Topology,
		SoftwareVersion: software,
		NodeCount:       len(ordered),
	}
	plan, issues, err := s.planner.Build(engine.PlanRequest{
		Cluster:  cluster,
		Plugin:   p,
		Topology: topo,
		Hosts:    ordered,
		Params:   in.Params,
		Facts:    facts,
		Roles:    in.Roles,
	})
	if err != nil {
		return nil, issues, errs.PlanInvalid(err.Error())
	}
	return plan, issues, nil
}

func (s *ClusterService) splitSecrets(plan *engine.Plan, params map[string]any) (map[string]any, map[string]any, error) {
	p, ok := s.plugins.Registry().Get(plan.PluginName, plan.PluginVersion)
	if !ok || p.Schema == nil {
		return params, nil, nil
	}
	secretFields := p.Schema.SecretFields()
	if len(secretFields) == 0 {
		return params, nil, nil
	}
	plain := make(map[string]any, len(params))
	for k, v := range params {
		plain[k] = v
	}
	secret := map[string]any{}
	for _, field := range secretFields {
		if v, exists := plain[field]; exists {
			secret[field] = v
			plain[field] = "******"
		}
	}
	return plain, secret, nil
}

// Params 返回完整参数（含解密后的敏感字段）。
func (s *ClusterService) Params(ctx context.Context, cluster *store.Cluster) (map[string]any, error) {
	params := map[string]any{}
	if cluster.ParamsJSON != "" {
		if err := json.Unmarshal([]byte(cluster.ParamsJSON), &params); err != nil {
			return nil, errs.Internal("解析实例参数失败").Wrap(err)
		}
	}
	if len(cluster.SecretParamsEnc) > 0 {
		raw, derr := s.keyring.Decrypt(cluster.SecretParamsEnc, fmt.Sprintf("cluster:%d", cluster.ID))
		if derr != nil {
			return nil, errs.New(500, errs.CodeCredentialError, "敏感参数解密失败")
		}
		secret := map[string]any{}
		if err := json.Unmarshal(raw, &secret); err == nil {
			for k, v := range secret {
				params[k] = v
			}
		}
	}
	return params, nil
}

// RevealSecrets 返回解密后的敏感参数，供编辑页回显；其他参数不在此接口暴露。
func (s *ClusterService) RevealSecrets(ctx context.Context, id uint64) (map[string]any, error) {
	cluster, err := s.store.Clusters.Get(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, errs.NotFound("实例不存在")
		}
		return nil, errs.Internal("查询实例失败").Wrap(err)
	}
	params, perr := s.Params(ctx, cluster)
	if perr != nil {
		return nil, perr
	}
	secrets := map[string]any{}
	p, ok := s.plugins.Registry().Get(cluster.PluginName, cluster.PluginVersion)
	if !ok || p.Schema == nil {
		return secrets, nil
	}
	for _, field := range p.Schema.SecretFields() {
		if v, exists := params[field]; exists {
			secrets[field] = v
		}
	}
	return secrets, nil
}

// BuildPlan 为已存在的实例重建计划。
func (s *ClusterService) BuildPlan(ctx context.Context, cluster *store.Cluster) (*engine.Plan, []plugin.Issue, error) {
	params, err := s.Params(ctx, cluster)
	if err != nil {
		return nil, nil, err
	}
	nodes, err := s.store.Clusters.ListNodes(ctx, cluster.ID)
	if err != nil {
		return nil, nil, errs.Internal("查询节点失败").Wrap(err)
	}
	hostIDs := make([]uint64, 0, len(nodes))
	for _, n := range nodes {
		hostIDs = append(hostIDs, n.HostID)
	}
	return s.prepare(ctx, CreateClusterInput{
		Name:            cluster.Name,
		PluginName:      cluster.PluginName,
		PluginVersion:   cluster.PluginVersion,
		Topology:        cluster.Topology,
		SoftwareVersion: cluster.SoftwareVersion,
		HostIDs:         hostIDs,
		Params:          params,
	})
}

// List 查询实例列表。
func (s *ClusterService) List(ctx context.Context, q store.ClusterQuery) ([]store.Cluster, int64, error) {
	items, total, err := s.store.Clusters.List(ctx, q)
	if err != nil {
		return nil, 0, errs.Internal("查询实例失败").Wrap(err)
	}
	return items, total, nil
}

// Get 查询实例详情。
func (s *ClusterService) Get(ctx context.Context, id uint64) (*ClusterView, error) {
	cluster, err := s.store.Clusters.Get(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, errs.NotFound("实例不存在")
		}
		return nil, errs.Internal("查询实例失败").Wrap(err)
	}
	nodes, err := s.store.Clusters.ListNodes(ctx, id)
	if err != nil {
		return nil, errs.Internal("查询节点失败").Wrap(err)
	}
	hostMap := map[uint64]serviceHostRef{}
	if len(nodes) > 0 {
		ids := make([]uint64, 0, len(nodes))
		for _, n := range nodes {
			ids = append(ids, n.HostID)
		}
		hosts, herr := s.store.Hosts.ListByIDs(ctx, ids)
		if herr == nil {
			for _, h := range hosts {
				hostMap[h.ID] = serviceHostRef{Name: h.Name, IP: h.IP}
			}
		}
	}

	views := make([]NodeView, 0, len(nodes))
	for _, n := range nodes {
		var roles []string
		if n.RolesJSON != "" {
			_ = json.Unmarshal([]byte(n.RolesJSON), &roles)
		}
		ref := hostMap[n.HostID]
		views = append(views, NodeView{
			ID: n.ID, HostID: n.HostID, NodeIndex: n.NodeIndex,
			Role: n.Role, Roles: roles, Status: n.Status, Host: &ref,
		})
	}

	params := map[string]any{}
	if cluster.ParamsJSON != "" {
		_ = json.Unmarshal([]byte(cluster.ParamsJSON), &params)
	}
	return &ClusterView{Cluster: cluster, Nodes: views, Params: params}, nil
}

// Delete 删除实例。
func (s *ClusterService) Delete(ctx context.Context, id uint64) error {
	if _, err := s.store.Clusters.Get(ctx, id); err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("实例不存在")
		}
		return errs.Internal("查询实例失败").Wrap(err)
	}
	if task, err := s.store.Tasks.RunningByCluster(ctx, id); err == nil && task != nil {
		return errs.Conflict("实例存在运行中的任务，无法删除")
	}
	// 级联清理该实例的历史任务、步骤与日志
	if err := s.store.Tasks.DeleteByCluster(ctx, id); err != nil {
		return errs.Internal("删除关联任务失败").Wrap(err)
	}
	if err := s.store.Clusters.ReplaceNodes(ctx, id, nil); err != nil {
		return errs.Internal("清理节点失败").Wrap(err)
	}
	if err := s.store.Clusters.Delete(ctx, id); err != nil {
		return errs.Internal("删除实例失败").Wrap(err)
	}
	return nil
}

// Stats 返回概览数据。
func (s *ClusterService) Stats(ctx context.Context) (map[string]any, error) {
	total, err := s.store.Clusters.Count(ctx)
	if err != nil {
		return nil, errs.Internal("统计实例失败").Wrap(err)
	}
	running, _ := s.store.Clusters.CountByStatus(ctx, store.ClusterStatusRunning)
	hostsOnline, _ := s.store.Hosts.CountByStatus(ctx, store.HostStatusReachable)
	hostAll, _ := s.store.Hosts.ListAll(ctx)
	hostsTotal := int64(len(hostAll))
	return map[string]any{
		"clusters":    total,
		"running":     running,
		"hostsOnline": hostsOnline,
		"hostsTotal":  hostsTotal,
	}, nil
}
