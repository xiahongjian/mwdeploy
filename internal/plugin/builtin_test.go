package plugin

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"

	builtinplugins "github.com/mwdeploy/mwdeploy/examples/plugins"
)

func TestBuiltinFSComplete(t *testing.T) {
	entries, err := fs.ReadDir(builtinplugins.FS, ".")
	if err != nil {
		t.Fatalf("读取内嵌文件系统失败: %v", err)
	}
	var got []string
	for _, e := range entries {
		if e.IsDir() {
			got = append(got, e.Name())
		}
	}
	sort.Strings(got)
	want := []string{"elasticsearch", "mysql", "nginx", "rabbitmq", "redis"}
	if len(got) != len(want) {
		t.Fatalf("内嵌插件数量不符，期望 %v，实际 %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("内嵌插件列表不符，期望 %v，实际 %v", want, got)
		}
	}
}

func TestSyncBuiltinIdempotent(t *testing.T) {
	target := filepath.Join(t.TempDir(), "_builtin")
	first, err := SyncBuiltin(builtinplugins.FS, target)
	if err != nil {
		t.Fatalf("首次同步失败: %v", err)
	}
	if first.Written == 0 {
		t.Fatal("首次同步应写入文件")
	}
	if len(first.Plugins) != 5 {
		t.Fatalf("同步涉及插件数应为 5，实际 %v", first.Plugins)
	}
	if _, err := os.Stat(filepath.Join(target, "redis", "manifest.yaml")); err != nil {
		t.Fatalf("同步后缺少 manifest: %v", err)
	}

	second, err := SyncBuiltin(builtinplugins.FS, target)
	if err != nil {
		t.Fatalf("二次同步失败: %v", err)
	}
	if second.Written != 0 {
		t.Fatalf("二次同步不应再写文件，实际写入 %d", second.Written)
	}
	if second.Skipped != first.Written+first.Skipped {
		t.Fatalf("跳过的文件数不符：first=%d/%d second=%d",
			first.Written, first.Skipped, second.Skipped)
	}
}

func TestSyncBuiltinOverwritesChangedFile(t *testing.T) {
	target := filepath.Join(t.TempDir(), "_builtin")
	if _, err := SyncBuiltin(builtinplugins.FS, target); err != nil {
		t.Fatalf("同步失败: %v", err)
	}
	path := filepath.Join(target, "redis", "README.md")
	if err := os.WriteFile(path, []byte("tampered"), 0o644); err != nil {
		t.Fatalf("改写文件失败: %v", err)
	}
	res, err := SyncBuiltin(builtinplugins.FS, target)
	if err != nil {
		t.Fatalf("同步失败: %v", err)
	}
	if res.Written != 1 {
		t.Fatalf("应只重写被改动的 1 个文件，实际 %d", res.Written)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取文件失败: %v", err)
	}
	if string(data) == "tampered" {
		t.Fatal("文件未被内置版本覆盖")
	}
}

func TestLoadAllWithBuiltinAndExternalOverride(t *testing.T) {
	root := t.TempDir()
	builtinDir := filepath.Join(root, "_builtin")
	if _, err := SyncBuiltin(builtinplugins.FS, builtinDir); err != nil {
		t.Fatalf("同步内置插件失败: %v", err)
	}

	// 外部目录：复制一份 redis，模拟现场覆盖
	externalDir := filepath.Join(root, "external")
	redisFS, err := fs.Sub(builtinplugins.FS, "redis")
	if err != nil {
		t.Fatalf("构造子文件系统失败: %v", err)
	}
	if err := os.CopyFS(filepath.Join(externalDir, "redis"), redisFS); err != nil {
		t.Fatalf("复制插件失败: %v", err)
	}

	reg := NewRegistry(Options{
		Dir:             externalDir,
		BuiltinDir:      builtinDir,
		PlatformVersion: "0.1.0",
	})
	list, err := reg.LoadAll()
	if err != nil {
		t.Fatalf("加载失败: %v", err)
	}

	counts := map[string]int{}
	for _, p := range list {
		counts[p.Key()]++
		t.Logf("loaded key=%s status=%s source=%s root=%s issues=%v",
			p.Key(), p.Status, p.Source, p.Manifest.Root, p.Issues)
	}
	if counts["redis@1.0.0"] != 1 {
		t.Fatalf("同名同版本插件应去重为 1，实际 %d", counts["redis@1.0.0"])
	}

	p, ok := reg.Get("redis", "1.0.0")
	if !ok {
		t.Fatal("未找到 redis 插件")
	}
	if p.Source != SourceExternal {
		t.Fatalf("外部版本应覆盖内置版本，实际来源 %s", p.Source)
	}

	mysql, ok := reg.Get("mysql", "1.0.0")
	if !ok {
		t.Fatal("未找到 mysql 插件")
	}
	if mysql.Source != SourceBuiltin {
		t.Fatalf("未提供外部版本的插件应来自内置，实际 %s", mysql.Source)
	}
	if mysql.Status != "loaded" {
		t.Fatalf("内置 mysql 应为 loaded，实际 %s，问题: %v", mysql.Status, mysql.Issues)
	}
}

func TestScanRootSkipsInternalDirs(t *testing.T) {
	dir := t.TempDir()
	// 构造 _builtin 与 .cache 目录，均应被跳过
	for _, name := range []string{"_builtin", ".cache"} {
		if err := os.MkdirAll(filepath.Join(dir, name, "x"), 0o755); err != nil {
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
