package api

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/pkg/idgen"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

const (
	ctxRequestID = "mwdeploy.requestId"
	ctxUser      = "mwdeploy.user"
	ctxClaims    = "mwdeploy.claims"
)

// RequestID 为每个请求生成唯一 ID。
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := c.GetHeader("X-Request-Id")
		if rid == "" {
			rid = idgen.RequestID()
		}
		c.Set(ctxRequestID, rid)
		c.Header("X-Request-Id", rid)
		c.Next()
	}
}

// Recovery 捕获 panic 并返回结构化错误。
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("panic recovered", "panic", r, "path", c.Request.URL.Path)
				fail(c, errs.Internal("服务器内部错误"))
			}
		}()
		c.Next()
	}
}

// CORS 处理跨域请求（开发期前端独立端口）。
func CORS(origins []string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(origins))
	for _, o := range origins {
		allowed[strings.TrimSpace(o)] = struct{}{}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			if _, ok := allowed[origin]; ok || len(allowed) == 0 {
				c.Header("Access-Control-Allow-Origin", origin)
				c.Header("Vary", "Origin")
				c.Header("Access-Control-Allow-Credentials", "true")
				c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-Id, Idempotency-Key")
				c.Header("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			}
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// AccessLog 记录访问日志。
func AccessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		slog.Info("http",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"cost", time.Since(start).String(),
			"requestId", c.GetString(ctxRequestID),
		)
	}
}

// AuthRequired 校验 Bearer token 并把用户信息放入上下文。
func AuthRequired(auth *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		token := ""
		if strings.HasPrefix(header, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		}
		if token == "" {
			// WebSocket 场景允许 query 传 token
			token = c.Query("token")
		}
		if token == "" {
			fail(c, errs.Unauthenticated("缺少访问令牌"))
			return
		}
		claims, err := auth.ParseToken(token)
		if err != nil {
			fail(c, err)
			return
		}

		// 实时校验账号状态与角色：禁用/降级/删除后已签发的令牌立即失效。
		// 控制台请求量很低，这里直接查库换取即时性；如需优化可加短 TTL 缓存并在写操作时失效。
		u, uerr := auth.GetUser(c.Request.Context(), claims.UserID)
		if uerr != nil {
			fail(c, errs.Unauthenticated("账号不存在或已被删除"))
			return
		}
		if u.Status != store.UserStatusActive {
			fail(c, errs.Forbidden("账号已被禁用"))
			return
		}

		c.Set(ctxClaims, claims)
		c.Set(ctxUser, u.ID)
		c.Set("mwdeploy.role", u.Role)
		c.Set("mwdeploy.username", u.Username)
		c.Next()
	}
}

// RequireRole 要求当前用户具备指定角色之一。
func RequireRole(roles ...string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(roles))
	for _, r := range roles {
		allowed[r] = struct{}{}
	}
	return func(c *gin.Context) {
		role := c.GetString("mwdeploy.role")
		if _, ok := allowed[role]; !ok {
			fail(c, errs.Forbidden("当前角色无权执行该操作"))
			return
		}
		c.Next()
	}
}

func currentUserID(c *gin.Context) uint64 {
	if v, ok := c.Get(ctxUser); ok {
		if id, ok := v.(uint64); ok {
			return id
		}
	}
	return 0
}

func currentUsername(c *gin.Context) string {
	return c.GetString("mwdeploy.username")
}

func currentRole(c *gin.Context) string {
	return c.GetString("mwdeploy.role")
}

func requestID(c *gin.Context) string {
	return c.GetString(ctxRequestID)
}
