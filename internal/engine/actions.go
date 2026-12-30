package engine

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/baseline"
	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/exprx"
	"github.com/mwdeploy/mwdeploy/internal/plugin"
	"github.com/mwdeploy/mwdeploy/internal/template"
)

// templatePlaceholderRe 匹配模板占位符，用于渲染失败时清除原文。
var templatePlaceholderRe = regexp.MustCompile(`\{\{[^{}]*\}\}`)

// AssertionError 表示断言类失败，通常不需要重试。
type AssertionError struct{ Message string }

func (e *AssertionError) Error() string { return e.Message }

// ExecEnvironment 是动作执行上下文。
type ExecEnvironment struct {
	Exec       executor.Executor
	Vars       map[string]any
	Root       string
	PluginName string
	// IsFake 表示当前使用假执行器，部分断言与安装包解析会放宽。
	IsFake bool
	Logger func(level, line string)
	// Changes 收集本次任务在各主机上产生的变更，用于失败时的现场快照；可为 nil。
	Changes *ChangeRecorder
	// Host / HostID 标识当前动作执行的目标主机。
	Host   string
	HostID uint64
}

// ActionRunner 执行单个动作。
type ActionRunner struct {
	env  *ExecEnvironment
	tpl  *template.Renderer
	expr *exprx.Engine
}

// NewActionRunner 创建动作执行器。
func NewActionRunner(env *ExecEnvironment) *ActionRunner {
	return &ActionRunner{env: env, tpl: template.New(), expr: exprx.New()}
}

// Render 渲染一段模板文本，供调用方获取最终命令。
func (r *ActionRunner) Render(s string) (string, error) { return r.render(s) }

func (r *ActionRunner) recordBackup(path, backup string) {
	if r.env.Changes != nil {
		r.env.Changes.RecordBackup(r.env.Host, r.env.HostID, path, backup)
	}
}

func (r *ActionRunner) recordDir(path string) {
	if r.env.Changes != nil && path != "" {
		r.env.Changes.RecordDir(r.env.Host, r.env.HostID, path)
	}
}

func (r *ActionRunner) recordFile(path, sum string) {
	if r.env.Changes != nil && path != "" {
		r.env.Changes.RecordFile(r.env.Host, r.env.HostID, path, sum)
	}
}

func (r *ActionRunner) recordService(name string) {
	if r.env.Changes != nil && name != "" {
		r.env.Changes.RecordService(r.env.Host, r.env.HostID, name)
	}
}

// startedServiceRe 从成功执行的命令中提取被启用/启动/重启的 systemd 服务名，
// 用于失败快照里的“已启动服务”（脚本与模板之外最常见的变更来源）。
var startedServiceRe = regexp.MustCompile(`systemctl\s+(?:enable\s+--now|enable|start|restart)\s+([A-Za-z][A-Za-z0-9@._-]*)`)

// RunAll 顺序执行动作列表。
func (r *ActionRunner) RunAll(ctx context.Context, actions []plugin.Action, isCheck bool) error {
	for i := range actions {
		if err := r.RunAction(ctx, &actions[i], isCheck); err != nil {
			return err
		}
	}
	return nil
}

// RunAction 执行单个动作。
func (r *ActionRunner) RunAction(ctx context.Context, a *plugin.Action, isCheck bool) error {
	if a.When != "" {
		ok, err := r.expr.EvalBool(a.When, r.env.Vars)
		if err != nil {
			return err
		}
		if !ok {
			r.log("info", "动作条件不满足，跳过")
			return nil
		}
	}

	// 动作级日志：让后续输出能对应到具体操作，避免"只有一行结果不知道是什么"
	switch a.Type {
	case "command", "script", "upload", "template", "wait":
		r.log("info", "▸ "+actionLabel(a, isCheck))
	}

	switch a.Type {
	case "command":
		return r.runCommand(ctx, a, isCheck)
	case "script":
		return r.runScript(ctx, a)
	case "upload":
		return r.runUpload(ctx, a)
	case "template":
		return r.runTemplate(ctx, a)
	case "wait":
		return r.runWait(ctx, a)
	case "assert":
		return r.runAssert(ctx, a)
	case "sleep":
		return r.runSleep(ctx, a)
	case "baseline":
		return r.runBaseline(ctx, a)
	default:
		return fmt.Errorf("不支持的动作类型: %s", a.Type)
	}
}

