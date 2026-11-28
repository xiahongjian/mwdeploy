package plugin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// ParseManifest 严格解析插件清单，并保留 roles 的声明顺序。
func ParseManifest(root string) (*Manifest, error) {
	p := filepath.Join(root, "manifest.yaml")
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("读取 manifest.yaml 失败: %w", err)
	}
	sum := sha256.Sum256(data)

	var m Manifest
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("解析 manifest.yaml 失败: %w", err)
	}

	var raw yaml.Node
	if err := yaml.Unmarshal(data, &raw); err == nil {
		orders := extractRoleOrders(&raw)
		for i := range m.Topologies {
			if i < len(orders) && len(orders[i]) > 0 {
				m.Topologies[i].RoleOrder = orders[i]
			}
		}
	}
	for i := range m.Topologies {
		if len(m.Topologies[i].RoleOrder) == 0 {
			// 兜底：按 map 遍历（顺序不确定，但仅影响默认分配顺序）
			for name := range m.Topologies[i].Roles {
				m.Topologies[i].RoleOrder = append(m.Topologies[i].RoleOrder, name)
			}
		}
	}

	m.Root = root
	m.Hash = hex.EncodeToString(sum[:])
	return &m, nil
}

func extractRoleOrders(root *yaml.Node) [][]string {
	var out [][]string
	doc := root
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		doc = doc.Content[0]
	}
	if doc.Kind != yaml.MappingNode {
		return out
	}
	var topologies *yaml.Node
	for i := 0; i+1 < len(doc.Content); i += 2 {
		if doc.Content[i].Value == "topologies" {
			topologies = doc.Content[i+1]
			break
		}
	}
	if topologies == nil || topologies.Kind != yaml.SequenceNode {
		return out
	}
	for _, item := range topologies.Content {
		if item.Kind != yaml.MappingNode {
			out = append(out, nil)
			continue
		}
		var order []string
		for i := 0; i+1 < len(item.Content); i += 2 {
			if item.Content[i].Value != "roles" {
				continue
			}
			roles := item.Content[i+1]
			if roles.Kind != yaml.MappingNode {
				continue
			}
			for j := 0; j+1 < len(roles.Content); j += 2 {
				order = append(order, roles.Content[j].Value)
			}
		}
		out = append(out, order)
	}
	return out
}

// ParseStepFile 解析阶段文件。
func ParseStepFile(p string) (*StepFile, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", p, err)
	}
	var sf StepFile
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&sf); err != nil {
		return nil, fmt.Errorf("解析 %s 失败: %w", p, err)
	}
	return &sf, nil
}

// StepFilePath 返回步骤文件的绝对路径。
func StepFilePath(root, rel string) string {
	return filepath.Join(root, filepath.FromSlash(rel))
}
