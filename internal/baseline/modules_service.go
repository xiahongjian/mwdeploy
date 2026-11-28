package baseline

import (
	"context"
	"fmt"
	"strings"
)

func init() {
	register(&firewalldModule{})
	register(&chronyModule{})
	register(&timezoneModule{})
	register(&thpModule{})
}

// ---- firewalld ----

type firewalldModule struct{}

func (m *firewalldModule) Name() string { return "firewalld" }

func (m *firewalldModule) Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error) {
	state := strParam(params, "state", "open-ports")
	switch state {
	case "keep":
		return Result{Changed: false, Messages: []string{"保持防火墙现状"}}, nil
	case "stopped":
		script := `set +e
systemctl disable --now firewalld >/dev/null 2>&1
if command -v ufw >/dev/null 2>&1; then ufw disable >/dev/null 2>&1; fi
echo changed=1
`
		res, err := bc.run(ctx, script, true)
		if err != nil {
			return Result{}, err
		}
		return Result{Changed: changed(res), Messages: []string{"防火墙已关闭"}}, nil
	case "open-ports":
		ports := strSlice(params, "ports")
		if len(ports) == 0 {
			return Result{Changed: false, Messages: []string{"未声明需要放行的端口"}}, nil
		}
		var sb strings.Builder
		sb.WriteString("set +e\nif command -v firewall-cmd >/dev/null 2>&1 && systemctl is-active --quiet firewalld 2>/dev/null; then\n")
		for _, p := range ports {
			sb.WriteString("  firewall-cmd --permanent --add-port=" + quote(p) + " >/dev/null 2>&1\n")
		}
		sb.WriteString("  firewall-cmd --reload >/dev/null 2>&1\n  echo changed=1\n  exit 0\nfi\n")
		sb.WriteString("if command -v ufw >/dev/null 2>&1; then\n")
		for _, p := range ports {
			sb.WriteString("  ufw allow " + quote(p) + " >/dev/null 2>&1\n")
		}
		sb.WriteString("  echo changed=1\n  exit 0\nfi\n")
		sb.WriteString("echo not_applicable\necho changed=0\n")

		res, err := bc.run(ctx, sb.String(), true)
		if err != nil {
			return Result{}, err
		}
		if notApplicable(res) {
			return Result{Changed: false, Messages: []string{"未检测到 firewalld/ufw，跳过端口放行"}}, nil
		}
		return Result{Changed: changed(res), Messages: []string{"已放行端口: " + strings.Join(ports, ",")}}, nil
	default:
		return Result{}, fmt.Errorf("firewalld.state 取值非法: %s", state)
	}
}

// ---- chrony ----

type chronyModule struct{}

func (m *chronyModule) Name() string { return "chrony" }

func (m *chronyModule) Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error) {
	ensure := boolParam(params, "ensureSynced", true)
	servers := strSlice(params, "servers")

	script := `set +e
if command -v systemctl >/dev/null 2>&1; then
  systemctl enable --now chronyd >/dev/null 2>&1 || systemctl enable --now chrony >/dev/null 2>&1
fi
`
	if len(servers) > 0 {
		script += "CONF=/etc/chrony.conf\n[ -f /etc/chrony/chrony.conf ] && CONF=/etc/chrony/chrony.conf\n"
		script += "if [ -f \"$CONF\" ]; then\n  sed -i '/^server .*iburst/d' \"$CONF\" 2>/dev/null\n"
		for _, s := range servers {
			script += "  echo " + quote("server "+s+" iburst") + " >> \"$CONF\"\n"
		}
		script += "  systemctl restart chronyd >/dev/null 2>&1 || systemctl restart chrony >/dev/null 2>&1\nfi\n"
	}
	if ensure {
		script += "if command -v chronyc >/dev/null 2>&1; then chronyc waitsync 15 0.5 >/dev/null 2>&1; fi\n"
	}
	script += "echo changed=1\n"

	res, err := bc.run(ctx, script, true)
	if err != nil {
		return Result{}, err
	}
	return Result{Changed: changed(res), Messages: []string{"时间同步已配置"}}, nil
}

// ---- timezone ----

type timezoneModule struct{}

func (m *timezoneModule) Name() string { return "timezone" }

func (m *timezoneModule) Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error) {
	name := strParam(params, "name", "Asia/Shanghai")
	script := fmt.Sprintf(`set +e
if command -v timedatectl >/dev/null 2>&1; then
  timedatectl set-timezone %s >/dev/null 2>&1
else
  ln -sf /usr/share/zoneinfo/%s /etc/localtime
  echo %s > /etc/timezone
fi
CUR=$(timedatectl show -p Timezone --value 2>/dev/null || cat /etc/timezone 2>/dev/null)
if [ "$CUR" = %s ]; then echo changed=0; else echo changed=1; fi
`, quote(name), name, name, quote(name))

	res, err := bc.run(ctx, script, true)
	if err != nil {
		return Result{}, err
	}
	return Result{Changed: changed(res), Messages: []string{"时区: " + name}}, nil
}

// ---- thp ----

type thpModule struct{}

func (m *thpModule) Name() string { return "thp" }

func (m *thpModule) Apply(ctx context.Context, bc *Context, params map[string]any) (Result, error) {
	state := strParam(params, "state", "never")
	switch state {
	case "never", "madvise", "always":
	default:
		return Result{}, fmt.Errorf("thp.state 取值非法: %s", state)
	}
	persist := boolParam(params, "persist", true)

	script := fmt.Sprintf(`set +e
if [ -f /sys/kernel/mm/transparent_hugepage/enabled ]; then
  echo %s > /sys/kernel/mm/transparent_hugepage/enabled 2>/dev/null
  echo %s > /sys/kernel/mm/transparent_hugepage/defrag 2>/dev/null
fi
`, state, state)

	if persist {
		script += fmt.Sprintf(`mkdir -p /etc/systemd/system
cat > /etc/systemd/system/disable-thp.service <<'MWDEPLOY_EOF'
[Unit]
Description=Set Transparent Huge Pages to %s (managed by mwdeploy)
After=sysinit.target local-fs.target

[Service]
Type=oneshot
ExecStart=/bin/sh -c "echo %s > /sys/kernel/mm/transparent_hugepage/enabled; echo %s > /sys/kernel/mm/transparent_hugepage/defrag"

[Install]
WantedBy=basic.target
MWDEPLOY_EOF
systemctl daemon-reload >/dev/null 2>&1
systemctl enable --now disable-thp >/dev/null 2>&1
`, state, state, state)
	}
	script += "echo changed=1\n"

	res, err := bc.run(ctx, script, true)
	if err != nil {
		return Result{}, err
	}
	return Result{Changed: changed(res), Messages: []string{"透明大页: " + state}}, nil
}
