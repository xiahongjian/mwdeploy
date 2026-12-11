package baseline

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const (
	baselineStateRoot = "/var/lib/mwdeploy/baseline"
	sysctlStateDir    = baselineStateRoot + "/sysctl"
	ulimitStateDir    = baselineStateRoot + "/ulimit"

	sysctlTarget        = "/etc/sysctl.d/99-mwdeploy.conf"
	limitsTarget        = "/etc/security/limits.d/99-mwdeploy.conf"
	systemdLimitsTarget = "/etc/systemd/system.conf.d/99-mwdeploy.conf"

	legacyPriority = 50
)

// baselineContribution 是某个插件实例对主机基线的贡献。
type baselineContribution struct {
	Source   string
	Priority int
	Values   map[string]string
}

func contributionIdentity(bc *Context, params map[string]any) (string, int) {
	source := strings.TrimSpace(strParam(params, "source", ""))
	name := pluginName(bc)
	if source == "" {
		id := clusterID(bc)
		if name == "" {
			name = "default"
		}
		source = name + "-" + id
	}
	source = sanitizeSource(source)
	if source == "legacy" {
		source = "plugin-legacy"
	}

	priority := intParam(params, "priority", 0)
	if priority <= 0 {
		if name == "os-baseline" {
			priority = 100
		} else {
			priority = 10
		}
	}
	return source, priority
}

func pluginName(bc *Context) string {
	if bc == nil || bc.Vars == nil {
		return ""
	}
	plugin, ok := bc.Vars["plugin"].(map[string]any)
	if !ok {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(plugin["name"]))
}

func clusterID(bc *Context) string {
	if bc == nil || bc.Vars == nil {
		return "0"
	}
	cluster, ok := bc.Vars["cluster"].(map[string]any)
	if !ok {
		return "0"
	}
	id := strings.TrimSpace(fmt.Sprint(cluster["id"]))
	if id == "" || id == "<nil>" {
		return "0"
	}
	return id
}

func sanitizeSource(source string) string {
	var b strings.Builder
	for _, r := range source {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), ".-_")
	if out == "" {
		return "default"
	}
	if len(out) > 80 {
		out = out[:80]
	}
	return out
}

func renderContribution(source string, priority int, values map[string]string) string {
	var b strings.Builder
	b.WriteString("# source: " + source + "\n")
	b.WriteString("# priority: " + strconv.Itoa(priority) + "\n")
	for _, key := range sortedKeys(values) {
		value := strings.TrimSpace(values[key])
		if value == "" {
			continue
		}
		b.WriteString(key + "=" + value + "\n")
	}
	return b.String()
}

func writeContribution(ctx context.Context, bc *Context, dir, source string, priority int,
	values map[string]string, legacyScript string) (bool, error) {
	content := renderContribution(source, priority, values)
	script := fmt.Sprintf(`set -e
DIR=%s
DEST="$DIR"/%s.conf
install -d -m 0750 "$DIR"
%s
TMP="${DEST}.tmp.$$"
cat > "$TMP" <<'MWDEPLOY_EOF'
%s
MWDEPLOY_EOF
if [ -f "$DEST" ] && cmp -s "$TMP" "$DEST"; then
  rm -f "$TMP"
  echo changed=0
else
  mv "$TMP" "$DEST"
  echo changed=1
fi
`, quote(dir), quote(source), legacyScript, content)

	res, err := bc.run(ctx, script, true)
	if err != nil {
		return false, err
	}
	return changed(res), nil
}

func readContributions(ctx context.Context, bc *Context, dir string) ([]baselineContribution, error) {
	script := fmt.Sprintf(`set -e
DIR=%s
for f in "$DIR"/*.conf; do
  [ -f "$f" ] || continue
  echo "@@FILE $f"
  cat "$f"
done
`, quote(dir))
	res, err := bc.run(ctx, script, true)
	if err != nil {
		return nil, err
	}
	return parseContributions(res.Stdout), nil
}

func parseContributions(output string) []baselineContribution {
	var out []baselineContribution
	var current *baselineContribution

	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "@@FILE ") {
			if current != nil {
				out = append(out, *current)
			}
			current = &baselineContribution{Priority: 10, Values: map[string]string{}}
			continue
		}
		if current == nil || line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "# source: "):
			current.Source = strings.TrimSpace(strings.TrimPrefix(line, "# source: "))
			continue
		case strings.HasPrefix(line, "# priority: "):
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "# priority: "))); err == nil {
				current.Priority = n
			}
			continue
		case strings.HasPrefix(line, "#"):
			continue
		}
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		value := strings.TrimSpace(line[idx+1:])
		if key != "" && value != "" {
			current.Values[key] = value
		}
	}
	if current != nil {
		out = append(out, *current)
	}
	return out
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

