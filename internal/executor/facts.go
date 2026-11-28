package executor

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// OSInfo 描述目标机操作系统。
type OSInfo struct {
	Family     string   `json:"family"`
	ID         string   `json:"id"`
	VersionID  string   `json:"versionId"`
	PrettyName string   `json:"prettyName"`
	IDLike     []string `json:"idLike,omitempty"`
}

// ULimits 描述当前会话的资源限制。
type ULimits struct {
	Nofile int `json:"nofile"`
	Nproc  int `json:"nproc"`
}

// UsedPort 描述一个已监听端口。
type UsedPort struct {
	Proto   string `json:"proto"`
	Port    int    `json:"port"`
	Process string `json:"process,omitempty"`
}

// Facts 是目标主机的体检结果。
type Facts struct {
	OS           OSInfo         `json:"os"`
	Kernel       string         `json:"kernel"`
	Arch         string         `json:"arch"`
	Hostname     string         `json:"hostname"`
	CPUCores     int            `json:"cpuCores"`
	MemTotalMB   int            `json:"memTotalMB"`
	DiskAvailGB  map[string]int `json:"diskAvailGB"`
	SELinux      string         `json:"selinux"`
	SwapEnabled  bool           `json:"swapEnabled"`
	ULimits      ULimits        `json:"ulimits"`
	Timezone     string         `json:"timezone"`
	TimeSynced   bool           `json:"timeSynced"`
	InitSystem   string         `json:"initSystem"`
	PkgManager   string         `json:"pkgManager"`
	UsedPorts    []UsedPort     `json:"usedPorts"`
	Partial      bool           `json:"partial"`
	Errors       []string       `json:"errors,omitempty"`
	CollectedAt  time.Time      `json:"collectedAt"`
}

// factsScript 一次往返采集全部信息，用 ###section 分隔。
const factsScript = `set +e
echo "###os_release"
cat /etc/os-release 2>/dev/null
echo "###uname"
uname -r 2>/dev/null
uname -m 2>/dev/null
echo "###hostname"
hostname -f 2>/dev/null || hostname 2>/dev/null
echo "###cpu"
nproc 2>/dev/null || getconf _NPROCESSORS_ONLN 2>/dev/null
echo "###mem"
awk '/MemTotal/{print int($2/1024)}' /proc/meminfo 2>/dev/null
echo "###disk"
df -Pk / /var /data 2>/dev/null | awk 'NR>1{print $6" "$4}'
echo "###selinux"
getenforce 2>/dev/null || echo Unknown
echo "###ulimit"
ulimit -n 2>/dev/null
ulimit -u 2>/dev/null
echo "###swap"
swapon --show=NAME --noheadings 2>/dev/null | grep -c . 
echo "###timezone"
timedatectl show -p Timezone --value 2>/dev/null || cat /etc/timezone 2>/dev/null
echo "###timesync"
timedatectl show -p NTPSynchronized --value 2>/dev/null || echo unknown
echo "###init"
ps -p 1 -o comm= 2>/dev/null
echo "###pkg"
for p in dnf yum apt-get zypper; do command -v $p >/dev/null 2>&1 && echo $p && break; done
echo "###ports"
ss -lntu 2>/dev/null | awk 'NR>1{split($5,a,":"); if (a[length(a)] != "") print $1" "a[length(a)]}' | sort -u
echo "###end"
`

// ProbeFacts 通过执行器采集 facts。
func ProbeFacts(ctx context.Context, e Executor) (Facts, error) {
	res, err := e.Run(ctx, Command{
		Cmd:       factsScript,
		Timeout:   60 * time.Second,
		MaxOutput: 1 << 20,
	})
	if err != nil {
		return Facts{}, err
	}
	return ParseFacts(res.Stdout), nil
}

