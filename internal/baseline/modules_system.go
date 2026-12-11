package baseline

import (
	"context"
	"fmt"
	"strconv"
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

	source, priority := contributionIdentity(bc, params)
	values := map[string]string{
		"nofile":         strconv.Itoa(nofile),
		"nproc":          strconv.Itoa(nproc),
		"applyToSystemd": strconv.FormatBool(applyToSystemd),
	}
	if memlock != "" {
		values["memlock"] = memlock
	}

	contributionChanged, err := writeContribution(ctx, bc, ulimitStateDir, source, priority, values,
		legacyUlimitScript(ulimitStateDir, limitsTarget, systemdLimitsTarget))
	if err != nil {
		return Result{}, err
	}
	contribs, err := readContributions(ctx, bc, ulimitStateDir)
	if err != nil {
		return Result{}, err
	}
	if len(contribs) == 0 {
		contribs = []baselineContribution{{Source: source, Priority: priority, Values: values}}
	}
	merged := mergeUlimitContributions(contribs)
	targetChanged, err := writeUlimitTargets(ctx, bc, merged)
	if err != nil {
		return Result{}, err
	}

	return Result{
		Changed: contributionChanged || targetChanged,
		Messages: []string{fmt.Sprintf("nofile=%d nproc=%d memlock=%s source=%s priority=%d",
			merged.nofile, merged.nproc, merged.memlock, source, priority)},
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

// buildSysctlValues 把 profile 与 overrides 合并成键值集合。
//
// overrides 采用「覆盖」语义：profile 中已存在的键替换取值，
// 新键直接加入；最终渲染时统一按字典序输出，保证产物稳定。
func buildSysctlValues(profile string, overrides map[string]string) (map[string]string, error) {
	items, ok := sysctlProfiles[profile]
	if !ok {
		return nil, fmt.Errorf("未知 sysctl profile: %s", profile)
	}

	values := make(map[string]string, len(items)+len(overrides))
	for _, line := range items {
		key, value, ok := splitSysctlLine(line)
		if !ok {
			continue
		}
		values[key] = value
	}
	for key, value := range overrides {
		if strings.TrimSpace(value) == "" {
			continue
		}
		values[key] = strings.TrimSpace(value)
	}
	return values, nil
}

func buildSysctlConf(profile string, overrides map[string]string) (string, error) {
	values, err := buildSysctlValues(profile, overrides)
	if err != nil {
		return "", err
	}
	return renderSysctl(values), nil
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
	file := strParam(params, "file", sysctlTarget)
	overrides := map[string]string{}
	if raw, ok := params["overrides"].(map[string]any); ok {
		for k, v := range raw {
			overrides[k] = fmt.Sprint(v)
		}
	} else if raw, ok := params["overrides"].(map[string]string); ok {
		overrides = raw
	}

	values, err := buildSysctlValues(profile, overrides)
	if err != nil {
		return Result{}, err
	}
	source, priority := contributionIdentity(bc, params)
	contributionChanged, err := writeContribution(ctx, bc, sysctlStateDir, source, priority, values,
		legacySysctlScript(sysctlStateDir, file))
	if err != nil {
		return Result{}, err
	}
	contribs, err := readContributions(ctx, bc, sysctlStateDir)
	if err != nil {
		return Result{}, err
	}
	if len(contribs) == 0 {
		contribs = []baselineContribution{{Source: source, Priority: priority, Values: values}}
	}
	merged, err := mergeSysctlContributions(contribs)
	if err != nil {
		return Result{}, err
	}
	targetChanged, err := writeSysctlTarget(ctx, bc, file, merged)
	if err != nil {
		return Result{}, err
	}

	return Result{
		Changed: contributionChanged || targetChanged,
		Messages: []string{fmt.Sprintf("内核参数 profile=%s source=%s priority=%d",
			profile, source, priority)},
	}, nil
}