var numericSysctlKeys = map[string]bool{
	"fs.aio-max-nr":                true,
	"fs.file-max":                  true,
	"net.core.somaxconn":           true,
	"net.ipv4.tcp_max_syn_backlog": true,
	"net.ipv4.tcp_max_tw_buckets":  true,
	"vm.max_map_count":             true,
}

type sysctlChoice struct {
	value    string
	source   string
	priority int
}

func mergeSysctlContributions(contribs []baselineContribution) (map[string]string, error) {
	chosen := map[string]sysctlChoice{}
	for _, contribution := range contribs {
		for key, raw := range contribution.Values {
			value := strings.TrimSpace(raw)
			if value == "" {
				continue
			}
			old, exists := chosen[key]
			if !exists || contribution.Priority > old.priority {
				chosen[key] = sysctlChoice{value: value, source: contribution.Source, priority: contribution.Priority}
				continue
			}
			if contribution.Priority < old.priority || old.value == value {
				continue
			}
			if numericSysctlKeys[key] {
				oldNum, oldErr := strconv.ParseInt(old.value, 10, 64)
				newNum, newErr := strconv.ParseInt(value, 10, 64)
				if oldErr == nil && newErr == nil {
					if newNum > oldNum {
						chosen[key] = sysctlChoice{value: value, source: contribution.Source, priority: contribution.Priority}
					}
					continue
				}
			}
			return nil, fmt.Errorf(
				"sysctl 配置冲突: %s 由 %s(优先级 %d) 设为 %q，又由 %s(优先级 %d) 设为 %q；请通过 os-baseline 显式覆盖或统一参数",
				key, old.source, old.priority, old.value, contribution.Source, contribution.Priority, value,
			)
		}
	}

	out := make(map[string]string, len(chosen))
	for key, item := range chosen {
		out[key] = item.value
	}
	return out, nil
}

func renderSysctl(values map[string]string) string {
	var b strings.Builder
	b.WriteString("# managed-by: mwdeploy\n")
	b.WriteString("# generated from baseline contributions; do not edit\n")
	for _, key := range sortedKeys(values) {
		b.WriteString(key + " = " + values[key] + "\n")
	}
	return b.String()
}

func writeSysctlTarget(ctx context.Context, bc *Context, file string, values map[string]string) (bool, error) {
	content := renderSysctl(values)
	script := fmt.Sprintf(`set -e
TARGET=%s
TMP="${TARGET}.tmp.$$"
mkdir -p "$(dirname "$TARGET")"
cat > "$TMP" <<'MWDEPLOY_EOF'
%s
MWDEPLOY_EOF
if [ -f "$TARGET" ] && cmp -s "$TMP" "$TARGET"; then
  rm -f "$TMP"
  echo changed=0
else
  mv "$TMP" "$TARGET"
  sysctl --system >/dev/null 2>&1 || sysctl -p "$TARGET" >/dev/null 2>&1 || true
  echo changed=1
fi
`, quote(file), content)

	res, err := bc.run(ctx, script, true)
	if err != nil {
		return false, err
	}
	return changed(res), nil
}

func legacySysctlScript(dir, target string) string {
	return fmt.Sprintf(`if ! ls %s/*.conf >/dev/null 2>&1; then
  if [ -f %s ]; then
    TMPL=%s/legacy.conf.tmp.$$
    {
      echo "# source: legacy"
      echo "# priority: %d"
      grep -E '^[[:space:]]*[^#[:space:]].*=' %s || true
    } > "$TMPL"
    mv "$TMPL" %s/legacy.conf
  fi
fi
`, quote(dir), quote(target), quote(dir), legacyPriority, quote(target), quote(dir))
}

// ---- ulimit ----

type ulimitValues struct {
	nofile         int
	nproc          int
	memlock        string
	applyToSystemd bool
}

func mergeUlimitContributions(contribs []baselineContribution) ulimitValues {
	var merged ulimitValues
	for _, contribution := range contribs {
		nofile, _ := strconv.Atoi(strings.TrimSpace(contribution.Values["nofile"]))
		nproc, _ := strconv.Atoi(strings.TrimSpace(contribution.Values["nproc"]))
		if nofile > merged.nofile {
			merged.nofile = nofile
		}
		if nproc > merged.nproc {
			merged.nproc = nproc
		}
		memlock := strings.TrimSpace(contribution.Values["memlock"])
		if memlock != "" {
			merged.memlock = strongerMemlock(merged.memlock, memlock)
		}
		if strings.EqualFold(strings.TrimSpace(contribution.Values["applyToSystemd"]), "true") {
			merged.applyToSystemd = true
		}
	}
	return merged
}

