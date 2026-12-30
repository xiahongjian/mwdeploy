package api

import (
	"context"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/config"
	"github.com/mwdeploy/mwdeploy/internal/metrics"
	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
	"github.com/mwdeploy/mwdeploy/internal/webfs"
	"github.com/mwdeploy/mwdeploy/internal/ws"
)

// Deps 是路由依赖集合。
type Deps struct {
	Config      *config.Config
	Store       *store.Store
	Auth        *service.AuthService
	Audits      *service.AuditService
	Hosts       *service.HostService
	Credentials *service.CredentialService
	Plugins     *service.PluginService
	Clusters    *service.ClusterService
	Tasks       *service.TaskService
	Hub         *ws.Hub
	Metrics     *metrics.Registry
	WebFS       fs.FS
	Version     string
	StartedAt   time.Time
}

// NewRouter 构建 HTTP 路由。
func NewRouter(d Deps) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(RequestID(), Recovery(), AccessLog(), CORS(d.Config.Server.CorsOrigins))

	pluginCount := func() int {
		if d.Plugins == nil {
			return 0
		}
		return len(d.Plugins.List())
	}

	r.GET("/healthz", func(c *gin.Context) {
		ok(c, healthResponse{
			Status:  "ok",
			Version: d.Version,
			Plugins: pluginCount(),
			Uptime:  time.Since(d.StartedAt).Truncate(time.Second).String(),
		})
	})
	r.GET("/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		sqlDB, err := d.Store.DB.DB()
		if err != nil {
			fail(c, errs.Internal("数据库不可用").Wrap(err))
			return
		}
		if err := sqlDB.PingContext(ctx); err != nil {
			fail(c, errs.Internal("数据库连接失败").Wrap(err))
			return
		}
		ok(c, healthResponse{
			Status:   "ready",
			Version:  d.Version,
			Database: d.Config.Database.Driver,
			Plugins:  pluginCount(),
			Uptime:   time.Since(d.StartedAt).Truncate(time.Second).String(),
		})
	})
	r.GET("/metrics", gin.WrapH(d.Metrics.Handler()))

	v1 := r.Group("/api/v1", AuditMiddleware(d.Audits))
	authH := &AuthHandler{auth: d.Auth}
	v1.POST("/auth/login", authH.Login)

	authed := v1.Group("", AuthRequired(d.Auth))
	auditH := &AuditHandler{audits: d.Audits}
	authed.GET("/audits", RequireRole(store.RoleAdmin), auditH.List)
	authed.GET("/audits/actions", RequireRole(store.RoleAdmin), auditH.Actions)
	authed.GET("/auth/me", authH.Me)
	authed.POST("/auth/logout", authH.Logout)
	authed.POST("/auth/password", authH.ChangePassword)
	authed.GET("/users", RequireRole(store.RoleAdmin), authH.ListUsers)
	authed.POST("/users", RequireRole(store.RoleAdmin), authH.CreateUser)
	authed.PATCH("/users/:id", RequireRole(store.RoleAdmin), authH.UpdateUser)
	authed.POST("/users/:id/password", RequireRole(store.RoleAdmin), authH.ResetPassword)

	hostH := &HostHandler{hosts: d.Hosts}
	credH := &CredentialHandler{creds: d.Credentials}

	authed.GET("/hosts", hostH.List)
	authed.GET("/hosts/:id", hostH.Get)
	authed.POST("/hosts/test", hostH.Test)

	hostWrite := authed.Group("", RequireRole(store.RoleAdmin, store.RoleOperator))
	hostWrite.POST("/hosts", hostH.Create)
	hostWrite.PATCH("/hosts/:id", hostH.Update)
	hostWrite.DELETE("/hosts/:id", hostH.Delete)
	hostWrite.POST("/hosts/:id/probe", hostH.Probe)
	hostWrite.POST("/hosts/:id/reset-fingerprint", hostH.ResetFingerprint)
	hostWrite.POST("/hosts/batch-probe", hostH.BatchProbe)

	authed.GET("/credentials", credH.List)
	credWrite := authed.Group("", RequireRole(store.RoleAdmin))
	credWrite.POST("/credentials", credH.Create)
	credWrite.PATCH("/credentials/:id", credH.Update)
	credWrite.DELETE("/credentials/:id", credH.Delete)

	pluginH := &PluginHandler{plugins: d.Plugins}
	authed.GET("/plugins", pluginH.List)
	authed.GET("/plugins/:name/:version", pluginH.Get)
	authed.GET("/plugins/:name/:version/params-schema", pluginH.Schema)
	authed.GET("/plugins/:name/:version/topologies", pluginH.Topologies)

	clusterH := &ClusterHandler{clusters: d.Clusters, tasks: d.Tasks}
	taskH := &TaskHandler{tasks: d.Tasks, hub: d.Hub}
	authed.GET("/observability/summary", taskH.Summary)

	authed.GET("/clusters", clusterH.List)
	authed.GET("/clusters/:id", clusterH.Get)
	authed.GET("/clusters/:id/plan", clusterH.Plan)
	authed.GET("/tasks", taskH.List)
	authed.GET("/tasks/:id", taskH.Get)
	authed.GET("/tasks/:id/steps", taskH.Steps)
	authed.GET("/tasks/:id/logs", taskH.Logs)
	authed.GET("/tasks/:id/plan", taskH.Plan)
	authed.GET("/tasks/:id/diagnostics", taskH.Diagnostics)
	authed.GET("/tasks/:id/stream", taskH.Stream)

	writeGroup := authed.Group("", RequireRole(store.RoleAdmin, store.RoleOperator))
	writeGroup.POST("/clusters", clusterH.Create)
	writeGroup.PATCH("/clusters/:id", clusterH.Update)
	// 敏感参数解密回显：只给能改参数的写角色，避免只读账号拿到明文密码
	writeGroup.GET("/clusters/:id/params/reveal", clusterH.RevealSecrets)
	writeGroup.POST("/clusters/check-name", clusterH.CheckName)
	writeGroup.DELETE("/clusters/:id", clusterH.Delete)
	writeGroup.POST("/clusters/:id/tasks", taskH.CreateForCluster)
	writeGroup.POST("/tasks/:id/cancel", taskH.Cancel)
	writeGroup.POST("/tasks/:id/retry", taskH.Retry)
	writeGroup.DELETE("/tasks/:id", taskH.Delete)

	authed.POST("/plugins/reload", RequireRole(store.RoleAdmin), pluginH.Reload)

	authed.GET("/system/info", func(c *gin.Context) {
		ok(c, gin.H{
			"version":    d.Version,
			"database":   d.Config.Database.Driver,
			"executor":   d.Config.Executor.Mode,
			"pluginsDir": d.Config.Plugins.Dir,
			"startedAt":  d.StartedAt,
			"uptime":     time.Since(d.StartedAt).Truncate(time.Second).String(),
		})
	})

	spa := webfs.SPAHandler(d.WebFS)
	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			fail(c, errs.NotFound("接口不存在"))
			return
		}
		if c.Request.Method != http.MethodGet {
			fail(c, errs.NotFound("资源不存在"))
			return
		}
		// Gin 在进入 NoRoute 前已把状态码记为 404，这里显式改回 200，
		// 否则单页应用的所有路由都会返回 404。
		c.Status(http.StatusOK)
		spa.ServeHTTP(c.Writer, c.Request)
	})

	return r
}
