package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/mwdeploy/mwdeploy/internal/config"
)

// 执行错误的分类，便于上层决定是否重试。
var (
	ErrConnect   = errors.New("连接目标主机失败")
	ErrAuth      = errors.New("目标主机认证失败")
	ErrTransport = errors.New("SSH 传输失败")
	ErrTimeout   = errors.New("命令执行超时")
)

// SSHExecutor 基于单个 ssh.Client 复用会话。
type SSHExecutor struct {
	target Target
	cfg    config.SSHConfig

	mu         sync.Mutex
	client     *ssh.Client
	stopCh     chan struct{}
	closed     bool
	activeHook func(delta float64)
}

// NewSSH 创建 SSH 执行器（连接延迟建立）。
func NewSSH(t Target, cfg config.SSHConfig, activeHook ...func(delta float64)) *SSHExecutor {
	e := &SSHExecutor{target: t, cfg: cfg, stopCh: make(chan struct{})}
	if len(activeHook) > 0 {
		e.activeHook = activeHook[0]
	}
	return e
}

func (e *SSHExecutor) ensureClient(ctx context.Context) (*ssh.Client, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.closed {
		return nil, ErrTransport
	}
	if e.client != nil {
		return e.client, nil
	}

	timeout := e.target.ConnectTimeout
	if timeout <= 0 {
		timeout = e.cfg.ConnectTimeout
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	auths, err := e.authMethods()
	if err != nil {
		return nil, err
	}
	cb := e.target.HostKeyCallback
	if cb == nil {
		cb = ssh.InsecureIgnoreHostKey()
	}
	cfg := &ssh.ClientConfig{
		User:            e.target.User,
		Auth:            auths,
		HostKeyCallback: cb,
		Timeout:         timeout,
	}

	type dialResult struct {
		client *ssh.Client
		err    error
	}
	ch := make(chan dialResult, 1)
	go func() {
		c, derr := ssh.Dial("tcp", e.target.Addr(), cfg)
		ch <- dialResult{client: c, err: derr}
	}()

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %v", ErrTimeout, ctx.Err())
	case res := <-ch:
		if res.err != nil {
			if strings.Contains(strings.ToLower(res.err.Error()), "unable to authenticate") {
				return nil, fmt.Errorf("%w: %v", ErrAuth, res.err)
			}
			return nil, fmt.Errorf("%w: %v", ErrConnect, res.err)
		}
		e.client = res.client
		e.startKeepalive(res.client)
		if e.activeHook != nil {
			e.activeHook(1)
		}
		return e.client, nil
	}
}

func (e *SSHExecutor) authMethods() ([]ssh.AuthMethod, error) {
	var auths []ssh.AuthMethod
	if e.target.Password != "" {
		auths = append(auths, ssh.Password(e.target.Password))
	}
	if len(e.target.PrivateKey) > 0 {
		var (
			signer ssh.Signer
			err    error
		)
		if e.target.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(e.target.PrivateKey, []byte(e.target.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(e.target.PrivateKey)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: 解析私钥失败: %v", ErrAuth, err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if len(auths) == 0 {
		return nil, fmt.Errorf("%w: 缺少认证凭据", ErrAuth)
	}
	return auths, nil
}

func (e *SSHExecutor) startKeepalive(c *ssh.Client) {
	interval := e.target.Keepalive
	if interval <= 0 {
		interval = e.cfg.Keepalive
	}
	if interval <= 0 {
		interval = 30 * time.Second
	}
	stop := e.stopCh
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		failures := 0
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); err != nil {
					failures++
					if failures >= 3 {
						_ = c.Close()
						e.invalidate(c)
						return
					}
					continue
				}
				failures = 0
			}
		}
	}()
}

func (e *SSHExecutor) invalidate(c *ssh.Client) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.client == c {
		e.client = nil
		if e.activeHook != nil {
			e.activeHook(-1)
		}
	}
}

