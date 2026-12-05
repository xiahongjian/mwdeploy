package baseline

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

func init() {
	register(&hostsModule{})
	register(&selinuxModule{})
	register(&swapModule{})
	register(&ulimitModule{})
	register(&sysctlModule{})
}

// clusterHostsEntries 从渲染上下文中取出集群节点记录（形如 "10.0.0.11 node-1"）。
func clusterHostsEntries(vars map[string]any) []string {
	if vars == nil {
		return nil
	}
	cluster, ok := vars["cluster"].(map[string]any)
	if !ok {
		return nil
	}
	switch raw := cluster["hostsEntries"].(type) {
	case []string:
		return raw
	case []any:
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// ---- hosts ----

type hostsModule struct{}

func (m *hostsModule) Name() string { return "hosts" }

func (m *hostsModule) Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error) {
	// entries 显式传入时以它为准；否则自动使用集群节点列表（cluster.hostsEntries），
	// 这样插件不需要用模板把数组拼成字符串。extra 用于追加自定义记录。
	entries := strSlice(params, "entries")
	if len(entries) == 0 {
		entries = clusterHostsEntries(bc.Vars)
	}
	entries = append(entries, strSlice(params, "extra")...)
	file := strParam(params, "file", "/etc/hosts")

	var sb strings.Builder
	sb.WriteString("set -e\n")
	sb.WriteString("FILE=" + quote(file) + "\n")
	sb.WriteString("TMP=\"${FILE}.mwdeploy.$$\"\n")
	sb.WriteString("awk -v b='# BEGIN MWDEPLOY MANAGED' -v e='# END MWDEPLOY MANAGED' '\n")
	sb.WriteString("  $0==b {skip=1; next}\n  $0==e {skip=0; next}\n  !skip {print}\n' \"$FILE\" > \"$TMP\"\n")
	sb.WriteString("printf '%s\\n' '# BEGIN MWDEPLOY MANAGED' >> \"$TMP\"\n")
	for _, entry := range entries {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		sb.WriteString("printf '%s\\n' " + quote(entry) + " >> \"$TMP\"\n")
	}
	sb.WriteString("printf '%s\\n' '# END MWDEPLOY MANAGED' >> \"$TMP\"\n")
	// 用 cat 就地覆盖而不是 mv：/etc/hosts 在容器里是 bind mount，
	// 对挂载点执行 mv 会返回 Device or resource busy。
	sb.WriteString("if cmp -s \"$TMP\" \"$FILE\"; then rm -f \"$TMP\"; echo changed=0; else cat \"$TMP\" > \"$FILE\" && rm -f \"$TMP\"; echo changed=1; fi\n")

	res, err := bc.run(ctx, sb.String(), true)
	if err != nil {
		return Result{}, err
	}
	return Result{Changed: changed(res), Messages: []string{fmt.Sprintf("hosts 写入 %d 条记录", len(entries))}}, nil
}

// ---- selinux ----

type selinuxModule struct{}

func (m *selinuxModule) Name() string { return "selinux" }

func (m *selinuxModule) Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error) {
	state := strParam(params, "state", "permissive")
	switch state {
	case "permissive", "disabled", "enforcing":
	default:
		return Result{}, fmt.Errorf("selinux.state 取值非法: %s", state)
	}

	script := fmt.Sprintf(`set +e
if ! command -v getenforce >/dev/null 2>&1; then echo not_applicable; exit 0; fi
CONF=/etc/selinux/config
CUR=$(getenforce 2>/dev/null | tr 'A-Z' 'a-z')
BEFORE=$(grep -E '^SELINUX=' "$CONF" 2>/dev/null)
case %s in
  permissive) setenforce 0 >/dev/null 2>&1; sed -i 's/^SELINUX=.*/SELINUX=permissive/' "$CONF" 2>/dev/null ;;
  enforcing)  setenforce 1 >/dev/null 2>&1; sed -i 's/^SELINUX=.*/SELINUX=enforcing/' "$CONF" 2>/dev/null ;;
  disabled)   sed -i 's/^SELINUX=.*/SELINUX=disabled/' "$CONF" 2>/dev/null ;;
esac
AFTER=$(grep -E '^SELINUX=' "$CONF" 2>/dev/null)
if [ "$BEFORE" = "$AFTER" ] && [ "$CUR" = "%s" ]; then echo changed=0; else echo changed=1; fi
`, quote(state), state)

	res, err := bc.run(ctx, script, true)
	if err != nil {
		return Result{}, err
	}
	if notApplicable(res) {
		return Result{Changed: false, Messages: []string{"系统未启用 SELinux，跳过"}}, nil
	}
	return Result{
		Changed:        changed(res),
		RebootRequired: state == "disabled" && changed(res),
		Messages:       []string{"SELinux 目标状态: " + state},
	}, nil
}

