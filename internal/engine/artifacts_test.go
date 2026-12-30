package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// TestReadSourceArtifactsVersionedLayout 保证 artifacts://<name>/<version>/<file> 同时支持
// 文档约定的版本化缓存布局与旧版扁平布局。
func TestReadSourceArtifactsVersionedLayout(t *testing.T) {
	root := t.TempDir()
	pluginRoot := filepath.Join(root, "plugins", "mysql")
	if err := os.MkdirAll(pluginRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	artifacts := filepath.Join(root, "artifacts", "mysql-shell")
	if err := os.MkdirAll(filepath.Join(artifacts, "8.0.36"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifacts, "8.0.36", "shell.tgz"), []byte("versioned"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifacts, "shell-flat.tgz"), []byte("flat"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := NewActionRunner(&ExecEnvironment{Exec: &memExec{}, Root: pluginRoot, Vars: map[string]any{}})

	got, err := r.readSource("artifacts://mysql-shell/8.0.36/shell.tgz")
	if err != nil {
		t.Fatalf("读取版本化 artifacts 失败: %v", err)
	}
	if string(got) != "versioned" {
		t.Fatalf("应优先读取 artifacts/<name>/<version>/ 下的文件，实际 %q", got)
	}

	got, err = r.readSource("artifacts://mysql-shell/shell-flat.tgz")
	if err != nil {
		t.Fatalf("读取扁平 artifacts 失败: %v", err)
	}
	if string(got) != "flat" {
		t.Fatalf("应兼容旧版扁平布局，实际 %q", got)
	}
}
