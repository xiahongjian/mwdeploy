package api

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/service"
)

// AuditHandler 审计日志查询接口。
type AuditHandler struct {
	audits *service.AuditService
}

// List GET /audits
func (h *AuditHandler) List(c *gin.Context) {
	var q struct {
		pageQuery
		Action    string `form:"action"`
		ActorName string `form:"actorName"`
		From      string `form:"from"`
		To        string `form:"to"`
	}
	if err := c.ShouldBindQuery(&q); err != nil {
		fail(c, errs.BadRequest("查询参数不合法"))
		return
	}
	q.normalize()
	query := service.AuditQuery{
		Action: q.Action, ActorName: q.ActorName,
		Page: q.Page, PageSize: q.PageSize,
	}
	if q.From != "" {
		if t, err := parseTime(q.From); err == nil {
			query.From = &t
		}
	}
	if q.To != "" {
		if t, err := parseTime(q.To); err == nil {
			query.To = &t
		}
	}
	items, total, err := h.audits.List(c.Request.Context(), query)
	if err != nil {
		fail(c, errs.Internal("查询审计日志失败").Wrap(err))
		return
	}
	ok(c, page[service.AuditVO]{
		Items: items, Total: total, Page: q.Page, PageSize: q.PageSize,
	})
}

// Actions GET /audits/actions 返回已记录的审计动作去重列表，供筛选下拉使用。
func (h *AuditHandler) Actions(c *gin.Context) {
	actions, err := h.audits.Actions(c.Request.Context())
	if err != nil {
		fail(c, errs.Internal("查询审计动作失败").Wrap(err))
		return
	}
	ok(c, gin.H{"items": actions})
}

func parseTime(s string) (time.Time, error) {
	if sec, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.Unix(sec, 0).UTC(), nil
	}
	return time.Parse(time.RFC3339, s)
}
