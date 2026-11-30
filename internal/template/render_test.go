package template

import (
	"strings"
	"testing"
)

func testVars() map[string]any {
	return map[string]any{
		"params": map[string]any{
			"password": "a'b",
			"port":     6379,
			"enabled":  true,
			"backends": []any{"10.0.0.1:8080", "10.0.0.2:8080"},
		},
		"cluster": map[string]any{
			"name":         "prod-redis",
			"primaryIp":    "10.0.0.11",
			"ports":        map[string]any{"client": 6379},
			"hostsEntries": []any{"10.0.0.11 redis-01"},
		},
		"nodes": []map[string]any{
			{"index": 0, "ip": "10.0.0.11", "role": "master"},
			{"index": 1, "ip": "10.0.0.12", "role": "replica"},
		},
		"node":     map[string]any{"index": 0, "ip": "10.0.0.11", "role": "master"},
		"software": map[string]any{"version": "7.2.5"},
	}
}

func TestRenderBasic(t *testing.T) {
	r := New()
	out, err := r.Render("port {{ .params.port }} host {{ .cluster.primaryIp }}", testVars())
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if out != "port 6379 host 10.0.0.11" {
		t.Fatalf("渲染结果错误: %s", out)
	}
}

func TestRenderQuote(t *testing.T) {
	r := New()
	out, err := r.Render("requirepass {{ .params.password | quote }}", testVars())
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if !strings.Contains(out, `'a'\''b'`) {
		t.Fatalf("单引号未正确转义: %s", out)
	}
}

func TestRenderRangeAndCustomFuncs(t *testing.T) {
	r := New()
	tpl := `{{ range .params.backends }}server {{ . }};{{ end }}
first={{ ipAt 1 }} role={{ roleOf 1 }}`
	out, err := r.Render(tpl, testVars())
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if !strings.Contains(out, "first=10.0.0.12 role=replica") {
		t.Fatalf("自定义函数结果错误: %s", out)
	}
	if !strings.Contains(out, "server 10.0.0.1:8080;") {
		t.Fatalf("range 渲染错误: %s", out)
	}
}

// TestValidateSyntax 校验静态模板检查能识别非法索引并放行自定义函数。
func TestValidateSyntax(t *testing.T) {
	r := New()
	cases := []struct {
		text string
		bad  bool
	}{
		{`内存不足（当前 {{ index .facts.diskAvailGB "/" }}GB）`, false},
		{`内存不足（当前 {{ .facts.diskAvailGB['/'] }}GB）`, true},
		{`mkdir -p {{ .params.dataDir | quote }}`, false},
		{`{{ (index .nodes 0).hostname }}`, false},
		{`{{ .nodes[0].hostname }}`, true},
	}
	for _, c := range cases {
		err := r.Validate(c.text)
		if c.bad && err == nil {
			t.Errorf("期望语法错误但通过: %s", c.text)
		}
		if !c.bad && err != nil {
			t.Errorf("期望通过但报错: %s -> %v", c.text, err)
		}
	}
}

func TestRenderMissingKey(t *testing.T) {
	r := New()
	if _, err := r.Render("{{ .params.notExist }}", testVars()); err == nil {
		t.Fatal("期望未知变量报错")
	}
}

func TestRenderRejectsResidual(t *testing.T) {
	r := New()
	_, err := r.Render(`value {{ "{{" }} .params.port }}`, testVars())
	if err == nil {
		t.Fatal("期望残留模板标记被拒绝")
	}
}