// actionLabel 生成动作的可读标识，例如 "command: 读取 limits.d 中的 nofile"。
func actionLabel(a *plugin.Action, isCheck bool) string {
	label := strings.TrimSpace(a.Name)
	if label == "" {
		label = a.Type
	}
	if isCheck {
		return "检查: " + label
	}
	return a.Type + ": " + label
}

func (r *ActionRunner) runCommand(ctx context.Context, a *plugin.Action, isCheck bool) error {
	cmdline, err := r.render(a.Run)
	if err != nil {
		return err
	}
	stdin, err := r.render(a.Stdin)
	if err != nil {
		return err
	}
	dir, err := r.render(a.Dir)
	if err != nil {
		return err
	}
	env := map[string]string{}
	for k, v := range a.Env {
		rendered, rerr := r.render(v)
		if rerr != nil {
			return rerr
		}
		env[k] = rendered
	}

	// expect 里的正则/子串支持引用参数（如 ^{{ .params.nofile }}$），必须先渲染再匹配
	expect, eerr := r.renderExpect(a.Expect)
	if eerr != nil {
		return eerr
	}

	cmd := executor.Command{
		Cmd:         cmdline,
		Sudo:        a.Sudo,
		Env:         env,
		Dir:         dir,
		Stdin:       stdin,
		Timeout:     parseDuration(a.Timeout, 5*time.Minute),
		IsCheck:     isCheck,
		ExpectHints: stdoutHints(expect),
		StderrHints: stderrHints(expect),
	}
	res, err := r.env.Exec.Run(ctx, cmd)
	if err != nil {
		return err
	}
	SetResult(r.env.Vars, res)
	r.logResult(res)

	if !a.IgnoreExitCode && res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		return fmt.Errorf("命令退出码 %d: %s", res.ExitCode, truncate(msg, 400))
	}
	if err := r.checkExpect(expect, res); err != nil {
		return err
	}
	if !isCheck {
		for _, m := range startedServiceRe.FindAllStringSubmatch(cmdline, -1) {
			r.recordService(m[1])
		}
	}
	return nil
}

// renderExpect 渲染断言中的模板片段（如 ^{{ .params.nofile }}$）。
// ExitCode 是数值，不参与渲染。
func (r *ActionRunner) renderExpect(exp *plugin.Expect) (*plugin.Expect, error) {
	if exp == nil {
		return nil, nil
	}
	out := *exp
	var err error
	if out.StdoutContains, err = r.render(out.StdoutContains); err != nil {
		return nil, fmt.Errorf("渲染 stdoutContains 失败: %w", err)
	}
	if out.StdoutMatches, err = r.render(out.StdoutMatches); err != nil {
		return nil, fmt.Errorf("渲染 stdoutMatches 失败: %w", err)
	}
	if out.StderrContains, err = r.render(out.StderrContains); err != nil {
		return nil, fmt.Errorf("渲染 stderrContains 失败: %w", err)
	}
	if out.StderrNotMatches, err = r.render(out.StderrNotMatches); err != nil {
		return nil, fmt.Errorf("渲染 stderrNotMatches 失败: %w", err)
	}
	return &out, nil
}

