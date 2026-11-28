// Package exprx 封装条件表达式求值。
package exprx

import (
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"
)

var nullRe = regexp.MustCompile(`\bnull\b`)

// Engine 编译并执行表达式，编译结果带缓存。
type Engine struct {
	mu    sync.RWMutex
	cache map[string]*vm.Program
}

// New 创建表达式引擎。
func New() *Engine {
	return &Engine{cache: map[string]*vm.Program{}}
}

// Normalize 把平台表达式语法转换为 expr 语法。
func Normalize(code string) string {
	code = strings.ReplaceAll(code, "=~", "matches")
	code = nullRe.ReplaceAllString(code, "nil")
	return code
}

// Eval 求值并返回结果。
func (e *Engine) Eval(code string, env map[string]any) (any, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return true, nil
	}
	normalized := Normalize(code)

	program, err := e.compile(normalized)
	if err != nil {
		return nil, err
	}
	out, err := expr.Run(program, env)
	if err != nil {
		return nil, fmt.Errorf("表达式求值失败（%s）: %w", code, err)
	}
	return out, nil
}

// EvalBool 求值并要求结果为布尔。
func (e *Engine) EvalBool(code string, env map[string]any) (bool, error) {
	out, err := e.Eval(code, env)
	if err != nil {
		return false, err
	}
	if out == nil {
		return false, nil
	}
	b, ok := out.(bool)
	if !ok {
		return false, fmt.Errorf("表达式 %q 的结果不是布尔值: %T", code, out)
	}
	return b, nil
}

func (e *Engine) compile(code string) (*vm.Program, error) {
	e.mu.RLock()
	if p, ok := e.cache[code]; ok {
		e.mu.RUnlock()
		return p, nil
	}
	e.mu.RUnlock()

	program, err := expr.Compile(code, expr.AllowUndefinedVariables())
	if err != nil {
		return nil, fmt.Errorf("表达式语法错误（%s）: %w", code, err)
	}
	e.mu.Lock()
	e.cache[code] = program
	e.mu.Unlock()
	return program, nil
}
