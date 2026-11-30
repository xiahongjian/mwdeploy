package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestExamplesMatchJSONSchema 确保示例插件的 manifest 与步骤文件都满足 JSON Schema。
func TestExamplesMatchJSONSchema(t *testing.T) {
	root := filepath.Join("..", "..", "examples", "plugins")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("读取示例插件目录失败: %v", err)
	}

	checked := 0
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "schema" {
			continue
		}
		dir := filepath.Join(root, entry.Name())

		raw, rerr := os.ReadFile(filepath.Join(dir, "manifest.yaml"))
		if rerr != nil {
			t.Fatalf("读取 %s 的 manifest 失败: %v", entry.Name(), rerr)
		}
		issues, serr := validateManifestDoc(dir, raw)
		if serr != nil {
			t.Fatalf("%s manifest schema 校验出错: %v", entry.Name(), serr)
		}
		if len(issues) > 0 {
			t.Errorf("%s manifest 不满足 schema: %v", entry.Name(), issues)
		}

		stepsDir := filepath.Join(dir, "steps")
		files, derr := os.ReadDir(stepsDir)
		if derr != nil {
			t.Fatalf("读取 %s/steps 失败: %v", entry.Name(), derr)
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".yaml") {
				continue
			}
			data, rerr := os.ReadFile(filepath.Join(stepsDir, f.Name()))
			if rerr != nil {
				t.Fatalf("读取 %s 失败: %v", f.Name(), rerr)
			}
			issues, serr := validateStepsDoc(dir, data)
			if serr != nil {
				t.Fatalf("%s/%s schema 校验出错: %v", entry.Name(), f.Name(), serr)
			}
			if len(issues) > 0 {
				t.Errorf("%s/%s 不满足 schema: %v", entry.Name(), f.Name(), issues)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("没有校验到任何步骤文件")
	}
}

// TestManifestSchemaRejectsInvalidDoc 确保 schema 能拦下结构错误的清单。
func TestManifestSchemaRejectsInvalidDoc(t *testing.T) {
	root := t.TempDir()
	pluginDir := filepath.Join(root, "demo")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	// schema 目录与插件目录同级
	if err := os.CopyFS(filepath.Join(root, "schema"),
		os.DirFS(filepath.Join("..", "..", "examples", "plugins", "schema"))); err != nil {
		t.Fatalf("复制 schema 失败: %v", err)
	}

	raw := []byte("apiVersion: mwdeploy.io/v1alpha1\nkind: MiddlewarePlugin\n")
	issues, err := validateManifestDoc(pluginDir, raw)
	if err != nil {
		t.Fatalf("校验出错: %v", err)
	}
	if len(issues) == 0 {
		t.Fatal("缺少 metadata/platform 等必填字段时应报错")
	}

	// 未知字段应被拒绝
	valid := []byte(`
apiVersion: mwdeploy.io/v1alpha1
kind: MiddlewarePlugin
metadata: {name: demo, version: "1.0.0", displayName: Demo, category: cache, unknownField: 1}
platform: {compat: ">=0.1.0 <1.0.0", os: [{family: rhel}], arch: [amd64]}
software: [{version: "1.0.0", source: {type: url, url: "https://example.com/a.tgz", sha256: "0000000000000000000000000000000000000000000000000000000000000000"}}]
topologies: [{name: standalone, displayName: 单机, nodeRange: {min: 1, max: 1}, roles: {server: {}}, steps: {precheck: steps/precheck.yaml}}]
`)
	issues, err = validateManifestDoc(pluginDir, valid)
	if err != nil {
		t.Fatalf("校验出错: %v", err)
	}
	if len(issues) == 0 {
		t.Fatal("未知字段 unknownField 应被拒绝")
	}
}

// TestSchemaCoversManifestFields 保证 schema 顶层字段与 Manifest 结构体不漂移。
func TestSchemaCoversManifestFields(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "plugins", "schema", "manifest.schema.json"))
	if err != nil {
		t.Fatalf("读取 schema 失败: %v", err)
	}
	var doc struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if uerr := json.Unmarshal(raw, &doc); uerr != nil {
		t.Fatalf("解析 schema 失败: %v", uerr)
	}

	want := yamlFieldSet(reflect.TypeOf(Manifest{}))
	for name := range want {
		if _, ok := doc.Properties[name]; !ok {
			t.Errorf("schema 缺少结构体字段 %q", name)
		}
	}
	for name := range doc.Properties {
		if !want[name] {
			t.Errorf("schema 多出结构体中没有的字段 %q", name)
		}
	}
}

// yamlFieldSet 返回结构体顶层（导出、非 -）的 yaml 字段名。
func yamlFieldSet(t reflect.Type) map[string]bool {
	out := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" {
			continue
		}
		tag := f.Tag.Get("yaml")
		if tag == "" || tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name != "" {
			out[name] = true
		}
	}
	return out
}