func (r *ActionRunner) checkExpect(exp *plugin.Expect, res executor.Result) error {
	if exp == nil {
		return nil
	}
	// 命令输出通常以换行结尾，直接与 ^[1-9]$ 这类「整串匹配」的正则比较会失败，
	// 这里统一去掉行尾换行（保留内部换行），语义与 shell 里 $(cmd) 一致。
	stdout := strings.TrimRight(res.Stdout, "\r\n")
	stderr := strings.TrimRight(res.Stderr, "\r\n")

	if exp.ExitCode != nil && res.ExitCode != *exp.ExitCode {
		return &AssertionError{Message: fmt.Sprintf("期望退出码 %d，实际 %d", *exp.ExitCode, res.ExitCode)}
	}
	if exp.StdoutContains != "" && !strings.Contains(stdout, exp.StdoutContains) {
		return &AssertionError{Message: "输出中未找到预期内容: " + exp.StdoutContains}
	}
	if exp.StdoutMatches != "" && !r.env.IsFake {
		re, err := regexp.Compile(exp.StdoutMatches)
		if err != nil {
			return fmt.Errorf("stdoutMatches 正则非法: %w", err)
		}
		if !re.MatchString(stdout) {
			return &AssertionError{Message: "输出不匹配 " + exp.StdoutMatches}
		}
	}
	if exp.StderrContains != "" && !strings.Contains(stderr, exp.StderrContains) {
		return &AssertionError{Message: "错误输出中未找到预期内容: " + exp.StderrContains}
	}
	if exp.StderrNotMatches != "" && !r.env.IsFake {
		re, err := regexp.Compile(exp.StderrNotMatches)
		if err != nil {
			return fmt.Errorf("stderrNotMatches 正则非法: %w", err)
		}
		if re.MatchString(stderr) {
			return &AssertionError{Message: "错误输出命中禁止模式 " + exp.StderrNotMatches}
		}
	}
	return nil
}

func (r *ActionRunner) runScript(ctx context.Context, a *plugin.Action) error {
	rel, err := r.render(a.Src)
	if err != nil {
		return err
	}
	content, err := os.ReadFile(filepath.Join(r.env.Root, filepath.FromSlash(rel)))
	if err != nil {
		return fmt.Errorf("读取脚本 %s 失败: %w", rel, err)
	}

	args := make([]string, 0, len(a.Args))
	for _, arg := range a.Args {
		rendered, rerr := r.render(arg)
		if rerr != nil {
			return rerr
		}
		args = append(args, shellQuote(rendered))
	}

	remoteDir := a.RemoteDir
	if remoteDir == "" {
		remoteDir = "/tmp/mwdeploy"
	}
	remotePath := path.Join(remoteDir, fmt.Sprintf("%s.%d", filepath.Base(rel), time.Now().UnixNano()%1e6))

	if err := r.env.Exec.Upload(ctx, executor.UploadRequest{
		Content:    content,
		Dst:        remotePath,
		Mode:       "0700",
		CreateDirs: true,
	}); err != nil {
		return fmt.Errorf("上传脚本失败: %w", err)
	}

	interpreter := a.Interpreter
	var cmdline string
	if interpreter != "" {
		cmdline = interpreter + " " + shellQuote(remotePath)
	} else {
		cmdline = "chmod +x " + shellQuote(remotePath) + " && " + shellQuote(remotePath)
	}
	if len(args) > 0 {
		cmdline += " " + strings.Join(args, " ")
	}

	// 脚本动作同样支持 env（如 MYSQL_PWD），与 command 动作保持一致：
	// 之前漏传会让脚本里的客户端拿不到密码，表现为「Access denied ... (using password: NO)」
	env := map[string]string{}
	for k, v := range a.Env {
		rendered, rerr := r.render(v)
		if rerr != nil {
			return rerr
		}
		env[k] = rendered
	}

	res, err := r.env.Exec.Run(ctx, executor.Command{
		Cmd:     cmdline,
		Sudo:    a.Sudo,
		Env:     env,
		Timeout: parseDuration(a.Timeout, 30*time.Minute),
	})
	if err != nil {
		return err
	}
	SetResult(r.env.Vars, res)
	r.logResult(res)

	cleanup := true
	if a.Cleanup != nil {
		cleanup = *a.Cleanup
	}
	if cleanup {
		_, _ = r.env.Exec.Run(ctx, executor.Command{Cmd: "rm -f " + shellQuote(remotePath), Sudo: a.Sudo})
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("脚本退出码 %d: %s", res.ExitCode, truncate(res.Stderr, 400))
	}
	expect, eerr := r.renderExpect(a.Expect)
	if eerr != nil {
		return eerr
	}
	return r.checkExpect(expect, res)
}

