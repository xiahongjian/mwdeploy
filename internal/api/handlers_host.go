package api

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// HostHandler 主机接口。
type HostHandler struct {
	hosts *service.HostService
}

type probeAllRequest struct {
	HostIDs []uint64 `json:"hostIds" binding:"required"`
}

// List GET /hosts
func (h *HostHandler) List(c *gin.Context) {
	var q pageQuery
	_ = c.ShouldBindQuery(&q)
	q.normalize()

	status := c.Query("status")
	var disabled *bool
	if v := c.Query("disabled"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			disabled = &b
		}
	}

	items, total, err := h.hosts.List(c.Request.Context(), store.HostQuery{
		Keyword:  c.Query("keyword"),
		Status:   status,
		Label:    c.Query("label"),
		Disabled: disabled,
		Page:     q.Page,
		PageSize: q.PageSize,
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, page[service.HostView]{Items: items, Total: total, Page: q.Page, PageSize: q.PageSize})
}

// Get GET /hosts/:id
func (h *HostHandler) Get(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	view, err := h.hosts.GetView(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, view)
}

// Create POST /hosts
func (h *HostHandler) Create(c *gin.Context) {
	var in service.HostInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, errs.BadRequest("请求参数不合法").WithDetail("body", err.Error()))
		return
	}
	host, err := h.hosts.Create(c.Request.Context(), in)
	if err != nil {
		fail(c, err)
		return
	}
	created(c, host)
}

// Update PATCH /hosts/:id
func (h *HostHandler) Update(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in service.HostInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, errs.BadRequest("请求参数不合法").WithDetail("body", err.Error()))
		return
	}
	host, uerr := h.hosts.Update(c.Request.Context(), id, in)
	if uerr != nil {
		fail(c, uerr)
		return
	}
	ok(c, host)
}

// Delete DELETE /hosts/:id
func (h *HostHandler) Delete(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	if err := h.hosts.Delete(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	ok(c, gin.H{"message": "已删除"})
}

// Probe POST /hosts/:id/probe
func (h *HostHandler) Probe(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	res, perr := h.hosts.Probe(c.Request.Context(), id)
	if perr != nil {
		fail(c, perr)
		return
	}
	ok(c, res)
}

// ResetFingerprint POST /hosts/:id/reset-fingerprint
func (h *HostHandler) ResetFingerprint(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	if err := h.hosts.ResetFingerprint(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	ok(c, gin.H{"message": "指纹已重置，下次连接将重新记录"})
}

// Test POST /hosts/test
func (h *HostHandler) Test(c *gin.Context) {
	var in service.HostInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, errs.BadRequest("请求参数不合法").WithDetail("body", err.Error()))
		return
	}
	res, err := h.hosts.TestConnection(c.Request.Context(), in)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, res)
}

// BatchProbe POST /hosts/batch-probe
func (h *HostHandler) BatchProbe(c *gin.Context) {
	var req probeAllRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, errs.BadRequest("hostIds 不能为空"))
		return
	}
	results := h.hosts.BatchProbe(c.Request.Context(), req.HostIDs)
	ok(c, gin.H{"items": results})
}

func parseID(c *gin.Context) (uint64, error) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		return 0, errs.BadRequest("ID 不合法")
	}
	return id, nil
}
