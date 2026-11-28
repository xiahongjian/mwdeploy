package api

import (
	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/service"
)

// PluginHandler 插件接口。
type PluginHandler struct {
	plugins *service.PluginService
}

// List GET /plugins
func (h *PluginHandler) List(c *gin.Context) {
	groups := h.plugins.List()
	c.JSON(200, page[service.PluginGroupVO]{
		Items:    groups,
		Total:    int64(len(groups)),
		Page:     1,
		PageSize: len(groups),
	})
}

// Get GET /plugins/:name/:version
func (h *PluginHandler) Get(c *gin.Context) {
	name := c.Param("name")
	version := c.Param("version")
	p, err := h.plugins.Get(name, version)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, gin.H{
		"name":     p.Name(),
		"version":  p.Version(),
		"status":   p.Status,
		"manifest": p.Manifest,
		"issues":   p.Issues,
		"topologies": func() []service.TopologyVO {
			groups := h.plugins.List()
			for _, g := range groups {
				if g.Name != p.Name() {
					continue
				}
				for _, v := range g.Versions {
					if v.Version == p.Version() {
						return v.Topologies
					}
				}
			}
			return nil
		}(),
	})
}

// Schema GET /plugins/:name/:version/params-schema
func (h *PluginHandler) Schema(c *gin.Context) {
	schema, err := h.plugins.Schema(c.Param("name"), c.Param("version"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, schema)
}

// Reload POST /plugins/reload
func (h *PluginHandler) Reload(c *gin.Context) {
	groups, err := h.plugins.Reload(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, gin.H{"items": groups, "message": "插件已重新加载"})
}

// Topologies GET /plugins/:name/:version/topologies
func (h *PluginHandler) Topologies(c *gin.Context) {
	p, err := h.plugins.Get(c.Param("name"), c.Param("version"))
	if err != nil {
		fail(c, err)
		return
	}
	groups := h.plugins.List()
	for _, g := range groups {
		if g.Name != p.Name() {
			continue
		}
		for _, v := range g.Versions {
			if v.Version == p.Version() {
				ok(c, gin.H{"items": v.Topologies})
				return
			}
		}
	}
	fail(c, errs.NotFound("拓扑不存在"))
}
