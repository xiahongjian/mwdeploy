package api

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
)

type errorBody struct {
	Code      string        `json:"code"`
	Message   string        `json:"message"`
	Details   []errs.Detail `json:"details,omitempty"`
	RequestID string        `json:"requestId,omitempty"`
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

// fail 将错误统一渲染为 {error:{code,message,details,requestId}}。
func fail(c *gin.Context, err error) {
	app := errs.From(err)
	reqID := c.GetString(ctxRequestID)

	if app.Status >= http.StatusInternalServerError {
		slog.ErrorContext(c.Request.Context(), "request failed",
			"code", app.Code, "message", app.Message, "requestId", reqID,
			"path", c.Request.URL.Path, "error", app.Cause)
	}

	c.AbortWithStatusJSON(app.Status, errorEnvelope{Error: errorBody{
		Code:      app.Code,
		Message:   app.Message,
		Details:   app.Details,
		RequestID: reqID,
	}})
}

// ok 输出 200 与数据。
func ok(c *gin.Context, data any) {
	c.JSON(http.StatusOK, data)
}

// created 输出 201 与数据。
func created(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, data)
}

// page 是统一分页结构。
type page[T any] struct {
	Items    []T   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
}
