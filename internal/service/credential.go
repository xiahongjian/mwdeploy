package service

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/mwdeploy/mwdeploy/internal/pkg/cryptoutil"
	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// CredentialService 管理连接凭据。
type CredentialService struct {
	repo    *store.CredentialRepo
	hosts   *store.HostRepo
	keyring *cryptoutil.Keyring
}

// NewCredentialService 创建凭据服务。
func NewCredentialService(repo *store.CredentialRepo, hosts *store.HostRepo, keyring *cryptoutil.Keyring) *CredentialService {
	return &CredentialService{repo: repo, hosts: hosts, keyring: keyring}
}

// CredentialInput 是创建/更新凭据的入参。Secret 为空表示不修改。
type CredentialInput struct {
	Name         string
	Type         string
	Username     string
	Secret       string
	SudoPassword string
	Passphrase   string
}

// SecretBundle 是解密后的凭据集合，只在内存中短暂存在。
type SecretBundle struct {
	Type         string
	Username     string
	Password     string
	PrivateKey   []byte
	Passphrase   string
	SudoPassword string
}

// Create 创建凭据（先落库拿 ID，再以 ID 为 AAD 加密写回）。
func (s *CredentialService) Create(ctx context.Context, in CredentialInput) (*store.Credential, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, errs.BadRequest("凭据名称不能为空")
	}
	if err := validateCredentialInput(in, true); err != nil {
		return nil, err
	}
	if _, err := s.repo.GetByName(ctx, in.Name); err == nil {
		return nil, errs.Conflict("凭据名称已存在")
	}

	c := &store.Credential{
		Name:     in.Name,
		Type:     in.Type,
		Username: in.Username,
		KeyID:    s.keyring.KeyID(),
	}
	if err := s.repo.Create(ctx, c); err != nil {
		return nil, errs.Internal("创建凭据失败").Wrap(err)
	}
	if err := s.applySecrets(ctx, c, in); err != nil {
		_ = s.repo.Delete(ctx, c.ID)
		return nil, err
	}
	return c, nil
}

// Update 更新凭据；Secret 为空时保留原密文。
func (s *CredentialService) Update(ctx context.Context, id uint64, in CredentialInput) (*store.Credential, error) {
	c, err := s.repo.Get(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, errs.NotFound("凭据不存在")
		}
		return nil, errs.Internal("查询凭据失败").Wrap(err)
	}
	if in.Type != "" && in.Type != c.Type {
		return nil, errs.BadRequest("凭据类型不可修改，请新建凭据")
	}
	if in.Username != "" {
		c.Username = in.Username
	}
	if in.SudoPassword != "" || in.Passphrase != "" || in.Secret != "" {
		if err := s.applySecrets(ctx, c, in); err != nil {
			return nil, err
		}
	}
	if err := s.repo.Update(ctx, c); err != nil {
		return nil, errs.Internal("更新凭据失败").Wrap(err)
	}
	return c, nil
}

func (s *CredentialService) applySecrets(ctx context.Context, c *store.Credential, in CredentialInput) error {
	aad := fmt.Sprintf("credential:%d", c.ID)
	if in.Secret != "" {
		enc, err := s.keyring.Encrypt([]byte(in.Secret), aad)
		if err != nil {
			return errs.Internal("加密凭据失败").Wrap(err)
		}
		c.SecretEnc = enc
		if c.Type == store.CredentialTypeSSHKey {
			fp, ferr := keyFingerprint(in.Secret, in.Passphrase)
			if ferr != nil {
				return errs.BadRequest("私钥解析失败").WithDetail("secret", ferr.Error())
			}
			c.Fingerprint = fp
		}
	}
	if in.SudoPassword != "" {
		enc, err := s.keyring.Encrypt([]byte(in.SudoPassword), aad+":sudo")
		if err != nil {
			return errs.Internal("加密 sudo 密码失败").Wrap(err)
		}
		c.SudoPasswordEnc = enc
	}
	if in.Passphrase != "" {
		enc, err := s.keyring.Encrypt([]byte(in.Passphrase), aad+":passphrase")
		if err != nil {
			return errs.Internal("加密私钥口令失败").Wrap(err)
		}
		c.PassphraseEnc = enc
	}
	c.KeyID = s.keyring.KeyID()
	if err := s.repo.Update(ctx, c); err != nil {
		return errs.Internal("保存凭据失败").Wrap(err)
	}
	return nil
}

func validateCredentialInput(in CredentialInput, requireSecret bool) error {
	switch in.Type {
	case store.CredentialTypePassword, store.CredentialTypeSSHKey:
	default:
		return errs.BadRequest("凭据类型必须是 password 或 ssh_key")
	}
	if strings.TrimSpace(in.Username) == "" {
		return errs.BadRequest("登录用户名不能为空")
	}
	if requireSecret && in.Secret == "" {
		return errs.BadRequest("凭据内容不能为空")
	}
	return nil
}

// List 返回凭据列表（不含密文）。
func (s *CredentialService) List(ctx context.Context) ([]store.Credential, error) {
	list, err := s.repo.List(ctx)
	if err != nil {
		return nil, errs.Internal("查询凭据列表失败").Wrap(err)
	}
	return list, nil
}

// Get 查询单个凭据。
func (s *CredentialService) Get(ctx context.Context, id uint64) (*store.Credential, error) {
	c, err := s.repo.Get(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, errs.NotFound("凭据不存在")
		}
		return nil, errs.Internal("查询凭据失败").Wrap(err)
	}
	return c, nil
}

// Delete 删除凭据，被主机引用时拒绝。
func (s *CredentialService) Delete(ctx context.Context, id uint64) error {
	n, err := s.hosts.CountByCredential(ctx, id)
	if err != nil {
		return errs.Internal("检查凭据引用失败").Wrap(err)
	}
	if n > 0 {
		return errs.Conflict(fmt.Sprintf("该凭据仍被 %d 台主机引用", n))
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return errs.Internal("删除凭据失败").Wrap(err)
	}
	return nil
}

// Secrets 解密凭据供执行器使用。
func (s *CredentialService) Secrets(ctx context.Context, id uint64) (*SecretBundle, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	aad := fmt.Sprintf("credential:%d", c.ID)
	out := &SecretBundle{Type: c.Type, Username: c.Username}
	if len(c.SecretEnc) > 0 {
		plain, derr := s.keyring.Decrypt(c.SecretEnc, aad)
		if derr != nil {
			return nil, errs.New(500, errs.CodeCredentialError, "凭据解密失败，请重新录入")
		}
		if c.Type == store.CredentialTypeSSHKey {
			out.PrivateKey = plain
		} else {
			out.Password = string(plain)
		}
	}
	if len(c.SudoPasswordEnc) > 0 {
		if plain, derr := s.keyring.Decrypt(c.SudoPasswordEnc, aad+":sudo"); derr == nil {
			out.SudoPassword = string(plain)
		}
	}
	if len(c.PassphraseEnc) > 0 {
		if plain, derr := s.keyring.Decrypt(c.PassphraseEnc, aad+":passphrase"); derr == nil {
			out.Passphrase = string(plain)
		}
	}
	return out, nil
}

func keyFingerprint(pemKey, passphrase string) (string, error) {
	var (
		signer ssh.Signer
		err    error
	)
	if passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(pemKey), []byte(passphrase))
	} else {
		signer, err = ssh.ParsePrivateKey([]byte(pemKey))
	}
	if err != nil {
		return "", err
	}
	return ssh.FingerprintSHA256(signer.PublicKey()), nil
}
