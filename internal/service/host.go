package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/mwdeploy/mwdeploy/internal/config"
	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/pkg/errs"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

// HostService 管理目标主机与连通性探测。
type HostService struct {
	hosts   *store.HostRepo
	creds   *CredentialService
	known   *store.KnownHostRepo
	factory *executor.Factory
	sshCfg  config.SSHConfig
}

// NewHostService 创建主机服务。
func NewHostService(hosts *store.HostRepo, creds *CredentialService, known *store.KnownHostRepo,
	factory *executor.Factory, cfg *config.Config) *HostService {
	return &HostService{hosts: hosts, creds: creds, known: known, factory: factory, sshCfg: cfg.Executor.SSH}
}

// HostInput 是创建/更新主机的入参。
type HostInput struct {
	Name             string            `json:"name"`
	Hostname         string            `json:"hostname"`
	IP               string            `json:"ip"`
	SSHPort          int               `json:"sshPort"`
	SSHUser          string            `json:"sshUser"`
	CredentialID     uint64            `json:"credentialId"`
	SudoMode         string            `json:"sudoMode"`
	KnownHostsPolicy string            `json:"knownHostsPolicy"`
	Labels           map[string]string `json:"labels"`
	Note             string            `json:"note"`
}

// HostView 是带解析字段的主机视图。
type HostView struct {
	store.Host
	Labels map[string]string `json:"labels"`
	Facts  *executor.Facts   `json:"facts,omitempty"`
}

// ProbeResult 是探测结果。
type ProbeResult struct {
	Status   string         `json:"status"`
	Facts    executor.Facts `json:"facts"`
	Warnings []string       `json:"warnings"`
}

// List 查询主机列表。
func (s *HostService) List(ctx context.Context, q store.HostQuery) ([]HostView, int64, error) {
	items, total, err := s.hosts.List(ctx, q)
	if err != nil {
		return nil, 0, errs.Internal("查询主机列表失败").Wrap(err)
	}
	views := make([]HostView, 0, len(items))
	for i := range items {
		views = append(views, toHostView(&items[i]))
	}
	return views, total, nil
}

// Get 查询主机详情。
func (s *HostService) Get(ctx context.Context, id uint64) (*store.Host, error) {
	h, err := s.hosts.Get(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, errs.NotFound("主机不存在")
		}
		return nil, errs.Internal("查询主机失败").Wrap(err)
	}
	return h, nil
}

// GetView 返回带解析字段的主机详情。
func (s *HostService) GetView(ctx context.Context, id uint64) (*HostView, error) {
	h, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	v := toHostView(h)
	return &v, nil
}

// ResetFingerprint 清除已记录的主机密钥指纹。
func (s *HostService) ResetFingerprint(ctx context.Context, id uint64) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	if err := s.known.DeleteByHost(ctx, id); err != nil {
		return errs.Internal("重置指纹失败").Wrap(err)
	}
	return nil
}

// Create 新增主机。
func (s *HostService) Create(ctx context.Context, in HostInput) (*store.Host, error) {
	if err := s.validate(ctx, in, 0); err != nil {
		return nil, err
	}
	labels, _ := json.Marshal(in.Labels)
	h := &store.Host{
		Name:             strings.TrimSpace(in.Name),
		Hostname:         in.Hostname,
		IP:               strings.TrimSpace(in.IP),
		SSHPort:          in.SSHPort,
		SSHUser:          in.SSHUser,
		CredentialID:     in.CredentialID,
		SudoMode:         in.SudoMode,
		KnownHostsPolicy: in.KnownHostsPolicy,
		Labels:           string(labels),
		Status:           store.HostStatusUnknown,
		Note:             in.Note,
	}
	if err := s.hosts.Create(ctx, h); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, errs.Conflict("主机 IP 已存在")
		}
		return nil, errs.Internal("创建主机失败").Wrap(err)
	}
	return h, nil
}

// Update 更新主机。
func (s *HostService) Update(ctx context.Context, id uint64, in HostInput) (*store.Host, error) {
	h, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.validate(ctx, in, id); err != nil {
		return nil, err
	}
	labels, _ := json.Marshal(in.Labels)
	h.Name = strings.TrimSpace(in.Name)
	h.IP = strings.TrimSpace(in.IP)
	h.SSHPort = in.SSHPort
	h.SSHUser = in.SSHUser
	h.CredentialID = in.CredentialID
	h.SudoMode = in.SudoMode
	h.KnownHostsPolicy = in.KnownHostsPolicy
	h.Labels = string(labels)
	h.Note = in.Note
	if in.Hostname != "" {
		h.Hostname = in.Hostname
	}
	if err := s.hosts.Update(ctx, h); err != nil {
		return nil, errs.Internal("更新主机失败").Wrap(err)
	}
	return h, nil
}