// ---- swap ----

type swapModule struct{}

func (m *swapModule) Name() string { return "swap" }

func (m *swapModule) Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error) {
	enabled := boolParam(params, "enabled", false)
	persist := boolParam(params, "persist", true)

	if enabled {
		script := "set +e\nswapon -a 2>/dev/null\necho changed=1\n"
		res, err := bc.run(ctx, script, true)
		if err != nil {
			return Result{}, err
		}
		return Result{Changed: changed(res), Messages: []string{"已尝试启用 swap"}}, nil
	}

	script := `set +e
COUNT=$(swapon --show=NAME --noheadings 2>/dev/null | grep -c .)
if [ "$COUNT" -eq 0 ]; then echo changed=0; exit 0; fi
swapoff -a >/dev/null 2>&1
`
	if persist {
		script += `sed -ri '/^[^#].*[[:space:]]swap[[:space:]]/s/^/#/' /etc/fstab 2>/dev/null
`
	}
	script += "echo changed=1\n"

	res, err := bc.run(ctx, script, true)
	if err != nil {
		return Result{}, err
	}
	return Result{Changed: changed(res), Messages: []string{"swap 已关闭"}}, nil
}

// ---- ulimit ----

type ulimitModule struct{}

func (m *ulimitModule) Name() string { return "ulimit" }

func (m *ulimitModule) Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error) {
	nofile := intParam(params, "nofile", 65535)
	nproc := intParam(params, "nproc", 65535)
	memlock := strParam(params, "memlock", "")
	applyToSystemd := boolParam(params, "applyToSystemd", true)

	var conf strings.Builder
	conf.WriteString("# managed-by: mwdeploy\n")
	fmt.Fprintf(&conf, "*    soft    nofile    %d\n", nofile)
	fmt.Fprintf(&conf, "*    hard    nofile    %d\n", nofile)
	fmt.Fprintf(&conf, "*    soft    nproc     %d\n", nproc)
	fmt.Fprintf(&conf, "*    hard    nproc     %d\n", nproc)
	if memlock != "" {
		fmt.Fprintf(&conf, "*    soft    memlock   %s\n", memlock)
		fmt.Fprintf(&conf, "*    hard    memlock   %s\n", memlock)
	}

	script := fmt.Sprintf(`set -e
install -d -m 0755 /etc/security/limits.d
TMP=/etc/security/limits.d/99-mwdeploy.conf.tmp
cat > "$TMP" <<'MWDEPLOY_EOF'
%s
MWDEPLOY_EOF
CHANGED=0
if cmp -s "$TMP" /etc/security/limits.d/99-mwdeploy.conf; then rm -f "$TMP"; else mv "$TMP" /etc/security/limits.d/99-mwdeploy.conf; CHANGED=1; fi
`, conf.String())

	if applyToSystemd {
		systemdConf := fmt.Sprintf("# managed-by: mwdeploy\n[Manager]\nDefaultLimitNOFILE=%d:%d\nDefaultLimitNPROC=%d:%d\n",
			nofile, nofile, nproc, nproc)
		script += fmt.Sprintf(`install -d -m 0755 /etc/systemd/system.conf.d
TMP2=/etc/systemd/system.conf.d/99-mwdeploy.conf.tmp
cat > "$TMP2" <<'MWDEPLOY_EOF'
%s
MWDEPLOY_EOF
if cmp -s "$TMP2" /etc/systemd/system.conf.d/99-mwdeploy.conf; then rm -f "$TMP2"; else mv "$TMP2" /etc/systemd/system.conf.d/99-mwdeploy.conf; CHANGED=1; fi
systemctl daemon-reexec >/dev/null 2>&1 || true
`, systemdConf)
	}
	script += "if [ \"$CHANGED\" = \"1\" ]; then echo changed=1; else echo changed=0; fi\n"

	res, err := bc.run(ctx, script, true)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Changed:  changed(res),
		Messages: []string{fmt.Sprintf("nofile=%d nproc=%d", nofile, nproc)},
	}, nil
}

// ---- sysctl ----

