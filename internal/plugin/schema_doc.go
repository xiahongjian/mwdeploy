package plugin

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"gopkg.in/yaml.v3"
)

// 说明：manifest.yaml / steps/*.yaml 的结构约束用 JSON Schema 描述（examples/plugins/schema/），
// 这里在加载插件时做一层结构校验，业务语义仍由 validate.go 中的手写规则负责。
// schema 目录缺失（例如发布包内）时自动跳过，不阻断加载。

var (
	schemaMu    sync.Mutex
	schemaCache = map[string]*jsonschema.Schema{}
)

// loadDocSchema 编译并缓存 JSON Schema。
func loadDocSchema(path string) (*jsonschema.Schema, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	schemaMu.Lock()
	defer schemaMu.Unlock()
	if s, ok := schemaCache[abs]; ok {
		return s, nil
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	s, cerr := compiler.Compile(abs)
	if cerr != nil {
		return nil, cerr
	}
	schemaCache[abs] = s
	return s, nil
}

// schemaDirOf 返回插件根目录同级的 schema 目录（examples/plugins/schema）。
func schemaDirOf(root string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(root)), "schema")
}

// validateManifestDoc 用 manifest.schema.json 校验清单原文。
func validateManifestDoc(root string, raw []byte) ([]Issue, error) {
	return validateDocBySchema(root, "manifest.schema.json", raw)
}

// validateStepsDoc 用 steps.schema.json 校验阶段文件原文。
func validateStepsDoc(root string, raw []byte) ([]Issue, error) {
	return validateDocBySchema(root, "steps.schema.json", raw)
}

func validateDocBySchema(root, schemaName string, raw []byte) ([]Issue, error) {
	path := filepath.Join(schemaDirOf(root), schemaName)
	if _, err := os.Stat(path); err != nil {
		return nil, nil // 无 schema 目录时跳过
	}
	schema, err := loadDocSchema(path)
	if err != nil {
		return nil, fmt.Errorf("加载 %s 失败: %w", schemaName, err)
	}

	var doc any
	if uerr := yaml.Unmarshal(raw, &doc); uerr != nil {
		return nil, fmt.Errorf("解析 YAML 失败: %w", uerr)
	}
	// yaml.v3 解析出的结构（map[string]any / []any / 标量）本身与 JSON 兼容
	normalized, merr := json.Marshal(doc)
	if merr != nil {
		return nil, fmt.Errorf("转换为 JSON 失败: %w", merr)
	}
	var instance any
	dec := json.NewDecoder(strings.NewReader(string(normalized)))
	dec.UseNumber()
	if derr := dec.Decode(&instance); derr != nil {
		return nil, fmt.Errorf("解析 JSON 失败: %w", derr)
	}

	if verr := schema.Validate(instance); verr != nil {
		return toIssues(verr), nil
	}
	return nil, nil
}

// toIssues 把 jsonschema 的校验错误展开为扁平的问题列表。
func toIssues(err error) []Issue {
	ve, ok := err.(*jsonschema.ValidationError)
	if !ok {
		return []Issue{{Path: "schema", Message: err.Error(), Severity: SeverityError}}
	}
	var out []Issue
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			path := strings.TrimPrefix(e.InstanceLocation, "/")
			path = strings.ReplaceAll(path, "/", ".")
			if path == "" {
				path = "manifest"
			}
			out = append(out, Issue{Path: path, Message: e.Message, Severity: SeverityError})
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(ve)
	return out
}