func (r *ActionRunner) runUpload(ctx context.Context, a *plugin.Action) error {
	content, err := r.readSource(a.Src)
	if err != nil {
		return err
	}
	dst, err := r.render(a.Dst)
	if err != nil {
		return err
	}
	mode, _ := r.render(a.Mode)
	owner, _ := r.render(a.Owner)
	// checksum 支持引用插件变量（如 sha256:{{ .software.sha256 }}），
	// 不渲染会拿模板串与真实摘要比较，永远报「文件摘要不一致」
	checksum, cerr := r.render(a.Checksum)
	if cerr != nil {
		return cerr
	}
	createDirs := true
	if a.CreateDirs != nil {
		createDirs = *a.CreateDirs
	}
	req := executor.UploadRequest{
		Content:    content,
		Dst:        dst,
		Mode:       firstNonEmpty(mode, "0644"),
		Owner:      owner,
		Backup:     a.Backup != nil && *a.Backup,
		CreateDirs: createDirs,
		SHA256:     checksum,
		Sudo:       a.Sudo,
	}
	if err := r.env.Exec.Upload(ctx, req); err != nil {
		return err
	}
	// 提前识别「扩展名是 tar.gz 但内容未压缩」的情况，避免目标机只报 gzip 格式错误
	lower := strings.ToLower(dst)
	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		if len(content) < 2 || content[0] != 0x1f || content[1] != 0x8b {
			r.log("warn", fmt.Sprintf("%s 的内容不是 gzip 格式（可能是未压缩 tar），解压步骤需兼容处理", dst))
		}
	}
	r.log("info", fmt.Sprintf("已上传 %s（%d 字节）", dst, len(content)))
	return nil
}

func (r *ActionRunner) runTemplate(ctx context.Context, a *plugin.Action) error {
	rel, err := r.render(a.Src)
	if err != nil {
		return err
	}
	tplContent, err := os.ReadFile(filepath.Join(r.env.Root, filepath.FromSlash(rel)))
	if err != nil {
		return fmt.Errorf("读取模板 %s 失败: %w", rel, err)
	}
	rendered, err := r.tpl.Render(string(tplContent), r.env.Vars)
	if err != nil {
		return fmt.Errorf("渲染 %s 失败: %w", rel, err)
	}
	dst, err := r.render(a.Dst)
	if err != nil {
		return err
	}
	mode, _ := r.render(a.Mode)
	owner, _ := r.render(a.Owner)
	if mode == "" {
		mode = "0644"
	}

	skipUnchanged := true
	if a.SkipIfUnchanged != nil {
		skipUnchanged = *a.SkipIfUnchanged
	}
	existing, _ := r.env.Exec.Download(ctx, dst, 4<<20)
	if skipUnchanged && existing != nil && string(existing) == rendered {
		r.log("info", fmt.Sprintf("%s 内容未变化，跳过写入", dst))
		return nil
	}

	backup := true
	if a.Backup != nil {
		backup = *a.Backup
	}
	if backup && existing != nil {
		backupPath := fmt.Sprintf("%s.bak.%d", dst, time.Now().Unix())
		if err := r.env.Exec.Upload(ctx, executor.UploadRequest{
			Content:    existing,
			Dst:        backupPath,
			Mode:       mode,
			Owner:      owner,
			CreateDirs: false,
			Sudo:       a.Sudo,
		}); err == nil {
			r.log("info", "已备份原文件到 "+backupPath)
			r.recordBackup(dst, backupPath)
		}
	}

	if err := r.env.Exec.Upload(ctx, executor.UploadRequest{
		Content:    []byte(rendered),
		Dst:        dst,
		Mode:       mode,
		Owner:      owner,
		CreateDirs: true,
		Sudo:       a.Sudo,
	}); err != nil {
		return err
	}
	r.recordFile(dst, sha256Hex([]byte(rendered)))
	r.log("info", fmt.Sprintf("已渲染 %s（%d 字节）", dst, len(rendered)))
	return nil
}

