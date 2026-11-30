package baseline

import (
	"strings"
	"testing"
)

func countSysctlKey(conf, key string) int {
	n := 0
	for _, line := range strings.Split(conf, "\n") {
		if strings.HasPrefix(line, key+" =") {
			n++
		}
	}
	return n
}

// TestBuildSysctlConfOverridesInPlace 保证 overrides 覆盖同名键而不是追加重复行。
func TestBuildSysctlConfOverridesInPlace(t *testing.T) {
	conf, err := buildSysctlConf("es", map[string]string{
		"vm.max_map_count": "524288",
		"vm.swappiness":    "10",
	})
	if err != nil {
		t.Fatalf("构建失败: %v", err)
	}
	for _, key := range []string{"vm.max_map_count", "vm.swappiness"} {
		if n := countSysctlKey(conf, key); n != 1 {
			t.Fatalf("%s 应只出现一次，实际 %d 次:\n%s", key, n, conf)
		}
	}
	if !strings.Contains(conf, "vm.max_map_count = 524288") {
		t.Fatalf("override 未生效:\n%s", conf)
	}
	if !strings.Contains(conf, "vm.swappiness = 10") {
		t.Fatalf("swappiness override 未生效:\n%s", conf)
	}
}

// TestBuildSysctlConfAppendsNewKeyStable 新增键按字典序追加，且多次构建结果一致。
func TestBuildSysctlConfAppendsNewKeyStable(t *testing.T) {
	a, err := buildSysctlConf("common", map[string]string{
		"vm.overcommit_memory": "1",
		"net.core.somaxconn":   "32768",
	})
	if err != nil {
		t.Fatalf("构建失败: %v", err)
	}
	b, err := buildSysctlConf("common", map[string]string{
		"net.core.somaxconn":   "32768",
		"vm.overcommit_memory": "1",
	})
	if err != nil {
		t.Fatalf("构建失败: %v", err)
	}
	if a != b {
		t.Fatalf("相同 overrides 应产生稳定输出:\n--- a ---\n%s\n--- b ---\n%s", a, b)
	}
	if n := countSysctlKey(a, "net.core.somaxconn"); n != 1 {
		t.Fatalf("net.core.somaxconn 应只出现一次，实际 %d 次", n)
	}
	if n := countSysctlKey(a, "vm.overcommit_memory"); n != 1 {
		t.Fatalf("vm.overcommit_memory 应只出现一次，实际 %d 次", n)
	}
}

func TestBuildSysctlConfUnknownProfile(t *testing.T) {
	if _, err := buildSysctlConf("nope", nil); err == nil {
		t.Fatal("未知 profile 应报错")
	}
}

// TestBuildSysctlConfEmptyOverrideIgnored 空值不写入，避免生成非法行。
func TestBuildSysctlConfEmptyOverrideIgnored(t *testing.T) {
	conf, err := buildSysctlConf("common", map[string]string{"vm.overcommit_memory": "  "})
	if err != nil {
		t.Fatalf("构建失败: %v", err)
	}
	if countSysctlKey(conf, "vm.overcommit_memory") != 0 {
		t.Fatalf("空值不应写入:\n%s", conf)
	}
}
