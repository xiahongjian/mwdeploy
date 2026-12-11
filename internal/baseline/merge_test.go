package baseline

import (
	"strings"
	"testing"
)

func TestMergeSysctlContributionsPriority(t *testing.T) {
	merged, err := mergeSysctlContributions([]baselineContribution{
		{
			Source:   "os-baseline-1",
			Priority: 100,
			Values: map[string]string{
				"vm.max_map_count": "524288",
				"vm.swappiness":    "10",
			},
		},
		{
			Source:   "redis-1",
			Priority: 10,
			Values: map[string]string{
				"vm.max_map_count":   "262144",
				"vm.swappiness":      "0",
				"net.core.somaxconn": "1024",
			},
		},
	})
	if err != nil {
		t.Fatalf("合并失败: %v", err)
	}
	if merged["vm.max_map_count"] != "524288" {
		t.Fatalf("高优先级值应保留，实际 %q", merged["vm.max_map_count"])
	}
	if merged["vm.swappiness"] != "10" {
		t.Fatalf("高优先级 swappiness 应保留，实际 %q", merged["vm.swappiness"])
	}
	if merged["net.core.somaxconn"] != "1024" {
		t.Fatalf("缺失键应补充，实际 %q", merged["net.core.somaxconn"])
	}
}

func TestMergeSysctlContributionsNumericMax(t *testing.T) {
	merged, err := mergeSysctlContributions([]baselineContribution{
		{Source: "a", Priority: 10, Values: map[string]string{"vm.max_map_count": "262144"}},
		{Source: "b", Priority: 10, Values: map[string]string{"vm.max_map_count": "524288"}},
	})
	if err != nil {
		t.Fatalf("合并失败: %v", err)
	}
	if merged["vm.max_map_count"] != "524288" {
		t.Fatalf("同优先级数值应取最大，实际 %q", merged["vm.max_map_count"])
	}
}

func TestMergeSysctlContributionsConflict(t *testing.T) {
	_, err := mergeSysctlContributions([]baselineContribution{
		{Source: "redis-1", Priority: 10, Values: map[string]string{"vm.swappiness": "0"}},
		{Source: "mysql-1", Priority: 10, Values: map[string]string{"vm.swappiness": "1"}},
	})
	if err == nil {
		t.Fatal("同优先级非数值冲突应报错")
	}
	if !strings.Contains(err.Error(), "vm.swappiness") ||
		!strings.Contains(err.Error(), "redis-1") ||
		!strings.Contains(err.Error(), "mysql-1") {
		t.Fatalf("冲突错误应包含键与来源: %v", err)
	}
}

func TestMergeUlimitContributions(t *testing.T) {
	merged := mergeUlimitContributions([]baselineContribution{
		{
			Source:   "redis-1",
			Priority: 10,
			Values: map[string]string{
				"nofile":         "65535",
				"nproc":          "4096",
				"memlock":        "unlimited",
				"applyToSystemd": "true",
			},
		},
		{
			Source:   "mysql-1",
			Priority: 10,
			Values: map[string]string{
				"nofile":         "100000",
				"nproc":          "65535",
				"memlock":        "67108864",
				"applyToSystemd": "false",
			},
		},
	})
	if merged.nofile != 100000 {
		t.Fatalf("nofile 应取最大，实际 %d", merged.nofile)
	}
	if merged.nproc != 65535 {
		t.Fatalf("nproc 应取最大，实际 %d", merged.nproc)
	}
	if merged.memlock != "unlimited" {
		t.Fatalf("memlock 应保留 unlimited，实际 %q", merged.memlock)
	}
	if !merged.applyToSystemd {
		t.Fatal("applyToSystemd 应为 true")
	}
}

func TestContributionIdentity(t *testing.T) {
	bc := &Context{Vars: map[string]any{
		"plugin":  map[string]any{"name": "os-baseline"},
		"cluster": map[string]any{"id": uint64(7)},
	}}
	source, priority := contributionIdentity(bc, nil)
	if source != "os-baseline-7" {
		t.Fatalf("source 非法: %q", source)
	}
	if priority != 100 {
		t.Fatalf("os-baseline 优先级应为 100，实际 %d", priority)
	}

	bc.Vars["plugin"] = map[string]any{"name": "redis"}
	source, priority = contributionIdentity(bc, map[string]any{"source": "redis/demo"})
	if source != "redis-demo" {
		t.Fatalf("source 应被安全化: %q", source)
	}
	if priority != 10 {
		t.Fatalf("普通插件优先级应为 10，实际 %d", priority)
	}
}
