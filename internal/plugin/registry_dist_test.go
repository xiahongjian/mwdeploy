package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

func copyPlugin(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		t.Fatalf("复制插件失败: %v", err)
	}
}

func TestLoadAllDistOnly(t *testing.T) {
	root := t.TempDir()
	distDir := filepath.Join(root, "dist")
	copyPlugin(t, filepath.Join("..", "..", "examples", "plugins", "redis"), filepath.Join(distDir, "redis"))

	reg := NewRegistry(Options{
		DistDir:         distDir,
		PlatformVersion: "0.1.0",
	})
	list, err := reg.LoadAll()
	if err != nil {
		t.Fatalf("加载失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("期望 1 个插件，实际 %d", len(list))
	}
	if list[0].Source != SourceDist {
		t.Fatalf("来源应为 %s，实际 %s", SourceDist, list[0].Source)
	}
	if list[0].Status != "loaded" {
		t.Fatalf("插件应为 loaded，实际 %s，问题: %v", list[0].Status, list[0].Issues)
	}
}

func TestLoadAllCustomOverridesDist(t *testing.T) {
	root := t.TempDir()
	distDir := filepath.Join(root, "dist")
	customDir := filepath.Join(root, "custom")
	src := filepath.Join("..", "..", "examples", "plugins", "redis")
	copyPlugin(t, src, filepath.Join(distDir, "redis"))
	copyPlugin(t, src, filepath.Join(customDir, "redis"))

	reg := NewRegistry(Options{
		Dir:             customDir,
		DistDir:         distDir,
		PlatformVersion: "0.1.0",
	})
	list, err := reg.LoadAll()
	if err != nil {
		t.Fatalf("加载失败: %v", err)
	}

	p, ok := reg.Get("redis", "1.0.0")
	if !ok {
		t.Fatal("未找到 redis 插件")
	}
	if p.Source != SourceCustom {
		t.Fatalf("自定义目录应覆盖随包版本，实际来源 %s", p.Source)
	}

	counts := map[string]int{}
	for _, item := range list {
		counts[item.Key()]++
	}
	if counts["redis@1.0.0"] != 1 {
		t.Fatalf("同名同版本应去重为 1，实际 %d", counts["redis@1.0.0"])
	}
}

// TestScanRootSkipsNonPluginDirs 确保没有 manifest.yaml 的目录（如 schema/）不会被当成插件。
func TestScanRootSkipsNonPluginDirs(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"schema", "docs"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatalf("创建目录失败: %v", err)
		}
	}
	copyPlugin(t, filepath.Join("..", "..", "examples", "plugins", "redis"), filepath.Join(dir, "redis"))

	reg := NewRegistry(Options{Dir: dir, PlatformVersion: "0.1.0"})
	list, err := reg.LoadAll()
	if err != nil {
		t.Fatalf("加载失败: %v", err)
	}
	if len(list) != 1 || list[0].Name() != "redis" {
		t.Fatalf("只应加载 redis，实际 %d 个", len(list))
	}
}

func TestScanRootSkipsInternalDirs(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"_backup", ".cache"} {
		if err := os.MkdirAll(filepath.Join(dir, name, "redis"), 0o755); err != nil {
			t.Fatalf("创建目录失败: %v", err)
		}
	}
	reg := NewRegistry(Options{Dir: dir, PlatformVersion: "0.1.0"})
	list, err := reg.LoadAll()
	if err != nil {
		t.Fatalf("加载失败: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("内部目录不应被当作插件，实际加载 %d 个", len(list))
	}
}