// Delete 删除主机。
func (s *HostService) Delete(ctx context.Context, id uint64) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	if err := s.hosts.Delete(ctx, id); err != nil {
		return errs.Internal("删除主机失败").Wrap(err)
	}
	_ = s.known.DeleteByHost(ctx, id)
	return nil
}

func (s *HostService) validate(ctx context.Context, in HostInput, excludeID uint64) error {
	if strings.TrimSpace(in.Name) == "" {
		return errs.BadRequest("主机名称不能为空")
	}
	ip := net.ParseIP(strings.TrimSpace(in.IP))
	if ip == nil || ip.To4() == nil {
		return errs.BadRequest("IP 地址不合法").WithDetail("ip", "需要 IPv4 地址")
	}
	if in.CredentialID == 0 {
		return errs.BadRequest("必须选择连接凭据")
	}
	if _, err := s.creds.Get(ctx, in.CredentialID); err != nil {
		return err
	}
	switch in.SudoMode {
	case "", "nopasswd", "password", "root":
	default:
		return errs.BadRequest("sudoMode 仅支持 nopasswd、password 或 root")
	}
	switch in.KnownHostsPolicy {
	case "", "tofu", "strict", "insecure":
	default:
		return errs.BadRequest("knownHostsPolicy 仅支持 tofu、strict 或 insecure")
	}
	if existing, err := s.hosts.GetByIP(ctx, strings.TrimSpace(in.IP)); err == nil && existing.ID != excludeID {
		return errs.Conflict("主机 IP 已存在")
	}
	return nil
}

// Probe 探测主机并落库 facts。
func (s *HostService) Probe(ctx context.Context, id uint64) (*ProbeResult, error) {
	h, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	target, err := s.BuildTarget(ctx, h, "", nil)
	if err != nil {
		return nil, err
	}
	ex, err := s.factory.New(target)
	if err != nil {
		return nil, errs.Internal("创建执行器失败").Wrap(err)
	}
	defer ex.Close()

	facts, perr := ex.Probe(ctx)
	if perr != nil {
		s.markUnreachable(ctx, h, perr)
		return nil, mapExecError(perr)
	}

	data, _ := json.Marshal(facts)
	h.Status = store.HostStatusReachable
	h.FactsJSON = string(data)
	h.LastError = ""
	if facts.Hostname != "" {
		h.Hostname = facts.Hostname
	}
	now := time.Now().UTC()
	h.LastProbeAt = &now
	if err := s.hosts.Update(ctx, h); err != nil {
		return nil, errs.Internal("保存探测结果失败").Wrap(err)
	}

	return &ProbeResult{Status: h.Status, Facts: facts, Warnings: buildWarnings(facts)}, nil
}

// TestConnection 在不落库的前提下测试主机连通性。
func (s *HostService) TestConnection(ctx context.Context, in HostInput) (*ProbeResult, error) {
	if strings.TrimSpace(in.IP) == "" {
		return nil, errs.BadRequest("IP 地址不能为空")
	}
	sec, err := s.creds.Secrets(ctx, in.CredentialID)
	if err != nil {
		return nil, err
	}
	user := in.SSHUser
	if user == "" {
		user = sec.Username
	}
	target := executor.Target{
		Name:            in.Name,
		Address:         strings.TrimSpace(in.IP),
		Port:            in.SSHPort,
		User:            user,
		Password:        sec.Password,
		PrivateKey:      sec.PrivateKey,
		Passphrase:      sec.Passphrase,
		SudoMode:        in.SudoMode,
		SudoPassword:    sec.SudoPassword,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}
	ex, err := s.factory.New(target)
	if err != nil {
		return nil, errs.Internal("创建执行器失败").Wrap(err)
	}
	defer ex.Close()

	facts, perr := ex.Probe(ctx)
	if perr != nil {
		return nil, mapExecError(perr)
	}
	return &ProbeResult{Status: store.HostStatusReachable, Facts: facts, Warnings: buildWarnings(facts)}, nil
}

// BatchProbe 并发探测多台主机。
func (s *HostService) BatchProbe(ctx context.Context, ids []uint64) []map[string]any {
	results := make([]map[string]any, len(ids))
	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func(idx int, hostID uint64) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res, err := s.Probe(ctx, hostID)
			item := map[string]any{"hostId": hostID}
			if err != nil {
				item["status"] = store.HostStatusUnreachable
				item["error"] = errs.From(err).Message
			} else {
				item["status"] = res.Status
				item["warnings"] = res.Warnings
			}
			results[idx] = item
		}(i, id)
	}
	wg.Wait()
	return results
}

