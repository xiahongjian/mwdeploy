package api

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/engine"
	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
	"github.com/mwdeploy/mwdeploy/internal/ws"
)

// TaskHandler 任务接口。
type TaskHandler struct {
	tasks *service.TaskService
	hub   *ws.Hub
}

// CreateForCluster POST /clusters/:id/tasks
func (h *TaskHandler) CreateForCluster(c *gin.Context) {
	clusterID, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in service.CreateTaskInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, errs.BadRequest("请求参数不合法").WithDetail("body", err.Error()))
		return
	}
	task, terr := h.tasks.Create(c.Request.Context(), clusterID, currentUserID(c), in)
	if terr != nil {
		fail(c, terr)
		return
	}
	c.JSON(202, gin.H{
		"taskId":    task.ID,
		"status":    task.Status,
		"streamUrl": "/api/v1/tasks/" + strconv.FormatUint(task.ID, 10) + "/stream",
	})
}

// List GET /tasks
func (h *TaskHandler) List(c *gin.Context) {
	var q pageQuery
	_ = c.ShouldBindQuery(&q)
	q.normalize()
	clusterID := uint64(parseQueryInt(c, "clusterId", 0))
	items, total, err := h.tasks.List(c.Request.Context(), store.TaskQuery{
		ClusterID: clusterID,
		Status:    c.Query("status"),
		Type:      c.Query("type"),
		Page:      q.Page,
		PageSize:  q.PageSize,
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, page[store.Task]{Items: items, Total: total, Page: q.Page, PageSize: q.PageSize})
}

// Get GET /tasks/:id
func (h *TaskHandler) Get(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	task, terr := h.tasks.Get(c.Request.Context(), id)
	if terr != nil {
		fail(c, terr)
		return
	}
	ok(c, taskDetailResponse{Task: task, Snapshot: engine.ParseContextSnapshot(task.ContextSnapshot)})
}

// taskDetailResponse 在任务基本信息之外附带解析后的失败现场快照（变更清单）。
type taskDetailResponse struct {
	*store.Task
	Snapshot *engine.ContextSnapshot `json:"contextSnapshot,omitempty"`
}

// Steps GET /tasks/:id/steps
func (h *TaskHandler) Steps(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	steps, serr := h.tasks.Steps(c.Request.Context(), id)
	if serr != nil {
		fail(c, serr)
		return
	}
	c.JSON(200, page[store.StepExecution]{Items: steps, Total: int64(len(steps)), Page: 1, PageSize: len(steps)})
}

// Logs GET /tasks/:id/logs
func (h *TaskHandler) Logs(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	afterSeq := parseQueryInt(c, "afterSeq", 0)
	limit := int(parseQueryInt(c, "limit", 500))
	logs, lerr := h.tasks.Logs(c.Request.Context(), id, afterSeq, limit)
	if lerr != nil {
		fail(c, lerr)
		return
	}
	var maxSeq int64
	if len(logs) > 0 {
		maxSeq = logs[len(logs)-1].Seq
	}
	ok(c, gin.H{"items": logs, "maxSeq": maxSeq})
}

// Summary GET /observability/summary 返回任务成功率与慢步骤 Top N。
func (h *TaskHandler) Summary(c *gin.Context) {
	days := int(parseQueryInt(c, "days", 30))
	topN := int(parseQueryInt(c, "topN", 10))
	sum, err := h.tasks.Summary(c.Request.Context(), days, topN)
	if err != nil {
		fail(c, errs.Internal("查询可观测性汇总失败").Wrap(err))
		return
	}
	ok(c, sum)
}

// Cancel POST /tasks/:id/cancel
func (h *TaskHandler) Cancel(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	if cerr := h.tasks.Cancel(c.Request.Context(), id); cerr != nil {
		fail(c, cerr)
		return
	}
	ok(c, gin.H{"message": "已请求取消"})
}

// Delete DELETE /tasks/:id
func (h *TaskHandler) Delete(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	if derr := h.tasks.Delete(c.Request.Context(), id); derr != nil {
		fail(c, derr)
		return
	}
	ok(c, gin.H{"message": "任务已删除"})
}

// Retry POST /tasks/:id/retry
func (h *TaskHandler) Retry(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in service.RetryInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, errs.BadRequest("请求参数不合法"))
		return
	}
	task, rerr := h.tasks.Retry(c.Request.Context(), id, currentUserID(c), in)
	if rerr != nil {
		fail(c, rerr)
		return
	}
	c.JSON(202, gin.H{"taskId": task.ID, "status": task.Status})
}

// Diagnostics GET /tasks/:id/diagnostics
func (h *TaskHandler) Diagnostics(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	data, derr := h.tasks.Diagnostics(c.Request.Context(), id)
	if derr != nil {
		fail(c, derr)
		return
	}
	ok(c, data)
}

// Plan GET /tasks/:id/plan
func (h *TaskHandler) Plan(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	plan, perr := h.tasks.Plan(c.Request.Context(), id)
	if perr != nil {
		fail(c, perr)
		return
	}
	ok(c, summarizePlan(plan))
}

// Stream GET /tasks/:id/stream
func (h *TaskHandler) Stream(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	if _, gerr := h.tasks.Get(c.Request.Context(), id); gerr != nil {
		fail(c, gerr)
		return
	}
	h.hub.Handle(c.Writer, c.Request, id)
}
