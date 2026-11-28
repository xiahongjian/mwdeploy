package template

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
)

// customFuncs 返回依赖渲染上下文的模板函数。
func customFuncs(vars map[string]any) template.FuncMap {
	return template.FuncMap{
		"quote":  shellQuote,
		"dquote": func(s string) string { return strconv.Quote(s) },
		"ipAt": func(i int) (string, error) {
			node, err := nodeAt(vars, i)
			if err != nil {
				return "", err
			}
			return fmt.Sprint(node["ip"]), nil
		},
		"roleOf": func(i int) (string, error) {
			node, err := nodeAt(vars, i)
			if err != nil {
				return "", err
			}
			return fmt.Sprint(node["role"]), nil
		},
		"cidr": cidrOf,
		"toJson": func(v any) (string, error) {
			data, err := json.Marshal(v)
			if err != nil {
				return "", err
			}
			return string(data), nil
		},
		"toYaml": func(v any) (string, error) {
			data, err := yaml.Marshal(v)
			if err != nil {
				return "", err
			}
			return string(data), nil
		},
	}
}

func nodeAt(vars map[string]any, i int) (map[string]any, error) {
	raw, ok := vars["nodes"]
	if !ok {
		return nil, fmt.Errorf("渲染上下文缺少 nodes")
	}
	switch list := raw.(type) {
	case []map[string]any:
		if i < 0 || i >= len(list) {
			return nil, fmt.Errorf("节点下标越界: %d（共 %d 个节点）", i, len(list))
		}
		return list[i], nil
	case []any:
		if i < 0 || i >= len(list) {
			return nil, fmt.Errorf("节点下标越界: %d（共 %d 个节点）", i, len(list))
		}
		if node, ok := list[i].(map[string]any); ok {
			return node, nil
		}
		return nil, fmt.Errorf("节点 %d 类型非法", i)
	default:
		return nil, fmt.Errorf("nodes 类型非法")
	}
}

func cidrOf(value string) (string, error) {
	if strings.Contains(value, "/") {
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			return "", fmt.Errorf("CIDR 格式非法: %s", value)
		}
		return network.String(), nil
	}
	ip := net.ParseIP(value)
	if ip == nil {
		return "", fmt.Errorf("IP 地址非法: %s", value)
	}
	if v4 := ip.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.0/24", v4[0], v4[1], v4[2]), nil
	}
	return "", fmt.Errorf("暂不支持 IPv6 网段推导")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
