package baseline

import (
	"context"
	"fmt"
	"strings"
)

func init() {
	register(&usersModule{})
}

type dirSpec struct {
	Path  string
	Owner string
	Group string
	Mode  string
}

type usersModule struct{}

func (m *usersModule) Name() string { return "users" }

func (m *usersModule) Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error) {
	user := strParam(params, "user", "")
	if user == "" {
		return Result{}, fmt.Errorf("users.user 不能为空")
	}
	group := strParam(params, "group", user)
	shell := strParam(params, "shell", "/sbin/nologin")
	home := strParam(params, "home", "/var/lib/"+user)
	system := boolParam(params, "system", true)
	dirs := parseDirs(params["dirs"])

	var sb strings.Builder
	sb.WriteString("set -e\n")
	sb.WriteString("getent group " + quote(group) + " >/dev/null 2>&1 || groupadd " + ternary(system, "-r ", "") + quote(group) + "\n")
	sb.WriteString("if ! id -u " + quote(user) + " >/dev/null 2>&1; then\n")
	sb.WriteString("  useradd " + ternary(system, "-r ", "") + "-g " + quote(group) + " -s " + quote(shell) + " -d " + quote(home) + " " + quote(user) + "\n")
	sb.WriteString("fi\n")
	for _, d := range dirs {
		owner := d.Owner
		grp := d.Group
		if owner == "" {
			owner = user
		}
		if grp == "" {
			grp = group
		}
		if strings.Contains(owner, ":") {
			parts := strings.SplitN(owner, ":", 2)
			owner, grp = parts[0], parts[1]
		}
		mode := d.Mode
		if mode == "" {
			mode = "0750"
		}
		sb.WriteString("install -d -o " + quote(owner) + " -g " + quote(grp) + " -m " + mode + " " + quote(d.Path) + "\n")
	}
	sb.WriteString("echo changed=1\n")

	res, err := bc.run(ctx, sb.String(), true)
	if err != nil {
		return Result{}, err
	}
	return Result{Changed: changed(res), Messages: []string{fmt.Sprintf("用户 %s，目录 %d 个", user, len(dirs))}}, nil
}

func parseDirs(raw any) []dirSpec {
	list, ok := raw.([]any)
	if !ok {
		if list2, ok := raw.([]dirSpec); ok {
			return list2
		}
		return nil
	}
	out := make([]dirSpec, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		d := dirSpec{
			Path:  fmt.Sprint(m["path"]),
			Owner: fmt.Sprint(m["owner"]),
			Mode:  fmt.Sprint(m["mode"]),
		}
		if d.Owner == "<nil>" {
			d.Owner = ""
		}
		if d.Mode == "<nil>" {
			d.Mode = ""
		}
		if d.Path == "" || d.Path == "<nil>" {
			continue
		}
		out = append(out, d)
	}
	return out
}

func ternary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}
