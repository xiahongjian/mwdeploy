package plugin

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ParamSchema 是插件参数 Schema 的轻量实现，支持平台约定的 JSON Schema 子集。
type ParamSchema struct {
	Raw        map[string]any
	Required   []string
	Properties map[string]*Property
	Order      []string
}

// Property 描述单个参数。
type Property struct {
	Name       string
	Type       string
	Title      string
	Format     string
	Default    any
	Enum       []any
	Minimum    *float64
	Maximum    *float64
	MinLength  *int
	MaxLength  *int
	Pattern    string
	Items      *Property
	UI         map[string]any
	HasDefault bool
}

// ParseParamSchema 解析 params.json。
func ParseParamSchema(data []byte) (*ParamSchema, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("params.json 不是合法 JSON: %w", err)
	}
	s := &ParamSchema{Raw: raw, Properties: map[string]*Property{}}

	if req, ok := raw["required"].([]any); ok {
		for _, r := range req {
			if name, ok := r.(string); ok {
				s.Required = append(s.Required, name)
			}
		}
	}

	props, ok := raw["properties"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("params.json 缺少 properties")
	}
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		rawProp, ok := props[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("参数 %s 定义非法", name)
		}
		p, err := parseProperty(name, rawProp)
		if err != nil {
			return nil, err
		}
		s.Properties[name] = p
		s.Order = append(s.Order, name)
	}
	return s, nil
}

func parseProperty(name string, raw map[string]any) (*Property, error) {
	p := &Property{Name: name, UI: map[string]any{}}
	if v, ok := raw["type"].(string); ok {
		p.Type = v
	}
	if v, ok := raw["title"].(string); ok {
		p.Title = v
	}
	if v, ok := raw["format"].(string); ok {
		p.Format = v
	}
	if v, ok := raw["pattern"].(string); ok {
		if _, err := regexp.Compile(v); err != nil {
			return nil, fmt.Errorf("参数 %s 的 pattern 不是合法正则: %w", name, err)
		}
		p.Pattern = v
	}
	if v, ok := raw["default"]; ok {
		p.Default = v
		p.HasDefault = true
	}
	if v, ok := raw["enum"].([]any); ok {
		p.Enum = v
	}
	if v, ok := toFloat(raw["minimum"]); ok {
		p.Minimum = &v
	}
	if v, ok := toFloat(raw["maximum"]); ok {
		p.Maximum = &v
	}
	if v, ok := toInt(raw["minLength"]); ok {
		p.MinLength = &v
	}
	if v, ok := toInt(raw["maxLength"]); ok {
		p.MaxLength = &v
	}
	if ui, ok := raw["x-ui"].(map[string]any); ok {
		p.UI = ui
	}
	if items, ok := raw["items"].(map[string]any); ok {
		sub, err := parseProperty(name+"[]", items)
		if err == nil {
			p.Items = sub
		}
	}
	return p, nil
}

