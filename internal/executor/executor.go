// Package executor 抽象对目标主机的远程执行能力。
package executor

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/mwdeploy/mwdeploy/internal/config"
)

// Executor 是平台与目标主机交互的唯一通道。
type Executor interface {
	// Probe 采集目标机 facts。
	Probe(ctx context.Context) (Facts, error)
	// Run 执行远端命令。
	Run(ctx context.Context, cmd Command) (Result, error)
	// Upload 上传文件，实现需保证原子替换。
	Upload(ctx context.Context, req UploadRequest) error
	// Download 读取远端文件。
	Download(ctx context.Context, path string, maxBytes int64) ([]byte, error)
	// Close 释放连接。
	Close() error
}

// Satisfier 由支持幂等状态记录的执行器实现（目前是假执行器）。
type Satisfier interface {
	MarkSatisfied(ctx context.Context, checkCommand string)
}

// Command 描述一次远端命令。
type Command struct {
	Cmd         string
	Sudo        bool
	Env         map[string]string
	Dir         string
	Stdin       string
	Timeout     time.Duration
	MaxOutput   int64
	RedactStdin bool
	// IsCheck 标记该命令用于幂等探测，假执行器据此返回未满足状态。
	IsCheck bool
	// ExpectHints 是插件 expect 断言期望出现的输出片段，假执行器用它合成 stdout。
	ExpectHints []string
	// StderrHints 是期望出现在 stderr 的片段，假执行器用它合成 stderr。
	StderrHints []string
}

// Result 是命令执行结果。
type Result struct {
	ExitCode  int
	Stdout    string
	Stderr    string
	Truncated bool
	Duration  time.Duration
}

// UploadRequest 描述一次文件上传。
type UploadRequest struct {
	Content    []byte
	Dst        string
	Mode       string
	Owner      string
	Backup     bool
	CreateDirs bool
	SHA256     string
	Sudo       bool
}

// Target 是连接目标主机所需的全部信息。
type Target struct {
	HostID          uint64
	Name            string
	Address         string
	Port            int
	User            string
	Password        string
	PrivateKey      []byte
	Passphrase      string
	SudoMode        string
	SudoPassword    string
	HostKeyCallback ssh.HostKeyCallback
	ConnectTimeout  time.Duration
	Keepalive       time.Duration
	MaxOutputBytes  int64
	// Role 是节点在该集群中的角色，假执行器据此合成命令输出。
	Role string
	// Meta 承载执行器无关的上下文提示（如软件版本），仅假执行器使用。
	Meta map[string]string
}

// Addr 返回 host:port。
func (t Target) Addr() string {
	port := t.Port
	if port <= 0 {
		port = 22
	}
	return fmt.Sprintf("%s:%d", t.Address, port)
}

// Factory 按配置创建执行器。
type Factory struct {
	mode      string
	ssh       config.SSHConfig
	fake      *FakeRegistry
	activeHook func(delta float64)
}

// NewFactory 创建执行器工厂。
func NewFactory(cfg *config.Config) *Factory {
	return &Factory{
		mode: cfg.Executor.Mode,
		ssh:  cfg.Executor.SSH,
		fake: NewFakeRegistry(cfg.Executor.Fake.Seed, cfg.Executor.Fake.Latency),
	}
}

// SetActiveHook 设置活跃 SSH 连接计数回调（+1 建连、-1 关闭），用于指标埋点。
func (f *Factory) SetActiveHook(fn func(delta float64)) { f.activeHook = fn }

// Mode 返回当前执行器模式。
func (f *Factory) Mode() string { return f.mode }

// New 为目标主机创建执行器。
func (f *Factory) New(t Target) (Executor, error) {
	if f.mode == "fake" {
		return f.fake.NewExecutor(t), nil
	}
	if t.Address == "" {
		return nil, fmt.Errorf("目标主机地址为空")
	}
	return NewSSH(t, f.ssh, f.activeHook), nil
}

// FakeRegistry 返回假执行器状态表（仅 fake 模式有值）。
func (f *Factory) FakeRegistry() *FakeRegistry { return f.fake }
