// Package service 实现平台用例编排。
package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/mwdeploy/mwdeploy/internal/config"
	"github.com/mwdeploy/mwdeploy/internal/pkg/cryptoutil"
	"github.com/mwdeploy/mwdeploy/internal/pkg/idgen"
	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// Claims 是 JWT 载荷。
type Claims struct {
	UserID   uint64 `json:"uid"`
	Username string `json:"usr"`
	Role     string `json:"role"`
	jwt.RegisteredClaims
}

// LoginResult 登录结果。
type LoginResult struct {
	Token     string      `json:"token"`
	ExpiresAt time.Time   `json:"expiresAt"`
	User      *store.User `json:"user"`
}

// BootstrapResult 引导管理员结果。
type BootstrapResult struct {
	Created  bool
	Username string
	Password string
}

// AuthService 认证与用户管理。
type AuthService struct {
	users     *store.UserRepo
	secret    []byte
	ttl       time.Duration
	bootstrap config.AdminConfig
}

// NewAuthService 创建认证服务。JWT 密钥未配置时由主密钥派生。
func NewAuthService(users *store.UserRepo, cfg *config.Config, keyring *cryptoutil.Keyring) *AuthService {
	secret := []byte(cfg.Auth.JWTSecret)
	if len(secret) == 0 {
		secret = keyring.DeriveKey("jwt")
	}
	ttl := cfg.Auth.TokenTTL
	if ttl <= 0 {
		ttl = 8 * time.Hour
	}
	return &AuthService{
		users:     users,
		secret:    secret,
		ttl:       ttl,
		bootstrap: cfg.Auth.BootstrapAdmin,
	}
}

// Bootstrap 在无任何用户时创建管理员账号。
func (s *AuthService) Bootstrap(ctx context.Context) (*BootstrapResult, error) {
	n, err := s.users.Count(ctx)
	if err != nil {
		return nil, errs.Internal("查询用户失败").Wrap(err)
	}
	if n > 0 {
		return &BootstrapResult{Created: false}, nil
	}
	username := strings.TrimSpace(s.bootstrap.Username)
	if username == "" {
		username = "admin"
	}
	password := s.bootstrap.Password
	if password == "" {
		password = idgen.Token(9)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, errs.Internal("生成密码哈希失败").Wrap(err)
	}
	u := &store.User{
		Username:     username,
		PasswordHash: string(hash),
		DisplayName:  "管理员",
		Role:         store.RoleAdmin,
		Status:       store.UserStatusActive,
	}
	if err := s.users.Create(ctx, u); err != nil {
		return nil, errs.Internal("创建管理员失败").Wrap(err)
	}
	return &BootstrapResult{Created: true, Username: username, Password: password}, nil
}

// Login 校验用户名密码并签发 token。
func (s *AuthService) Login(ctx context.Context, username, password string) (*LoginResult, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, errs.BadRequest("用户名与密码不能为空")
	}
	u, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, errs.Unauthenticated("用户名或密码错误")
		}
		return nil, errs.Internal("查询用户失败").Wrap(err)
	}
	if u.Status != store.UserStatusActive {
		return nil, errs.Forbidden("账号已被禁用")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return nil, errs.Unauthenticated("用户名或密码错误")
	}

	now := time.Now().UTC()
	expires := now.Add(s.ttl)
	claims := Claims{
		UserID:   u.ID,
		Username: u.Username,
		Role:     u.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.Username,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expires),
			Issuer:    "mwdeploy",
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return nil, errs.Internal("签发 token 失败").Wrap(err)
	}
	_ = s.users.TouchLogin(ctx, u.ID, now)
	return &LoginResult{Token: token, ExpiresAt: expires, User: u}, nil
}

// ParseToken 解析并校验 token。
func (s *AuthService) ParseToken(token string) (*Claims, error) {
	claims := &Claims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return s.secret, nil
	})
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, errs.New(401, errs.CodeTokenExpired, "登录已过期，请重新登录")
		}
		return nil, errs.Unauthenticated("无效的访问令牌")
	}
	if !parsed.Valid {
		return nil, errs.Unauthenticated("无效的访问令牌")
	}
	return claims, nil
}

// GetUser 按 ID 查询用户。
func (s *AuthService) GetUser(ctx context.Context, id uint64) (*store.User, error) {
	u, err := s.users.GetByID(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, errs.NotFound("用户不存在")
		}
		return nil, errs.Internal("查询用户失败").Wrap(err)
	}
	return u, nil
}

// ChangePassword 修改自己的密码。
func (s *AuthService) ChangePassword(ctx context.Context, userID uint64, oldPassword, newPassword string) error {
	if len(newPassword) < 8 {
		return errs.BadRequest("新密码长度不得少于 8 位")
	}
	u, err := s.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(oldPassword)); err != nil {
		return errs.BadRequest("原密码不正确")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return errs.Internal("生成密码哈希失败").Wrap(err)
	}
	u.PasswordHash = string(hash)
	if err := s.users.Update(ctx, u); err != nil {
		return errs.Internal("更新密码失败").Wrap(err)
	}
	return nil
}

// ListUsers 返回全部用户。
func (s *AuthService) ListUsers(ctx context.Context) ([]store.User, error) {
	users, err := s.users.List(ctx)
	if err != nil {
		return nil, errs.Internal("查询用户列表失败").Wrap(err)
	}
	return users, nil
}

// CreateUser 由管理员创建用户。
func (s *AuthService) CreateUser(ctx context.Context, username, displayName, role, password string) (*store.User, error) {
	username = strings.TrimSpace(username)
	if len(username) < 3 {
		return nil, errs.BadRequest("用户名长度不得少于 3 位")
	}
	switch role {
	case store.RoleAdmin, store.RoleOperator, store.RoleViewer:
	default:
		return nil, errs.BadRequest("角色必须是 admin、operator 或 viewer")
	}
	if len(password) < 8 {
		return nil, errs.BadRequest("密码长度不得少于 8 位")
	}
	if _, err := s.users.GetByUsername(ctx, username); err == nil {
		return nil, errs.Conflict("用户名已存在")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, errs.Internal("生成密码哈希失败").Wrap(err)
	}
	if displayName == "" {
		displayName = username
	}
	u := &store.User{
		Username:     username,
		PasswordHash: string(hash),
		DisplayName:  displayName,
		Role:         role,
		Status:       store.UserStatusActive,
	}
	if err := s.users.Create(ctx, u); err != nil {
		return nil, errs.Internal("创建用户失败").Wrap(err)
	}
	return u, nil
}