// SecretFields 返回声明为敏感的字段名。
func (s *ParamSchema) SecretFields() []string {
	var out []string
	for name, p := range s.Properties {
		if p.UI == nil {
			continue
		}
		if v, ok := p.UI["secret"].(bool); ok && v {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// Apply 填充默认值并校验参数，返回清洗后的参数与问题列表。
func (s *ParamSchema) Apply(input map[string]any) (map[string]any, []Issue) {
	out := make(map[string]any, len(input))
	for k, v := range input {
		out[k] = v
	}
	var issues []Issue

	// 先填充默认值并做类型/范围校验，再校验必填：
	// 「required + default」的字段未传时应取默认值，而不是报缺失。
	for name, p := range s.Properties {
		v, exists := out[name]
		// 缺失、null、空白字符串都视为「未填写」：有默认值时回落到默认值，
		// 这样前端把字段清空后提交空串也不会被判定为必填缺失。
		if !exists || v == nil || isBlankString(v) {
			if p.HasDefault {
				if converted, cerr := p.coerce(p.Default); cerr == nil {
					out[name] = converted
				} else {
					out[name] = p.Default
				}
			}
			continue
		}
		converted, err := p.coerce(v)
		if err != nil {
			issues = append(issues, Issue{
				Path:     "params." + name,
				Message:  err.Error(),
				Severity: SeverityError,
			})
			continue
		}
		if err := p.validate(converted); err != nil {
			issues = append(issues, Issue{
				Path:     "params." + name,
				Message:  err.Error(),
				Severity: SeverityError,
			})
			continue
		}
		out[name] = converted
	}

	for _, name := range s.Required {
		v, ok := out[name]
		if !ok || v == nil {
			issues = append(issues, Issue{
				Path:     "params." + name,
				Message:  "该参数为必填项",
				Severity: SeverityError,
			})
			continue
		}
		if sval, isStr := v.(string); isStr && strings.TrimSpace(sval) == "" {
			issues = append(issues, Issue{
				Path:     "params." + name,
				Message:  "该参数为必填项",
				Severity: SeverityError,
			})
		}
	}
	return out, issues
}

// isBlankString 判断是否为空白字符串（前端清空字段时会提交空串）。
func isBlankString(v any) bool {
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) == ""
}

func (p *Property) coerce(v any) (any, error) {
	switch p.Type {
	case "string":
		switch val := v.(type) {
		case string:
			return val, nil
		case json.Number:
			return val.String(), nil
		case float64:
			return strconv.FormatFloat(val, 'f', -1, 64), nil
		case int:
			return strconv.Itoa(val), nil
		default:
			return nil, fmt.Errorf("期望字符串，实际为 %T", v)
		}
	case "integer":
		switch val := v.(type) {
		case int:
			return val, nil
		case int64:
			return int(val), nil
		case float64:
			if val != float64(int(val)) {
				return nil, fmt.Errorf("期望整数，实际为 %v", val)
			}
			return int(val), nil
		case json.Number:
			n, err := val.Int64()
			if err != nil {
				return nil, fmt.Errorf("期望整数，实际为 %v", val)
			}
			return int(n), nil
		case string:
			n, err := strconv.Atoi(strings.TrimSpace(val))
			if err != nil {
				return nil, fmt.Errorf("期望整数，实际为 %q", val)
			}
			return n, nil
		default:
			return nil, fmt.Errorf("期望整数，实际为 %T", v)
		}
	case "number":
		if f, ok := toFloat(v); ok {
			return f, nil
		}
		return nil, fmt.Errorf("期望数字，实际为 %T", v)
	case "boolean":
		switch val := v.(type) {
		case bool:
			return val, nil
		case string:
			b, err := strconv.ParseBool(val)
			if err != nil {
				return nil, fmt.Errorf("期望布尔值，实际为 %q", val)
			}
			return b, nil
		default:
			return nil, fmt.Errorf("期望布尔值，实际为 %T", v)
		}
	case "array":
		list, ok := v.([]any)
		if !ok {
			if strs, ok := v.([]string); ok {
				list = make([]any, len(strs))
				for i, s := range strs {
					list[i] = s
				}
			} else {
				return nil, fmt.Errorf("期望数组，实际为 %T", v)
			}
		}
		if p.Items != nil {
			for i, item := range list {
				cv, err := p.Items.coerce(item)
				if err != nil {
					return nil, fmt.Errorf("第 %d 项非法: %w", i+1, err)
				}
				list[i] = cv
			}
		}
		return list, nil
	default:
		return v, nil
	}
}

func (p *Property) validate(v any) error {
	if len(p.Enum) > 0 {
		found := false
		for _, e := range p.Enum {
			if fmt.Sprint(e) == fmt.Sprint(v) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("必须是以下值之一: %v", p.Enum)
		}
	}
	switch val := v.(type) {
	case string:
		if p.MinLength != nil && len([]rune(val)) < *p.MinLength {
			return fmt.Errorf("长度不得少于 %d", *p.MinLength)
		}
		if p.MaxLength != nil && len([]rune(val)) > *p.MaxLength {
			return fmt.Errorf("长度不得超过 %d", *p.MaxLength)
		}
		if p.Pattern != "" {
			re := regexp.MustCompile(p.Pattern)
			if !re.MatchString(val) {
				return fmt.Errorf("格式不符合要求（%s）", p.Pattern)
			}
		}
	case int:
		if p.Minimum != nil && float64(val) < *p.Minimum {
			return fmt.Errorf("不得小于 %v", *p.Minimum)
		}
		if p.Maximum != nil && float64(val) > *p.Maximum {
			return fmt.Errorf("不得大于 %v", *p.Maximum)
		}
	case float64:
		if p.Minimum != nil && val < *p.Minimum {
			return fmt.Errorf("不得小于 %v", *p.Minimum)
		}
		if p.Maximum != nil && val > *p.Maximum {
			return fmt.Errorf("不得大于 %v", *p.Maximum)
		}
	}
	return nil
}

func toFloat(v any) (float64, bool) {
	switch val := v.(type) {
	case float64:
		return val, true
	case int:
		return float64(val), true
	case int64:
		return float64(val), true
	case json.Number:
		f, err := val.Float64()
		return f, err == nil
	}
	return 0, false
}

func toInt(v any) (int, bool) {
	f, ok := toFloat(v)
	if !ok {
		return 0, false
	}
	return int(f), true
}
