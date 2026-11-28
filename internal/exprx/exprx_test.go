package exprx

import "testing"

func TestEvalBool(t *testing.T) {
	e := New()
	env := map[string]any{
		"facts": map[string]any{
			"os": map[string]any{"family": "rhel", "versionId": "9.3"},
		},
		"cluster": map[string]any{"topology": "sentinel", "nodeCount": 3},
		"params":  map[string]any{"vip": ""},
		"result":  map[string]any{"stdout": "3", "exitCode": 0},
		"node":    map[string]any{"role": "replica"},
	}

	cases := []struct {
		expr string
		want bool
	}{
		{"facts.os.family in ['rhel', 'debian']", true},
		{"facts.os.versionId matches '^[89]'", true},
		{"cluster.topology == 'sentinel' && cluster.nodeCount == 3", true},
		{"node.role in ['master', 'server']", false},
		{"int(result.stdout) == cluster.nodeCount", true},
		{"params.vip != null && params.vip != ''", false},
		{"!(result.exitCode != 0)", true},
	}
	for _, c := range cases {
		got, err := e.EvalBool(c.expr, env)
		if err != nil {
			t.Fatalf("%s 求值失败: %v", c.expr, err)
		}
		if got != c.want {
			t.Errorf("%s 期望 %v，实际 %v", c.expr, c.want, got)
		}
	}
}

func TestEvalUnknownVariable(t *testing.T) {
	e := New()
	if _, err := e.EvalBool("foo.bar == 1", map[string]any{}); err == nil {
		t.Fatal("期望未定义变量报错")
	}
}

func TestNormalize(t *testing.T) {
	if got := Normalize("result.stderr =~ 'timeout'"); got != "result.stderr matches 'timeout'" {
		t.Fatalf("=~ 未转换: %s", got)
	}
	if got := Normalize("params.vip != null"); got != "params.vip != nil" {
		t.Fatalf("null 未转换: %s", got)
	}
}
