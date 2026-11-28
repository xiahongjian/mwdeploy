// Package errs 定义平台统一错误模型与错误码。
package errs

import (
	"errors"
	"net/http"
)

// Detail 描述一个字段级错误，前端可据此定位表单字段。
type Detail struct {
	Field  string `json:"field,omitempty"`
	Reason string `json:"reason"`
}

// AppError 是可映射为 HTTP 响应的业务错误。
type AppError struct {
	Status  int
	Code    string
	Message string
	Details []Detail
	Cause   error
}

func (e *AppError) Error() string {
	if e.Cause != nil {
		return e.Code + ": " + e.Message + ": " + e.Cause.Error()
	}
	return e.Code + ": " + e.Message
}

func (e *AppError) Unwrap() error { return e.Cause }

// WithDetail 追加字段级错误。
func (e *AppError) WithDetail(field, reason string) *AppError {
	e.Details = append(e.Details, Detail{Field: field, Reason: reason})
	return e
}

// WithDetails 批量追加字段级错误。
func (e *AppError) WithDetails(details []Detail) *AppError {
	e.Details = append(e.Details, details...)
	return e
}

// Wrap 绑定底层错误。
func (e *AppError) Wrap(err error) *AppError {
	e.Cause = err
	return e
}

// New 构造业务错误。
func New(status int, code, message string) *AppError {
	return &AppError{Status: status, Code: code, Message: message}
}

// From 将任意错误转换为 AppError。
func From(err error) *AppError {
	if err == nil {
		return nil
	}
	var app *AppError
	if errors.As(err, &app) {
		return app
	}
	return New(http.StatusInternalServerError, CodeInternal, "服务器内部错误").Wrap(err)
}

// 错误码常量（与 docs/04-data-model-api.md 保持一致）。
const (
	CodeInvalidParam    = "invalid_param"
	CodeUnauthenticated = "unauthenticated"
	CodeTokenExpired    = "token_expired"
	CodeForbidden       = "forbidden"
	CodeNotFound        = "not_found"
	CodeConflict        = "conflict"
	CodeInternal        = "internal_error"

	CodePluginNotFound  = "plugin_not_found"
	CodePluginInvalid   = "plugin_invalid"
	CodePlanInvalid     = "plan_invalid"
	CodeClusterBusy     = "cluster_busy"
	CodeHostInUse       = "host_in_use"
	CodeHostUnreachable = "host_unreachable"
	CodeHostAuthFailed  = "host_auth_failed"
	CodeHostTimeout     = "host_timeout"
	CodeCredentialError = "credential_error"
)

// 常用构造器。
func BadRequest(msg string) *AppError {
	return New(http.StatusBadRequest, CodeInvalidParam, msg)
}

func Unauthenticated(msg string) *AppError {
	return New(http.StatusUnauthorized, CodeUnauthenticated, msg)
}

func Forbidden(msg string) *AppError {
	return New(http.StatusForbidden, CodeForbidden, msg)
}

func NotFound(msg string) *AppError {
	return New(http.StatusNotFound, CodeNotFound, msg)
}

func Conflict(msg string) *AppError {
	return New(http.StatusConflict, CodeConflict, msg)
}

func Internal(msg string) *AppError {
	return New(http.StatusInternalServerError, CodeInternal, msg)
}

func PlanInvalid(msg string) *AppError {
	return New(http.StatusUnprocessableEntity, CodePlanInvalid, msg)
}

func PluginInvalid(msg string) *AppError {
	return New(http.StatusUnprocessableEntity, CodePluginInvalid, msg)
}
