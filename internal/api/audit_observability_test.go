package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mwdeploy/mwdeploy/internal/service"
)

// rawDo 使用指定 token 发请求，方便测试匿名登录与自定义角色。
func (a *testApp) rawDo(method, path string, body any, token string) (int, string) {
	a.t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			a.t.Fatalf("序列化请求失败: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, a.base+path, reader)
	if err != nil {
		a.t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatalf("请求 %s %s 失败: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}

func (a *testApp) auditTotal() int64 {
	a.t.Helper()
	var out struct {
		Total int64 `json:"total"`
	}
	if code := a.do("GET", "/audits", nil, &out); code != http.StatusOK {
		a.t.Fatalf("查询审计失败: %d", code)
	}
	return out.Total
}

// TestAuditAndObservability 验证审计中间件（含敏感信息脱敏）、权限与可观测性汇总接口。
func TestAuditAndObservability(t *testing.T) {
	app := newTestApp(t)
	app.login()

	// 创建凭据（含明文密码），验证审计记录且不含明文
	code, raw := app.rawDo("POST", "/credentials", map[string]any{
		"name": "audit-cred", "type": "password", "username": "root", "secret": "SuperSecret#2026",
	}, app.token)
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("创建凭据失败: %d %s", code, raw)
	}
	if strings.Contains(raw, "SuperSecret#2026") {
		t.Fatal("创建凭据响应不应回显明文密码")
	}

	var audits struct {
		Items []service.AuditVO `json:"items"`
		Total int64             `json:"total"`
	}
	if code := app.do("GET", "/audits", nil, &audits); code != http.StatusOK {
		t.Fatalf("查询审计失败: %d", code)
	}
	if audits.Total < 2 {
		t.Fatalf("应至少记录登录与创建凭据两条审计，实际 %d", audits.Total)
	}
	foundCred := false
	for _, a := range audits.Items {
		if a.Action == "POST /api/v1/credentials" {
			foundCred = true
			if a.ActorName != "admin" {
				t.Fatalf("审计操作人应为 admin，实际 %q", a.ActorName)
			}
			body, _ := a.Detail["body"].(map[string]any)
			if body == nil || body["secret"] != "******" {
				t.Fatalf("审计明细应对 secret 打码，实际 %+v", a.Detail)
			}
			// 审计明细整体不得包含明文密码
			if b, _ := json.Marshal(a.Detail); strings.Contains(string(b), "SuperSecret#2026") {
				t.Fatalf("审计明细泄露明文密码: %s", b)
			}
		}
	}
	if !foundCred {
		t.Fatalf("未找到凭据创建审计: %+v", audits.Items)
	}

	if code := app.do("GET", "/audits?action=POST+%2Fapi%2Fv1%2Fcredentials", nil, &audits); code != http.StatusOK {
		t.Fatalf("按 action 过滤审计失败: %d", code)
	}
	if audits.Total != 1 {
		t.Fatalf("按 action 过滤应返回 1 条，实际 %d", audits.Total)
	}

	var actions struct {
		Items []string `json:"items"`
	}
	if code := app.do("GET", "/audits/actions", nil, &actions); code != http.StatusOK {
		t.Fatalf("查询审计动作失败: %d", code)
	}
	if len(actions.Items) == 0 {
		t.Fatal("审计动作列表不应为空")
	}

	// 非 admin 不可查询审计
	code, raw = app.rawDo("POST", "/users", map[string]any{
		"username": "viewer", "role": "viewer", "password": "viewer12345",
	}, app.token)
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("创建 viewer 失败: %d %s", code, raw)
	}
	code, raw = app.rawDo("POST", "/auth/login", map[string]any{
		"username": "viewer", "password": "viewer12345",
	}, "")
	if code != http.StatusOK {
		t.Fatalf("viewer 登录失败: %d %s", code, raw)
	}
	var viewerLogin map[string]any
	_ = json.Unmarshal([]byte(raw), &viewerLogin)
	viewerToken, _ := viewerLogin["token"].(string)
	code, _ = app.rawDo("GET", "/audits", nil, viewerToken)
	if code != http.StatusForbidden {
		t.Fatalf("viewer 查询审计应返回 403，实际 %d", code)
	}

	// 失败登录也应记审计，且状态为 401
	before := app.auditTotal()
	code, _ = app.rawDo("POST", "/auth/login", map[string]any{
		"username": "admin", "password": "wrong-password",
	}, "")
	if code != http.StatusUnauthorized {
		t.Fatalf("错误密码登录应返回 401，实际 %d", code)
	}
	app.do("GET", "/audits", nil, &audits)
	if audits.Total != before+1 {
		t.Fatalf("失败登录也应记审计，期望 %d 实际 %d", before+1, audits.Total)
	}
	top := audits.Items[0]
	if top.Action != "POST /api/v1/auth/login" || top.ActorName != "admin" {
		t.Fatalf("失败登录审计异常: %+v", top)
	}
	if status, _ := top.Detail["status"].(float64); status != http.StatusUnauthorized {
		t.Fatalf("失败登录审计状态应为 401，实际 %v", top.Detail["status"])
	}

	// 可观测性汇总：部署一个任务，验证成功率、慢步骤与 Prometheus 指标
	cid := app.createCluster(deployCase{
		name: "obs-redis", plugin: "redis", topology: "standalone",
		nodes: 1, network: "10.55.0.",
		params: func() map[string]any { return map[string]any{"password": "Red#2026"} },
	})
	_ = app.deploy(cid, true)

	var sum service.ObservabilitySummary
	if code := app.do("GET", "/observability/summary?days=7&topN=5", nil, &sum); code != http.StatusOK {
		t.Fatalf("查询可观测性汇总失败: %d", code)
	}
	if sum.WindowDays != 7 || sum.Succeeded < 1 || sum.SuccessRate <= 0 {
		t.Fatalf("成功率统计异常: %+v", sum)
	}
	if len(sum.SlowSteps) == 0 {
		t.Fatal("慢步骤 Top N 不应为空")
	}
	for _, s := range sum.SlowSteps {
		if s.DurationMS <= 0 {
			t.Fatalf("慢步骤耗时应 >0: %+v", s)
		}
	}

	mresp, err := http.Get(app.server.URL + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics 失败: %v", err)
	}
	mbytes, _ := io.ReadAll(mresp.Body)
	_ = mresp.Body.Close()
	metrics := string(mbytes)
	if mresp.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics 应为 200，实际 %d", mresp.StatusCode)
	}
	for _, name := range []string{
		"mwdeploy_tasks_created_total",
		"mwdeploy_tasks_finished_total",
		"mwdeploy_step_duration_seconds",
	} {
		if !strings.Contains(metrics, name) {
			t.Fatalf("/metrics 缺少指标 %s", name)
		}
	}
	if !strings.Contains(metrics, `mwdeploy_tasks_created_total{type="deploy"}`) {
		t.Fatalf("/metrics 缺少 deploy 任务创建计数:\n%s", metrics)
	}
}