// ParseFacts 解析 facts 脚本输出。
func ParseFacts(output string) Facts {
	sections := splitSections(output)
	f := Facts{
		DiskAvailGB: map[string]int{},
		CollectedAt: time.Now().UTC(),
	}

	if raw, ok := sections["os_release"]; ok {
		f.OS = parseOSRelease(raw)
	}
	if raw, ok := sections["uname"]; ok {
		lines := nonEmptyLines(raw)
		if len(lines) > 0 {
			f.Kernel = lines[0]
		}
		if len(lines) > 1 {
			f.Arch = normalizeArch(lines[1])
		}
	}
	if raw, ok := sections["hostname"]; ok {
		f.Hostname = firstNonEmpty(nonEmptyLines(raw))
	}
	if raw, ok := sections["cpu"]; ok {
		f.CPUCores = atoiSafe(firstNonEmpty(nonEmptyLines(raw)))
	}
	if raw, ok := sections["mem"]; ok {
		f.MemTotalMB = atoiSafe(firstNonEmpty(nonEmptyLines(raw)))
	}
	if raw, ok := sections["disk"]; ok {
		for _, line := range nonEmptyLines(raw) {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			kb := atoiSafe(fields[len(fields)-1])
			mount := fields[0]
			f.DiskAvailGB[mount] = kb / 1024 / 1024
		}
	}
	if raw, ok := sections["selinux"]; ok {
		f.SELinux = strings.ToLower(firstNonEmpty(nonEmptyLines(raw)))
	}
	if raw, ok := sections["ulimit"]; ok {
		lines := nonEmptyLines(raw)
		if len(lines) > 0 {
			f.ULimits.Nofile = atoiSafe(lines[0])
		}
		if len(lines) > 1 {
			f.ULimits.Nproc = atoiSafe(lines[1])
		}
	}
	if raw, ok := sections["swap"]; ok {
		f.SwapEnabled = atoiSafe(firstNonEmpty(nonEmptyLines(raw))) > 0
	}
	if raw, ok := sections["timezone"]; ok {
		f.Timezone = firstNonEmpty(nonEmptyLines(raw))
	}
	if raw, ok := sections["timesync"]; ok {
		v := strings.ToLower(firstNonEmpty(nonEmptyLines(raw)))
		f.TimeSynced = v == "yes" || v == "true"
	}
	if raw, ok := sections["init"]; ok {
		f.InitSystem = firstNonEmpty(nonEmptyLines(raw))
	}
	if raw, ok := sections["pkg"]; ok {
		f.PkgManager = firstNonEmpty(nonEmptyLines(raw))
	}
	if raw, ok := sections["ports"]; ok {
		for _, line := range nonEmptyLines(raw) {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			port := atoiSafe(fields[1])
			if port > 0 {
				f.UsedPorts = append(f.UsedPorts, UsedPort{Proto: fields[0], Port: port})
			}
		}
	}

	if f.OS.Family == "" {
		f.Partial = true
		f.Errors = append(f.Errors, "未能识别操作系统")
	}
	if f.CPUCores == 0 {
		f.Partial = true
		f.Errors = append(f.Errors, "未能识别 CPU 核数")
	}
	return f
}

func splitSections(output string) map[string]string {
	out := map[string]string{}
	current := ""
	var buf strings.Builder
	flush := func() {
		if current != "" {
			out[current] = buf.String()
		}
		buf.Reset()
	}
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "###") {
			flush()
			current = strings.TrimPrefix(trimmed, "###")
			continue
		}
		buf.WriteString(line)
		buf.WriteString("\n")
	}
	flush()
	return out
}

func parseOSRelease(raw string) OSInfo {
	info := OSInfo{}
	kv := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		kv[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	info.ID = kv["ID"]
	info.VersionID = kv["VERSION_ID"]
	info.PrettyName = kv["PRETTY_NAME"]
	if like := kv["ID_LIKE"]; like != "" {
		info.IDLike = strings.Fields(like)
	}
	switch {
	case info.ID == "rhel" || containsAny(info.IDLike, "rhel", "fedora"):
		info.Family = "rhel"
	case info.ID == "debian" || containsAny(info.IDLike, "debian"):
		info.Family = "debian"
	case info.ID == "suse" || containsAny(info.IDLike, "suse"):
		info.Family = "suse"
	case info.ID != "":
		info.Family = "generic"
	}
	return info
}

func containsAny(list []string, targets ...string) bool {
	for _, item := range list {
		for _, t := range targets {
			if strings.EqualFold(item, t) {
				return true
			}
		}
	}
	return false
}

func normalizeArch(a string) string {
	switch strings.ToLower(strings.TrimSpace(a)) {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	default:
		return strings.TrimSpace(a)
	}
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if v := strings.TrimSpace(line); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func firstNonEmpty(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

func atoiSafe(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}
