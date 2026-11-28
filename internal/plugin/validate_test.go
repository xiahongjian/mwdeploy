package plugin

import (
	"path/filepath"
	"testing"
)

func TestValidateExamplePlugins(t *testing.T) {
	dirs := []string{"redis", "mysql", "nginx", "rabbitmq", "elasticsearch"}
	for _, name := range dirs {
		name := name
		t.Run(name, func(t *testing.T) {
			root := filepath.Join("..", "..", "examples", "plugins", name)
			res, err := ValidateDir(root, "0.1.0")
			if err != nil {
				t.Fatalf("解析插件失败: %v", err)
			}
			for _, issue := range res.Issues {
				if issue.Severity == SeverityError {
					t.Errorf("意外错误: %s", issue.String())
				}
			}
			if !res.Compatible {
				t.Errorf("插件与平台版本不兼容")
			}
			if len(res.Manifest.Topologies) == 0 {
				t.Errorf("插件没有声明拓扑")
			}
			for i := range res.Manifest.Topologies {
				if len(res.Manifest.Topologies[i].RoleOrder) == 0 {
					t.Errorf("拓扑 %s 未保留角色声明顺序", res.Manifest.Topologies[i].Name)
				}
			}
		})
	}
}

func TestValidateDetectsUnknownField(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "manifest.yaml", `apiVersion: mwdeploy.io/v1alpha1
kind: MiddlewarePlugin
unexpectedField: true
`)
	if _, err := ParseManifest(dir); err == nil {
		t.Fatal("期望因为未知字段报错，实际通过")
	}
}

func TestParamSchemaApply(t *testing.T) {
	raw := []byte(`{
	  "type": "object",
	  "required": ["password"],
	  "properties": {
	    "password": {"type": "string", "title": "密码", "minLength": 8, "x-ui": {"secret": true}},
	    "port": {"type": "integer", "title": "端口", "default": 6379, "minimum": 1, "maximum": 65535}
	  }
	}`)
	schema, err := ParseParamSchema(raw)
	if err != nil {
		t.Fatalf("解析 schema 失败: %v", err)
	}

	out, issues := schema.Apply(map[string]any{"password": "12345678"})
	if len(issues) != 0 {
		t.Fatalf("期望无校验问题，实际: %v", issues)
	}
	if out["port"] != 6379 {
		t.Fatalf("默认值未填充: %v", out["port"])
	}

	_, issues = schema.Apply(map[string]any{"password": "123"})
	if len(issues) == 0 {
		t.Fatal("期望长度校验失败")
	}

	secrets := schema.SecretFields()
	if len(secrets) != 1 || secrets[0] != "password" {
		t.Fatalf("敏感字段识别错误: %v", secrets)
	}
}

func TestTargetSpecParse(t *testing.T) {
	sf, err := ParseStepFile(filepath.Join("testdata", "targets.yaml"))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if sf.Steps[0].Scope.Targets.Raw != "role:replica" {
		t.Fatalf("字符串 targets 解析错误: %+v", sf.Steps[0].Scope.Targets)
	}
	if len(sf.Steps[1].Scope.Targets.Indexes) != 2 {
		t.Fatalf("数组 targets 解析错误: %+v", sf.Steps[1].Scope.Targets)
	}
}
