package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/plugin"
)

// TestCheckExpectTrimsTrailingNewline 保证命令输出的行尾换行不影响整串正则匹配。
func TestCheckExpectTrimsTrailingNewline(t *testing.T) {
	r := &ActionRunner{env: &ExecEnvironment{}}

	cases := []struct {
		name    string
		pattern string
		stdout  string
		wantErr bool
	}{
		{"单行数字带换行应匹配", "^[1-9]$", "1\n", false},
		{"数字带 CRLF 应匹配", "^[1-9]$", "3\r\n", false},
		{"值为 0 不应匹配", "^[1-9]$", "0\n", true},
		{"多行输出不应匹配单行正则", "^[1-9]$", "1\n2\n", true},
		{"多行数字范围应匹配", "^[1-9][0-9]*$", "12\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := r.checkExpect(&plugin.Expect{StdoutMatches: tc.pattern},
				executor.Result{Stdout: tc.stdout, ExitCode: 0})
			if tc.wantErr && err == nil {
				t.Fatalf("期望失败但通过: stdout=%q pattern=%s", tc.stdout, tc.pattern)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("期望通过但失败: %v（stdout=%q）", err, tc.stdout)
			}
		})
	}
}

// TestRenderExpect 验证 expect 中的参数引用会被渲染成实际正则。
func TestRenderExpect(t *testing.T) {
	r := &ActionRunner{env: &ExecEnvironment{Vars: map[string]any{
		"params": map[string]any{"nofile": 65535, "memlock": "unlimited"},
	}}}

	exp, err := r.renderExpect(&plugin.Expect{StdoutMatches: "^{{ .params.nofile }}$"})
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if exp.StdoutMatches != "^65535$" {
		t.Fatalf("期望 ^65535$，实际 %s", exp.StdoutMatches)
	}
	if err := r.checkExpect(exp, executor.Result{Stdout: "65535\n"}); err != nil {
		t.Fatalf("渲染后的断言应通过: %v", err)
	}

	exp, err = r.renderExpect(&plugin.Expect{StdoutMatches: "^{{ .params.memlock }}$"})
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if exp.StdoutMatches != "^unlimited$" {
		t.Fatalf("期望 ^unlimited$，实际 %s", exp.StdoutMatches)
	}
}

// TestSetResultTrimsTrailingNewline 保证 result.stdout 可直接做整串比较。
func TestSetResultTrimsTrailingNewline(t *testing.T) {
	vars := map[string]any{}
	SetResult(vars, executor.Result{Stdout: "Permissive\n", Stderr: "warn\n", ExitCode: 0})

	res, ok := vars["result"].(map[string]any)
	if !ok {
		t.Fatal("result 变量类型错误")
	}
	if res["stdout"] != "Permissive" {
		t.Fatalf("stdout 应去掉行尾换行，实际 %q", res["stdout"])
	}
	if res["stderr"] != "warn" {
		t.Fatalf("stderr 应去掉行尾换行，实际 %q", res["stderr"])
	}
}

// captureExec 记录下发的命令，用于断言动作参数是否被正确传递。
type captureExec struct {
	commands []executor.Command
}

func (c *captureExec) Probe(context.Context) (executor.Facts, error) { return executor.Facts{}, nil }

func (c *captureExec) Run(_ context.Context, cmd executor.Command) (executor.Result, error) {
	c.commands = append(c.commands, cmd)
	return executor.Result{ExitCode: 0}, nil
}

func (c *captureExec) Upload(context.Context, executor.UploadRequest) error { return nil }

func (c *captureExec) Download(context.Context, string, int64) ([]byte, error) { return nil, nil }

func (c *captureExec) Close() error { return nil }

// TestRunScriptPassesEnv 保证脚本动作的 env 会传给执行器。
// xxl-job / nacos 的数据库初始化脚本依赖 MYSQL_PWD，漏传会表现为无密码连接被拒绝。
func TestRunScriptPassesEnv(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "init-db.sh"), []byte("#!/bin/bash\necho ok\n"), 0o600); err != nil {
		t.Fatalf("准备脚本失败: %v", err)
	}

	fake := &captureExec{}
	r := NewActionRunner(&ExecEnvironment{
		Exec: fake,
		Root: root,
		Vars: map[string]any{"params": map[string]any{"dbPassword": "S3cret#2026"}},
	})
	err := r.runScript(context.Background(), &plugin.Action{
		Type:        "script",
		Src:         "init-db.sh",
		Interpreter: "/bin/bash",
		Sudo:        true,
		Env:         map[string]string{"MYSQL_PWD": "{{ .params.dbPassword }}"},
	})
	if err != nil {
		t.Fatalf("执行脚本失败: %v", err)
	}
	if len(fake.commands) == 0 {
		t.Fatal("脚本未下发到执行器")
	}
	if got := fake.commands[0].Env["MYSQL_PWD"]; got != "S3cret#2026" {
		t.Fatalf("脚本 env 未正确传递，实际 %q", got)
	}
}
