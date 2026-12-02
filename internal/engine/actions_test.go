package engine

import (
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
