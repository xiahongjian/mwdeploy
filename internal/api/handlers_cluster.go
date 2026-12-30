package api

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/engine"
	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// ClusterHandler 实例接口。
type ClusterHandler struct {
	clusters *service.ClusterService
	tasks    *service.TaskService
}

// List GET /clusters
func (h *ClusterHandler) List(c *gin.Context) {
	var q pageQuery
	_ = c.ShouldBindQuery(&q)
	q.normalize()
	items, total, err := h.clusters.List(c.Request.Context(), store.ClusterQuery{
		Keyword:    c.Query("keyword"),
		Status:     c.Query("status"),
		PluginName: c.Query("pluginName"),
		Page:       q.Page,
		PageSize:   q.PageSize,
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, page[store.Cluster]{Items: items, Total: total, Page: q.Page, PageSize: q.PageSize})
}

// Create POST /clusters
// CheckName POST /clusters/check-name
// 供创建向导第一步即时校验实例名，避免到最后一步才发现重复。
func (h *ClusterHandler) CheckName(c *gin.Context) {
	var in struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, errs.BadRequest("请求参数不合法"))
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		ok(c, gin.H{"available": false, "reason": "实例名称不能为空"})
		return
	}
	exists, err := h.clusters.NameExists(c.Request.Context(), name)
	if err != nil {
		fail(c, err)
		return
	}
	resp := gin.H{"available": !exists}
	if exists {
		resp["reason"] = "实例名称已存在"
	}
	ok(c, resp)
}

// Update PATCH /clusters/:id
// 仅允许修改参数；实例正在部署中时返回 409。
func (h *ClusterHandler) Update(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in service.UpdateClusterInput
	if berr := c.ShouldBindJSON(&in); berr != nil {
		fail(c, errs.BadRequest("请求参数不合法").WithDetail("body", berr.Error()))
		return
	}
	dryRun := in.DryRun || c.Query("dryRun") == "true"
	in.DryRun = dryRun

	plan, issues, view, uerr := h.clusters.Update(c.Request.Context(), id, in)
	if uerr != nil {
		fail(c, uerr)
		return
	}
	if engine.HasErrors(issues) {
		app := errs.PlanInvalid("部署计划校验未通过")
		for _, i := range issues {
			app.WithDetail(i.Path, i.Message)
		}
		fail(c, app)
		return
	}
	if dryRun || view == nil {
		ok(c, gin.H{"valid": true, "issues": issues, "plan": summarizePlan(plan)})
		return
	}
	ok(c, gin.H{"cluster": view, "issues": issues})
}

// RevealSecrets GET /clusters/:id/params/reveal
// 仅用于编辑页回显已保存的敏感参数（如密码），只返回敏感字段，需要管理员/运维权限。
func (h *ClusterHandler) RevealSecrets(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	secrets, serr := h.clusters.RevealSecrets(c.Request.Context(), id)
	if serr != nil {
		fail(c, serr)
		return
	}
	ok(c, gin.H{"params": secrets})
}

func (h *ClusterHandler) Create(c *gin.Context) {
	var in service.CreateClusterInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, errs.BadRequest("请求参数不合法").WithDetail("body", err.Error()))
		return
	}
	dryRun := in.DryRun || c.Query("dryRun") == "true"
	in.DryRun = dryRun

	plan, issues, view, err := h.clusters.Create(c.Request.Context(), currentUserID(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	if engine.HasErrors(issues) {
		app := errs.PlanInvalid("部署计划校验未通过")
		for _, i := range issues {
			app.WithDetail(i.Path, i.Message)
		}
		fail(c, app)
		return
	}
	if dryRun || view == nil {
		ok(c, gin.H{"valid": true, "issues": issues, "plan": summarizePlan(plan)})
		return
	}
	created(c, gin.H{"cluster": view, "issues": issues})
}

// Get GET /clusters/:id
func (h *ClusterHandler) Get(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	view, verr := h.clusters.Get(c.Request.Context(), id)
	if verr != nil {
		fail(c, verr)
		return
	}
	tasks, _, _ := h.tasks.List(c.Request.Context(), store.TaskQuery{ClusterID: id, Page: 1, PageSize: 5})
	var last *store.Task
	if len(tasks) > 0 {
		last = &tasks[0]
	}
	detail := service.ClusterDetail{ClusterView: *view, LastTask: last}
	if view.Cluster != nil && view.Cluster.HealthJSON != "" {
		detail.Health = engine.ParseHealthSnapshot(view.Cluster.HealthJSON)
	}
	ok(c, detail)
}

// Delete DELETE /clusters/:id
func (h *ClusterHandler) Delete(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	if err := h.clusters.Delete(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	ok(c, gin.H{"message": "已删除"})
}

// Plan GET /clusters/:id/plan
func (h *ClusterHandler) Plan(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	plan, issues, perr := h.tasks.PreviewPlan(c.Request.Context(), id)
	if perr != nil {
		fail(c, perr)
		return
	}
	ok(c, gin.H{"plan": summarizePlan(plan), "issues": issues})
}

func summarizePlan(plan *engine.Plan) gin.H {
	if plan == nil {
		return gin.H{}
	}
	phases := make([]gin.H, 0, len(plan.Phases))
	for _, p := range plan.Phases {
		steps := make([]gin.H, 0, len(p.Steps))
		for _, s := range p.Steps {
			steps = append(steps, gin.H{
				"stepId":  s.StepID,
				"name":    s.Name,
				"targets": len(s.Targets),
				"order":   s.Order,
			})
		}
		phases = append(phases, gin.H{"name": p.Name, "steps": steps})
	}
	nodes := make([]gin.H, 0, len(plan.Nodes))
	for _, n := range plan.Nodes {
		nodes = append(nodes, gin.H{
			"index": n.Index, "hostId": n.HostID, "name": n.Name,
			"ip": n.IP, "role": n.Role, "roles": n.Roles,
		})
	}
	return gin.H{
		"clusterId":   plan.ClusterID,
		"clusterName": plan.ClusterName,
		"topology":    plan.Topology,
		"software":    plan.Software,
		"nodes":       nodes,
		"phases":      phases,
		"ports":       plan.PortDefs,
	}
}

// parseQueryInt 读取整型查询参数。
func parseQueryInt(c *gin.Context, key string, def int64) int64 {
	v := c.Query(key)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return n
}
