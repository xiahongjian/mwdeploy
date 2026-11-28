package api

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// AuthHandler 认证与用户相关接口。
type AuthHandler struct {
	auth *service.AuthService
}

func toUserVO(u *store.User) userVO {
	vo := userVO{
		ID:          u.ID,
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Role:        u.Role,
		Status:      u.Status,
	}
	if u.LastLoginAt != nil {
		s := u.LastLoginAt.Format(time.RFC3339)
		vo.LastLoginAt = &s
	}
	return vo
}

// Login POST /auth/login
func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, errs.BadRequest("请求参数不合法").WithDetail("body", err.Error()))
		return
	}
	res, err := h.auth.Login(c.Request.Context(), req.Username, req.Password)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, gin.H{
		"token":     res.Token,
		"expiresAt": res.ExpiresAt,
		"user":      toUserVO(res.User),
	})
}

// Me GET /auth/me
func (h *AuthHandler) Me(c *gin.Context) {
	u, err := h.auth.GetUser(c.Request.Context(), currentUserID(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, meResponse{
		User:        toUserVO(u),
		Permissions: permissionsOf(u.Role),
	})
}

// Logout POST /auth/logout
func (h *AuthHandler) Logout(c *gin.Context) {
	ok(c, gin.H{"message": "已退出登录"})
}

// ChangePassword POST /auth/password
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var req changePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, errs.BadRequest("新密码长度不得少于 8 位"))
		return
	}
	if err := h.auth.ChangePassword(c.Request.Context(), currentUserID(c), req.OldPassword, req.NewPassword); err != nil {
		fail(c, err)
		return
	}
	ok(c, gin.H{"message": "密码已更新"})
}

// ListUsers GET /users
func (h *AuthHandler) ListUsers(c *gin.Context) {
	users, err := h.auth.ListUsers(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	items := make([]userVO, 0, len(users))
	for i := range users {
		items = append(items, toUserVO(&users[i]))
	}
	c.JSON(200, page[userVO]{Items: items, Total: int64(len(items)), Page: 1, PageSize: len(items)})
}

// CreateUser POST /users
func (h *AuthHandler) CreateUser(c *gin.Context) {
	var req createUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, errs.BadRequest("请求参数不合法").WithDetail("body", err.Error()))
		return
	}
	u, err := h.auth.CreateUser(c.Request.Context(), req.Username, req.DisplayName, req.Role, req.Password)
	if err != nil {
		fail(c, err)
		return
	}
	created(c, toUserVO(u))
}

func permissionsOf(role string) []string {
	switch role {
	case store.RoleAdmin:
		return []string{"host:write", "plugin:manage", "cluster:write", "task:write", "system:write"}
	case store.RoleOperator:
		return []string{"host:write", "cluster:write", "task:write"}
	default:
		return []string{"host:read", "cluster:read", "task:read"}
	}
}
