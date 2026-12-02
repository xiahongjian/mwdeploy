// Package baseline 实现可复用的系统基线模块。
package baseline

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/executor"
)

// Context 是模块执行上下文。
type Context struct {
	Exec   executor.Executor
	NodeIP string
	// Vars 是当前渲染上下文（params/cluster/node/facts 等），
	// 供模块读取结构化数据（如集群节点列表），避免模板把数组压成字符串。
	Vars map[string]any
	Log  func(level, format string, args ...any)
}

// Result 是模块执行结果。
type Result struct {
	Changed        bool
	RebootRequired bool
	Messages       []string
}

// Module 是基线模块接口。
type Module interface {
	Name() string
	Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error)
}

var modules = map[string]Module{}

func register(m Module) { modules[m.Name()] = m }

// Get 按名称获取模块。
func Get(name string) (Module, bool) {
	m, ok := modules[name]
	return m, ok
}

// Names 返回全部模块名。
func Names() []string {
	out := make([]string, 0, len(modules))
	for name := range modules {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (bc *Context) run(ctx context.Context, script string, sudo bool) (executor.Result, error) {
	res, err := bc.Exec.Run(ctx, executor.Command{
		Cmd:     script,
		Sudo:    sudo,
		Timeout: 5 * time.Minute,
	})
	if err != nil {
		return res, err
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		if len(msg) > 400 {
			msg = msg[:400]
		}
		return res, fmt.Errorf("基线命令退出码 %d: %s", res.ExitCode, msg)
	}
	return res, nil
}

func changed(res executor.Result) bool {
	return strings.Contains(res.Stdout, "changed=1")
}

func notApplicable(res executor.Result) bool {
	return strings.Contains(res.Stdout, "not_applicable")
}

// ---- 参数读取辅助 ----

func strParam(params map[string]any, key, def string) string {
	v, ok := params[key]
	if !ok || v == nil {
		return def
	}
	switch val := v.(type) {
	case string:
		if strings.TrimSpace(val) == "" {
			return def
		}
		return val
	case fmt.Stringer:
		return val.String()
	default:
		return fmt.Sprint(v)
	}
}

func intParam(params map[string]any, key string, def int) int {
	v, ok := params[key]
	if !ok || v == nil {
		return def
	}
	switch val := v.(type) {
	case int:
		return val
	case int64:
		return int(val)
	case float64:
		return int(val)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(val)); err == nil {
			return n
		}
	}
	return def
}

func boolParam(params map[string]any, key string, def bool) bool {
	v, ok := params[key]
	if !ok || v == nil {
		return def
	}
	switch val := v.(type) {
	case bool:
		return val
	case string:
		b, err := strconv.ParseBool(val)
		if err == nil {
			return b
		}
	}
	return def
}

func strSlice(params map[string]any, key string) []string {
	v, ok := params[key]
	if !ok || v == nil {
		return nil
	}
	switch val := v.(type) {
	case []string:
		return val
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			out = append(out, fmt.Sprint(item))
		}
		return out
	case string:
		// 兼容逗号分隔与多行文本（textarea 输入）
		var out []string
		for _, part := range strings.FieldsFunc(val, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r'
		}) {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
		return out
	default:
		return nil
	}
}

func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