// Run 执行远端命令。退出码非 0 会体现在 Result 中，不返回 error。
func (e *SSHExecutor) Run(ctx context.Context, cmd Command) (Result, error) {
	start := time.Now()
	client, err := e.ensureClient(ctx)
	if err != nil {
		return Result{ExitCode: -1, Duration: time.Since(start)}, err
	}

	sess, err := client.NewSession()
	if err != nil {
		e.invalidate(client)
		return Result{ExitCode: -1, Duration: time.Since(start)}, fmt.Errorf("%w: %v", ErrTransport, err)
	}
	defer sess.Close()

	timeout := cmd.Timeout
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	maxOut := cmd.MaxOutput
	if maxOut <= 0 {
		maxOut = e.target.MaxOutputBytes
	}
	if maxOut <= 0 {
		maxOut = e.cfg.MaxOutputBytes
	}
	if maxOut <= 0 {
		maxOut = 1 << 20
	}

	cmdline, stdin := buildShell(cmd, e.target)
	stdout := &limitedBuffer{limit: maxOut}
	stderr := &limitedBuffer{limit: maxOut}
	sess.Stdout = stdout
	sess.Stderr = stderr
	if stdin != "" {
		sess.Stdin = strings.NewReader(stdin)
	}

	done := make(chan error, 1)
	go func() { done <- sess.Run(cmdline) }()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGINT)
		_ = sess.Close()
		return Result{ExitCode: -1, Stdout: stdout.String(), Stderr: stderr.String(), Duration: time.Since(start)},
			fmt.Errorf("%w: %v", ErrTimeout, ctx.Err())
	case <-timer.C:
		_ = sess.Signal(ssh.SIGINT)
		_ = sess.Close()
		return Result{ExitCode: -1, Stdout: stdout.String(), Stderr: stderr.String(), Duration: time.Since(start)},
			fmt.Errorf("%w: 命令执行超过 %s", ErrTimeout, timeout)
	case err := <-done:
		res := Result{
			Stdout:    stdout.String(),
			Stderr:    stderr.String(),
			Truncated: stdout.truncated || stderr.truncated,
			Duration:  time.Since(start),
		}
		if err == nil {
			res.ExitCode = 0
			return res, nil
		}
		var exitErr *ssh.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitStatus()
			return res, nil
		}
		e.invalidate(client)
		res.ExitCode = -1
		return res, fmt.Errorf("%w: %v", ErrTransport, err)
	}
}

// Probe 采集 facts。
func (e *SSHExecutor) Probe(ctx context.Context) (Facts, error) {
	return ProbeFacts(ctx, e)
}

// Close 关闭连接。
func (e *SSHExecutor) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	close(e.stopCh)
	if e.client != nil {
		err := e.client.Close()
		e.client = nil
		if e.activeHook != nil {
			e.activeHook(-1)
		}
		return err
	}
	return nil
}

func buildShell(cmd Command, t Target) (string, string) {
	sudoMode := t.SudoMode
	if sudoMode == "" {
		sudoMode = "nopasswd"
	}
	if t.User == "root" {
		sudoMode = "root"
	}

	prefix := ""
	stdin := cmd.Stdin
	if cmd.Sudo {
		switch sudoMode {
		case "root":
			prefix = ""
		case "password":
			prefix = "sudo -S -p '' "
			stdin = t.SudoPassword + "\n" + cmd.Stdin
		default:
			prefix = "sudo -n "
		}
	}

	core := "/bin/sh -c " + shellQuote(cmd.Cmd)
	if len(cmd.Env) > 0 {
		pairs := envPairs(cmd.Env)
		if cmd.Sudo && sudoMode != "root" {
			core = "env " + pairs + " " + core
		} else {
			core = pairs + " " + core
		}
	}

	full := "LC_ALL=C LANG=C " + prefix + core
	if cmd.Dir != "" {
		full = "cd " + shellQuote(cmd.Dir) + " && " + full
	}
	return full, stdin
}

func envPairs(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+shellQuote(env[k]))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int64
	truncated bool
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	if w.limit <= 0 {
		return w.buf.Write(p)
	}
	remain := w.limit - int64(w.buf.Len())
	if remain <= 0 {
		w.truncated = true
		return len(p), nil
	}
	if int64(len(p)) > remain {
		_, _ = w.buf.Write(p[:remain])
		w.truncated = true
		return len(p), nil
	}
	return w.buf.Write(p)
}

func (w *limitedBuffer) String() string { return w.buf.String() }
