package plugin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"gopkg.in/yaml.v3"

	"github.com/mwdeploy/mwdeploy/schema"
)

// 说明：manifest.yaml / steps/*.yaml 的结构约束由平台级 schema 包内嵌的 JSON Schema 描述，
// 这里在加载插件时做一层结构校验，业务语义仍由 validate.go 中的手写规则负责。
// 由于 schema 已内嵌二进制，plugin validate 在任何目录均可执行结构校验，无需依赖相对路径。

var (
	schemaMu    sync.Mutex
	schemaCache = map[string]*jsonschema.Schema{}
)

// loadDocSchema 从内嵌资源编译并缓存指定名称的 JSON Schema。
func loadDocSchema(name string) (*jsonschema.Schema, error) {
	schemaMu.Lock()
	defer schemaMu.Unlock()
	if s, ok := schemaCache[name]; ok {
		return s, nil
	}
	var data []byte
	var err error
	switch name {
	case "manifest.schema.json":
		data, err = schema.Manifest()
	case "steps.schema.json":
		data, err = schema.Steps()
	default:
		return nil, fmt.Errorf("未知 schema: %s", name)
	}
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	url := "https://mwdeploy.io/schemas/v1/" + name
	if err := compiler.AddResource(url, bytes.NewReader(data)); err != nil {
		return nil, err
	}
	s, cerr := compiler.Compile(url)
	if cerr != nil {
		return nil, cerr
	}
	schemaCache[name] = s
	return s, nil
}

// validateManifestDoc 用 manifest.schema.json 校验清单原文。
func validateManifestDoc(raw []byte) ([]Issue, error) {
	return validateDocBySchema("manifest.schema.json", raw)
}

// validateStepsDoc 用 steps.schema.json 校验阶段文件原文。
func validateStepsDoc(raw []byte) ([]Issue, error) {
	return validateDocBySchema("steps.schema.json", raw)
}

func validateDocBySchema(schemaName string, raw []byte) ([]Issue, error) {
	s, err := loadDocSchema(schemaName)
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

	if verr := s.Validate(instance); verr != nil {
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