type sysctlModule struct{}

func (m *sysctlModule) Name() string { return "sysctl" }

var sysctlProfiles = map[string][]string{
	"common": {
		"fs.file-max = 2097152",
		"net.core.somaxconn = 65535",
		"net.ipv4.tcp_max_syn_backlog = 65535",
		"net.ipv4.tcp_tw_reuse = 1",
		"net.ipv4.ip_local_port_range = 10000 65000",
		"vm.swappiness = 1",
	},
	"redis": {
		"vm.overcommit_memory = 1",
		"net.core.somaxconn = 1024",
		"vm.swappiness = 0",
		"fs.file-max = 2097152",
	},
	"mysql": {
		"vm.swappiness = 1",
		"fs.aio-max-nr = 1048576",
		"net.ipv4.tcp_keepalive_time = 600",
		"net.core.somaxconn = 65535",
	},
	"es": {
		"vm.max_map_count = 262144",
		"vm.swappiness = 1",
		"net.ipv4.tcp_retries2 = 5",
		"fs.file-max = 2097152",
	},
	"rabbitmq": {
		"fs.file-max = 1048576",
		"net.ipv4.tcp_keepalive_time = 300",
		"net.core.somaxconn = 32768",
	},
	"nginx": {
		"net.ipv4.tcp_max_tw_buckets = 262144",
		"net.ipv4.tcp_fin_timeout = 15",
		"net.core.somaxconn = 65535",
		"fs.file-max = 2097152",
	},
}

// buildSysctlConf 把 profile 与 overrides 合并成配置文件内容。
//
// overrides 采用「覆盖」语义：profile 中已存在的键在原位置替换取值，
// 新键按字典序追加，保证同一个键只出现一次且多次执行产物稳定。
func buildSysctlConf(profile string, overrides map[string]string) (string, error) {
	items, ok := sysctlProfiles[profile]
	if !ok {
		return "", fmt.Errorf("未知 sysctl profile: %s", profile)
	}

	order := make([]string, 0, len(items)+len(overrides))
	values := make(map[string]string, len(items)+len(overrides))
	for _, line := range items {
		key, value, ok := splitSysctlLine(line)
		if !ok {
			continue
		}
		if _, exists := values[key]; !exists {
			order = append(order, key)
		}
		values[key] = value
	}

	var extra []string
	for k, v := range overrides {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if _, exists := values[k]; exists {
			values[k] = v
			continue
		}
		extra = append(extra, k)
	}
	sort.Strings(extra)
	for _, k := range extra {
		order = append(order, k)
		values[k] = overrides[k]
	}

	var conf strings.Builder
	conf.WriteString("# managed-by: mwdeploy\n")
	for _, k := range order {
		conf.WriteString(k + " = " + values[k] + "\n")
	}
	return conf.String(), nil
}

func splitSysctlLine(line string) (string, string, bool) {
	idx := strings.Index(line, "=")
	if idx <= 0 {
		return "", "", false
	}
	return strings.TrimSpace(line[:idx]), strings.TrimSpace(line[idx+1:]), true
}

func (m *sysctlModule) Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error) {
	profile := strParam(params, "profile", "common")
	file := strParam(params, "file", "/etc/sysctl.d/99-mwdeploy.conf")
	overrides := map[string]string{}
	if raw, ok := params["overrides"].(map[string]any); ok {
		for k, v := range raw {
			overrides[k] = fmt.Sprint(v)
		}
	} else if raw, ok := params["overrides"].(map[string]string); ok {
		overrides = raw
	}

	confText, err := buildSysctlConf(profile, overrides)
	if err != nil {
		return Result{}, err
	}
	var conf strings.Builder
	conf.WriteString(confText)

	script := fmt.Sprintf(`set -e
TMP=%s.tmp
mkdir -p "$(dirname %s)"
cat > "$TMP" <<'MWDEPLOY_EOF'
%s
MWDEPLOY_EOF
if cmp -s "$TMP" %s; then rm -f "$TMP"; echo changed=0; else mv "$TMP" %s; sysctl --system >/dev/null 2>&1 || sysctl -p %s >/dev/null 2>&1 || true; echo changed=1; fi
`, quote(file), quote(file), conf.String(), quote(file), quote(file), quote(file))

	res, err := bc.run(ctx, script, true)
	if err != nil {
		return Result{}, err
	}
	return Result{Changed: changed(res), Messages: []string{"内核参数 profile=" + profile}}, nil
}