func (r *ActionRunner) runWait(ctx context.Context, a *plugin.Action) error {
	interval := parseDuration(a.Interval, 2*time.Second)
	timeout := parseDuration(a.Timeout, 120*time.Second)
	deadline := time.Now().Add(timeout)

	for {
		ok, msg := r.checkWait(ctx, a)
		if ok {
			r.log("info", "等待条件已满足: "+msg)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待超时（%s）: %s", timeout, msg)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

func (r *ActionRunner) checkWait(ctx context.Context, a *plugin.Action) (bool, string) {
	params := renderMap(a.Params, func(s string) string {
		out, _ := r.render(s)
		return out
	})
	switch a.Until {
	case "port":
		host := fmt.Sprint(params["host"])
		port := fmt.Sprint(params["port"])
		if host == "" || host == "<nil>" {
			return false, "缺少 host 参数"
		}
		script := fmt.Sprintf(`(exec 3<>/dev/tcp/%s/%s) 2>/dev/null && exec 3>&- && exit 0 || exit 1`, host, port)
		res, err := r.env.Exec.Run(ctx, executor.Command{Cmd: "bash -c " + shellQuote(script), Timeout: 10 * time.Second})
		if err != nil {
			return false, err.Error()
		}
		return res.ExitCode == 0, fmt.Sprintf("端口 %s:%s", host, port)
	case "process":
		name := fmt.Sprint(params["name"])
		res, err := r.env.Exec.Run(ctx, executor.Command{Cmd: "pgrep -f " + shellQuote(name), Timeout: 10 * time.Second})
		if err != nil {
			return false, err.Error()
		}
		return res.ExitCode == 0, "进程 " + name
	case "file":
		p := fmt.Sprint(params["path"])
		cmd := "test -f " + shellQuote(p)
		if contains := fmt.Sprint(params["contains"]); contains != "" && contains != "<nil>" {
			cmd += " && grep -q " + shellQuote(contains) + " " + shellQuote(p)
		}
		res, err := r.env.Exec.Run(ctx, executor.Command{Cmd: cmd, Timeout: 10 * time.Second})
		if err != nil {
			return false, err.Error()
		}
		return res.ExitCode == 0, "文件 " + p
	case "command":
		run := fmt.Sprint(params["run"])
		if run == "" || run == "<nil>" {
			run = a.Run
		}
		res, err := r.env.Exec.Run(ctx, executor.Command{Cmd: run, Timeout: 30 * time.Second})
		if err != nil {
			return false, err.Error()
		}
		return res.ExitCode == 0, "命令返回 0"
	case "cluster":
		return false, "cluster 类型等待需要在 health 中声明"
	default:
		return false, "未知的等待类型: " + a.Until
	}
}

func (r *ActionRunner) runAssert(ctx context.Context, a *plugin.Action) error {
	// 表达式支持引用参数（如 facts.memTotalMB >= {{ .params.minMemoryMB }}），
	// 先渲染再交给 expr 求值。
	exprText := a.Expr
	if rendered, rerr := r.render(a.Expr); rerr == nil {
		exprText = rendered
	} else {
		return fmt.Errorf("断言表达式渲染失败: %w", rerr)
	}
	ok, err := r.expr.EvalBool(exprText, r.env.Vars)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	msg := a.Message
	if msg != "" {
		if rendered, rerr := r.render(msg); rerr == nil {
			msg = rendered
		} else {
			r.log("warn", "断言消息渲染失败: "+rerr.Error())
			// 回退：去掉无法解析的占位符，避免把 {{ ... }} 原文抛给用户
			msg = templatePlaceholderRe.ReplaceAllString(msg, "")
		}
	}
	if msg == "" {
		msg = "断言失败: " + a.Expr
	}
	return &AssertionError{Message: msg}
}

func (r *ActionRunner) runSleep(ctx context.Context, a *plugin.Action) error {
	d := parseDuration(a.Duration, time.Second)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (r *ActionRunner) runBaseline(ctx context.Context, a *plugin.Action) error {
	module, ok := baseline.Get(a.Module)
	if !ok {
		return fmt.Errorf("未知基线模块: %s", a.Module)
	}
	params := renderMap(a.Params, func(s string) string {
		out, _ := r.render(s)
		return out
	})
	bc := &baseline.Context{
		Exec: r.env.Exec,
		Vars: r.env.Vars,
		Log:  func(level, format string, args ...any) { r.log(level, fmt.Sprintf(format, args...)) },
	}
	res, err := module.Apply(ctx, bc, params)
	if err != nil {
		return fmt.Errorf("基线模块 %s 执行失败: %w", a.Module, err)
	}
	for _, msg := range res.Messages {
		r.log("info", fmt.Sprintf("[baseline:%s] %s", a.Module, msg))
	}
	if res.Changed {
		r.log("info", fmt.Sprintf("[baseline:%s] 已生效变更", a.Module))
	} else {
		r.log("info", fmt.Sprintf("[baseline:%s] 无需变更", a.Module))
	}
	if res.RebootRequired {
		r.log("warn", fmt.Sprintf("[baseline:%s] 需要重启目标机后完全生效", a.Module))
	}
	if a.Module == "users" {
		// users 模块会创建/确保一批目录，记录下来用于失败现场快照
		if dirs, ok := params["dirs"].([]any); ok {
			for _, item := range dirs {
				if m, ok := item.(map[string]any); ok {
					r.recordDir(fmt.Sprint(m["path"]))
				}
			}
		}
	}
	return nil
}

func (r *ActionRunner) readSource(src string) ([]byte, error) {
	if r.env.IsFake {
		return []byte("fake-artifact"), nil
	}
	// artifacts:// 路径同样包含 {{ .software.version }} 等变量，必须先渲染再判断前缀
	rendered, err := r.render(src)
	if err != nil {
		return nil, err
	}
	src = rendered
	if strings.HasPrefix(src, "artifacts://") {
		rest := strings.TrimPrefix(src, "artifacts://")
		parts := strings.Split(rest, "/")
		name := ""
		if len(parts) > 0 {
			name = parts[0]
		}
		fileName := parts[len(parts)-1]
		candidates := []string{filepath.Join(r.env.Root, "files", fileName)}
		if len(parts) > 2 {
			// 文档约定缓存布局 artifacts/<name>/<version>/<fileName>，优先于旧版扁平布局
			version := parts[len(parts)-2]
			candidates = append(candidates, filepath.Join(r.env.Root, "..", "..", "artifacts", name, version, fileName))
		}
		candidates = append(candidates, filepath.Join(r.env.Root, "..", "..", "artifacts", name, fileName))
		for _, c := range candidates {
			if data, err := os.ReadFile(c); err == nil {
				return data, nil
			}
		}
		return nil, fmt.Errorf("安装包 %s 未缓存：请将文件放入插件 files/ 目录，或配置平台 artifacts 缓存", src)
	}
	rel, err := r.render(src)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(r.env.Root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, fmt.Errorf("读取文件 %s 失败: %w", rel, err)
	}
	return data, nil
}

func (r *ActionRunner) render(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	return r.tpl.Render(s, r.env.Vars)
}

func (r *ActionRunner) log(level, line string) {
	if r.env.Logger != nil {
		r.env.Logger(level, line)
	}
}

func (r *ActionRunner) logResult(res executor.Result) {
	for _, line := range outputLines(res.Stdout) {
		r.log("info", line)
	}
	for _, line := range outputLines(res.Stderr) {
		r.log("warn", line)
	}
}

func outputLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 200 {
		lines = append(lines[:200], fmt.Sprintf("...（其余 %d 行已省略）", len(lines)-200))
	}
	return lines
}

func stdoutHints(exp *plugin.Expect) []string {
	if exp == nil {
		return nil
	}
	var out []string
	if exp.StdoutContains != "" {
		out = append(out, exp.StdoutContains)
	}
	return out
}

func stderrHints(exp *plugin.Expect) []string {
	if exp == nil {
		return nil
	}
	var out []string
	if exp.StderrContains != "" {
		out = append(out, exp.StderrContains)
	}
	return out
}

func renderMap(in map[string]any, render func(string) string) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = renderAny(v, render)
	}
	return out
}

func renderAny(v any, render func(string) string) any {
	switch val := v.(type) {
	case string:
		return render(val)
	case []any:
		list := make([]any, len(val))
		for i, item := range val {
			list[i] = renderAny(item, render)
		}
		return list
	case []string:
		list := make([]any, len(val))
		for i, item := range val {
			list[i] = render(item)
		}
		return list
	case map[string]any:
		return renderMap(val, render)
	case map[string]string:
		out := map[string]any{}
		for k, item := range val {
			out[k] = render(item)
		}
		return out
	default:
		return v
	}
}

func parseDuration(s string, def time.Duration) time.Duration {
	if strings.TrimSpace(s) == "" {
		return def
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return def
	}
	return d
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