// BuildTarget 组装执行器目标，供任务执行复用。
func (s *HostService) BuildTarget(ctx context.Context, h *store.Host, role string, meta map[string]string) (executor.Target, error) {
	sec, err := s.creds.Secrets(ctx, h.CredentialID)
	if err != nil {
		return executor.Target{}, err
	}
	user := h.SSHUser
	if user == "" {
		user = sec.Username
	}
	return executor.Target{
		HostID:          h.ID,
		Name:            h.Name,
		Address:         h.IP,
		Port:            h.SSHPort,
		User:            user,
		Password:        sec.Password,
		PrivateKey:      sec.PrivateKey,
		Passphrase:      sec.Passphrase,
		SudoMode:        h.SudoMode,
		SudoPassword:    sec.SudoPassword,
		HostKeyCallback: s.hostKeyCallback(ctx, h),
		ConnectTimeout:  s.sshCfg.ConnectTimeout,
		Keepalive:       s.sshCfg.Keepalive,
		MaxOutputBytes:  s.sshCfg.MaxOutputBytes,
		Role:            role,
		Meta:            meta,
	}, nil
}

func (s *HostService) hostKeyCallback(ctx context.Context, h *store.Host) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		records, err := s.known.ListByHost(ctx, h.ID)
		if err != nil {
			return err
		}
		if len(records) == 0 {
			switch h.KnownHostsPolicy {
			case "strict":
				return fmt.Errorf("严格模式要求预先记录主机密钥，请先在主机详情中重置指纹")
			case "insecure":
				return nil
			default:
				_ = s.known.Upsert(ctx, &store.KnownHost{
					HostID:      h.ID,
					KeyType:     key.Type(),
					Fingerprint: fp,
					PublicKey:   string(ssh.MarshalAuthorizedKey(key)),
				})
				return nil
			}
		}
		for _, r := range records {
			if r.Fingerprint == fp {
				return nil
			}
		}
		return fmt.Errorf("主机密钥指纹不匹配（已记录 %s，实际 %s），若为目标机重装请在主机详情重置指纹",
			records[0].Fingerprint, fp)
	}
}

func (s *HostService) markUnreachable(ctx context.Context, h *store.Host, cause error) {
	h.Status = store.HostStatusUnreachable
	h.LastError = errs.From(mapExecError(cause)).Message
	now := time.Now().UTC()
	h.LastProbeAt = &now
	_ = s.hosts.Update(ctx, h)
}

func toHostView(h *store.Host) HostView {
	v := HostView{Host: *h}
	v.FactsJSON = ""
	v.Labels = map[string]string{}
	if h.Labels != "" {
		_ = json.Unmarshal([]byte(h.Labels), &v.Labels)
	}
	if h.FactsJSON != "" {
		var facts executor.Facts
		if err := json.Unmarshal([]byte(h.FactsJSON), &facts); err == nil {
			v.Facts = &facts
		}
	}
	return v
}

func buildWarnings(f executor.Facts) []string {
	var warnings []string
	if f.SELinux == "enforcing" {
		warnings = append(warnings, "SELinux 处于 enforcing，部署前会被基线调整为 permissive")
	}
	if f.SwapEnabled {
		warnings = append(warnings, "swap 已启用，多数中间件建议关闭")
	}
	if f.ULimits.Nofile > 0 && f.ULimits.Nofile < 65535 {
		warnings = append(warnings, fmt.Sprintf("nofile=%d 偏低，基线阶段会调整到 65535", f.ULimits.Nofile))
	}
	if f.MemTotalMB > 0 && f.MemTotalMB < 2048 {
		warnings = append(warnings, "可用内存低于 2GB")
	}
	if !f.TimeSynced {
		warnings = append(warnings, "时间同步未确认，集群类中间件可能异常")
	}
	return warnings
}

func mapExecError(err error) error {
	switch {
	case errors.Is(err, executor.ErrAuth):
		return errs.New(502, errs.CodeHostAuthFailed, "目标主机认证失败").Wrap(err)
	case errors.Is(err, executor.ErrTimeout):
		return errs.New(504, errs.CodeHostTimeout, "连接或命令执行超时").Wrap(err)
	case errors.Is(err, executor.ErrConnect), errors.Is(err, executor.ErrTransport):
		return errs.New(502, errs.CodeHostUnreachable, "无法连接目标主机").Wrap(err)
	default:
		return errs.New(502, errs.CodeHostUnreachable, "探测目标主机失败").Wrap(err)
	}
}
