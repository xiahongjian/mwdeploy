package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/pkg/redact"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// auditSensitiveKey 判断请求体字段是否敏感，禁止落明文到审计日志。
func auditSensitiveKey(k string) bool {
	lower := strings.ToLower(k)
	for _, word := range []string{"password", "passwd", "secret", "token", "privatekey", "passphrase", "key"} {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

// auditDetail 构造脱敏后的请求摘要（只保留标量字段，敏感字段打码，不落明文）。
func auditDetail(c *gin.Context, status int) string {
	detail := map[string]any{
		"method": c.Request.Method,
		"path":   c.FullPath(),
		"status": status,
	}
	if body, ok := c.Get("mwdeploy.auditBody"); ok {
		detail["body"] = body
	}
	if q := c.Request.URL.RawQuery; q != "" {
		detail["query"] = redact.Line(q, 512)
	}
	data, err := json.Marshal(detail)
	if err != nil {
		return ""
	}
	return redact.Line(string(data), 2048)
}

// captureAuditBody 读取请求体用于审计摘要，并回填给后续 handler（不影响原请求解析）。
func captureAuditBody(c *gin.Context) {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return
	}
	// 仅解析 JSON 请求体；multipart/二进制（如文件上传）直接跳过
	ct := strings.ToLower(c.ContentType())
	if !strings.Contains(ct, "application/json") {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 16<<10))
	if err != nil {
		return
	}
	_ = c.Request.Body.Close()
	c.Request.Body = io.NopCloser(strings.NewReader(string(raw)))
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || len(obj) == 0 {
		return
	}
	safe := make(map[string]any, len(obj))
	for k, v := range obj {
		if auditSensitiveKey(k) {
			safe[k] = "******"
			continue
		}
		switch s := v.(type) {
		case string:
			safe[k] = redact.Line(s, 200)
		case bool, float64, int, int64:
			safe[k] = s
		case nil:
			safe[k] = nil
		default:
			// 嵌套对象/数组不进审计摘要，避免意外泄露
			safe[k] = "[complex]"
		}
	}
	c.Set("mwdeploy.auditBody", safe)
}

// AuditMiddleware 记录所有写操作（含登录/登出/改密）到 audit_logs，命令与敏感信息均脱敏。
func AuditMiddleware(audits *service.AuditService) gin.HandlerFunc {
	return func(c *gin.Context) {
		method := c.Request.Method
		isWrite := method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
		if isWrite && audits != nil {
			captureAuditBody(c)
		}
		c.Next()
		if !isWrite || audits == nil {
			return
		}
		status := c.Writer.Status()
		action := method + " " + c.FullPath()
		if action == method+" " {
			action = method + " " + c.Request.URL.Path
		}
		actorName := currentUsername(c)
		actorID := currentUserID(c)
		if actorName == "" {
			// 未认证请求（如登录失败）用请求中的 username 作为标识
			actorName = c.GetString("mwdeploy.auditActor")
			if actorName == "" && c.FullPath() == "/api/v1/auth/login" {
				actorName = "anonymous"
			}
		}
		targetType, targetID := auditTarget(c)
		entry := &store.AuditLog{
			ActorID:    actorID,
			ActorName:  actorName,
			Action:     action,
			TargetType: targetType,
			TargetID:   targetID,
			DetailJSON: auditDetail(c, status),
			IP:         c.ClientIP(),
			RequestID:  requestID(c),
			CreatedAt:  time.Now().UTC(),
		}
		if err := audits.Record(c.Request.Context(), entry); err != nil {
			// 审计失败不应影响业务响应
			slog.Warn("写入审计日志失败", "error", err, "action", action)
		}
	}
}

// auditTarget 从路径参数推断审计目标类型与 ID。
func auditTarget(c *gin.Context) (string, string) {
	for _, key := range []string{"id", "name", "version"} {
		if v := c.Param(key); v != "" {
			prefix := strings.TrimPrefix(c.FullPath(), "/api/v1/")
			parts := strings.Split(prefix, "/")
			targetType := parts[0]
			if targetType == "" {
				targetType = "api"
			}
			return targetType, v
		}
	}
	return "", ""
}