func strongerMemlock(current, next string) string {
	if current == "unlimited" || next == "unlimited" {
		return "unlimited"
	}
	currentNum, currentErr := strconv.ParseInt(current, 10, 64)
	nextNum, nextErr := strconv.ParseInt(next, 10, 64)
	if currentErr == nil && nextErr == nil {
		if nextNum > currentNum {
			return next
		}
		return current
	}
	if current == "" {
		return next
	}
	return current
}

func renderLimits(values ulimitValues) string {
	var b strings.Builder
	b.WriteString("# managed-by: mwdeploy\n")
	b.WriteString("# generated from baseline contributions; do not edit\n")
	fmt.Fprintf(&b, "*    soft    nofile    %d\n", values.nofile)
	fmt.Fprintf(&b, "*    hard    nofile    %d\n", values.nofile)
	fmt.Fprintf(&b, "*    soft    nproc     %d\n", values.nproc)
	fmt.Fprintf(&b, "*    hard    nproc     %d\n", values.nproc)
	if values.memlock != "" {
		fmt.Fprintf(&b, "*    soft    memlock   %s\n", values.memlock)
		fmt.Fprintf(&b, "*    hard    memlock   %s\n", values.memlock)
	}
	return b.String()
}

func writeUlimitTargets(ctx context.Context, bc *Context, values ulimitValues) (bool, error) {
	limits := renderLimits(values)
	apply := "0"
	if values.applyToSystemd {
		apply = "1"
	}
	script := fmt.Sprintf(`set -e
LIMITS=%s
SYSTEMD=%s
APPLY=%s
install -d -m 0755 /etc/security/limits.d
TMP="${LIMITS}.tmp.$$"
cat > "$TMP" <<'MWDEPLOY_EOF'
%s
MWDEPLOY_EOF
CHANGED=0
if [ -f "$LIMITS" ] && cmp -s "$TMP" "$LIMITS"; then
  rm -f "$TMP"
else
  mv "$TMP" "$LIMITS"
  CHANGED=1
fi
if [ "$APPLY" = "1" ]; then
  install -d -m 0755 /etc/systemd/system.conf.d
  TMP2="${SYSTEMD}.tmp.$$"
  cat > "$TMP2" <<'MWDEPLOY_EOF'
# managed-by: mwdeploy
[Manager]
DefaultLimitNOFILE=%d:%d
DefaultLimitNPROC=%d:%d
MWDEPLOY_EOF
  if [ -f "$SYSTEMD" ] && cmp -s "$TMP2" "$SYSTEMD"; then
    rm -f "$TMP2"
  else
    mv "$TMP2" "$SYSTEMD"
    CHANGED=1
  fi
else
  if [ -f "$SYSTEMD" ]; then
    rm -f "$SYSTEMD"
    CHANGED=1
  fi
fi
if [ "$CHANGED" = "1" ]; then
  if [ "$APPLY" = "1" ]; then
    systemctl daemon-reexec >/dev/null 2>&1 || true
  fi
  echo changed=1
else
  echo changed=0
fi
`, quote(limitsTarget), quote(systemdLimitsTarget), apply, limits, values.nofile, values.nofile, values.nproc, values.nproc)

	res, err := bc.run(ctx, script, true)
	if err != nil {
		return false, err
	}
	return changed(res), nil
}

func legacyUlimitScript(dir, limits, systemd string) string {
	return fmt.Sprintf(`if ! ls %s/*.conf >/dev/null 2>&1; then
  if [ -f %s ]; then
    TMPL=%s/legacy.conf.tmp.$$
    {
      echo "# source: legacy"
      echo "# priority: %d"
      awk '
        $1=="*" && $2=="soft" && $3=="nofile"  {nofile=$4}
        $1=="*" && $2=="soft" && $3=="nproc"   {nproc=$4}
        $1=="*" && $2=="soft" && $3=="memlock" {memlock=$4}
        END {
          if (nofile!="") print "nofile=" nofile
          if (nproc!="")  print "nproc=" nproc
          if (memlock!="") print "memlock=" memlock
        }
      ' %s
      if [ -f %s ]; then echo "applyToSystemd=true"; else echo "applyToSystemd=false"; fi
    } > "$TMPL"
    mv "$TMPL" %s/legacy.conf
  fi
fi
`, quote(dir), quote(limits), quote(dir), legacyPriority, quote(limits), quote(systemd), quote(dir))
}
