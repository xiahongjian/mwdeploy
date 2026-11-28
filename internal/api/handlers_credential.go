package api

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// CredentialHandler 凭据接口。
type CredentialHandler struct {
	creds *service.CredentialService
}

type credentialRequest struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	Username     string `json:"username"`
	Secret       string `json:"secret"`
	SudoPassword string `json:"sudoPassword"`
	Passphrase   string `json:"passphrase"`
}

type credentialVO struct {
	ID              uint64    `json:"id"`
	Name            string    `json:"name"`
	Type            string    `json:"type"`
	Username        string    `json:"username"`
	Fingerprint     string    `json:"fingerprint,omitempty"`
	HasSecret       bool      `json:"hasSecret"`
	HasSudoPassword bool      `json:"hasSudoPassword"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

func toCredentialVO(c *store.Credential) credentialVO {
	return credentialVO{
		ID:              c.ID,
		Name:            c.Name,
		Type:            c.Type,
		Username:        c.Username,
		Fingerprint:     c.Fingerprint,
		HasSecret:       len(c.SecretEnc) > 0,
		HasSudoPassword: len(c.SudoPasswordEnc) > 0,
		CreatedAt:       c.CreatedAt,
		UpdatedAt:       c.UpdatedAt,
	}
}

// List GET /credentials
func (h *CredentialHandler) List(c *gin.Context) {
	list, err := h.creds.List(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	items := make([]credentialVO, 0, len(list))
	for i := range list {
		items = append(items, toCredentialVO(&list[i]))
	}
	c.JSON(200, page[credentialVO]{Items: items, Total: int64(len(items)), Page: 1, PageSize: len(items)})
}

// Create POST /credentials
func (h *CredentialHandler) Create(c *gin.Context) {
	var req credentialRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, errs.BadRequest("请求参数不合法").WithDetail("body", err.Error()))
		return
	}
	cred, err := h.creds.Create(c.Request.Context(), service.CredentialInput{
		Name:         req.Name,
		Type:         req.Type,
		Username:     req.Username,
		Secret:       req.Secret,
		SudoPassword: req.SudoPassword,
		Passphrase:   req.Passphrase,
	})
	if err != nil {
		fail(c, err)
		return
	}
	created(c, toCredentialVO(cred))
}

// Update PATCH /credentials/:id
func (h *CredentialHandler) Update(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	var req credentialRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, errs.BadRequest("请求参数不合法").WithDetail("body", err.Error()))
		return
	}
	cred, uerr := h.creds.Update(c.Request.Context(), id, service.CredentialInput{
		Type:         req.Type,
		Username:     req.Username,
		Secret:       req.Secret,
		SudoPassword: req.SudoPassword,
		Passphrase:   req.Passphrase,
	})
	if uerr != nil {
		fail(c, uerr)
		return
	}
	ok(c, toCredentialVO(cred))
}

// Delete DELETE /credentials/:id
func (h *CredentialHandler) Delete(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		fail(c, err)
		return
	}
	if err := h.creds.Delete(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	ok(c, gin.H{"message": "已删除"})
}
