// Package template 渲染插件提供的配置模板。
package template

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"

	"github.com/Masterminds/sprig/v3"
)

// Renderer 是插件模板渲染器。
type Renderer struct{}

// New 创建渲染器。
func New() *Renderer { return &Renderer{} }

// Render 使用 vars 渲染模板文本。
func (r *Renderer) Render(text string, vars map[string]any) (out string, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("模板渲染发生异常: %v", rec)
		}
	}()

	funcs := sprig.TxtFuncMap()
	// 移除可能触碰平台运行环境的函数
	for _, name := range []string{"env", "expandenv", "getHostByName"} {
		delete(funcs, name)
	}
	for k, v := range customFuncs(vars) {
		funcs[k] = v
	}

	t, perr := template.New("plugin").Funcs(funcs).Option("missingkey=error").Parse(text)
	if perr != nil {
		return "", fmt.Errorf("模板语法错误: %w", perr)
	}

	var buf bytes.Buffer
	if eerr := t.Execute(&buf, vars); eerr != nil {
		return "", fmt.Errorf("模板渲染失败: %w", eerr)
	}
	out = buf.String()
	if strings.Contains(out, "{{") {
		return "", fmt.Errorf("模板渲染后仍包含未解析的表达式，请检查变量名是否正确")
	}
	return out, nil
}

// Validate 只校验模板语法（不执行渲染）。
// 需要注册与 Render 一致的函数集合，否则 Parse 会因「函数未定义」误报。
func (r *Renderer) Validate(text string) error {
	funcs := sprig.TxtFuncMap()
	for _, name := range []string{"env", "expandenv", "getHostByName"} {
		delete(funcs, name)
	}
	for k, v := range customFuncs(nil) {
		funcs[k] = v
	}
	_, err := template.New("plugin").Funcs(funcs).Parse(text)
	if err != nil {
		return fmt.Errorf("模板语法错误: %w", err)
	}
	return nil
}
