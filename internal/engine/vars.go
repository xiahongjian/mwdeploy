package engine

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/executor"
)

// BuildVars 构造模板与表达式可见的变量命名空间。
func BuildVars(plan *Plan, params map[string]any, nodeIndex int, taskID uint64) map[string]any {
	nodes := make([]map[string]any, 0, len(plan.Nodes))
	allIPs := make([]any, 0, len(plan.Nodes))
	hostsEntries := make([]any, 0, len(plan.Nodes))
	minCPU := 0

	for _, n := range plan.Nodes {
		labels := map[string]any{}
		for k, v := range n.Labels {
			labels[k] = v
		}
		roles := make([]any, 0, len(n.Roles))
		for _, r := range n.Roles {
			roles = append(roles, r)
		}
		nodes = append(nodes, map[string]any{
			"index":    n.Index,
			"hostId":   n.HostID,
			"name":     n.Name,
			"hostname": n.Name,
			"ip":       n.IP,
			"role":     n.Role,
			"roles":    roles,
			"labels":   labels,
			"facts":    n.Facts,
		})
		allIPs = append(allIPs, n.IP)
		hostsEntries = append(hostsEntries, fmt.Sprintf("%s %s", n.IP, n.Name))
		if cpu, ok := toInt(n.Facts["cpuCores"]); ok && cpu > 0 {
			if minCPU == 0 || cpu < minCPU {
				minCPU = cpu
			}
		}
	}

	ports := make(map[string]any, len(plan.Ports))
	for k, v := range plan.Ports {
		ports[k] = v
	}
	openPorts := make([]any, 0, len(plan.PortDefs))
	seen := map[string]bool{}
	for _, p := range plan.PortDefs {
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		entry := fmt.Sprintf("%d/%s", p.Port, proto)
		if seen[entry] {
			continue
		}
		seen[entry] = true
		openPorts = append(openPorts, entry)
	}

	primaryIP := ""
	if len(plan.Nodes) > 0 {
		primaryIP = plan.Nodes[0].IP
	}

	cluster := map[string]any{
		"id":           plan.ClusterID,
		"name":         plan.ClusterName,
		"topology":     plan.Topology,
		"nodeCount":    len(plan.Nodes),
		"primaryIp":    primaryIP,
		"allIps":       allIPs,
		"ports":        ports,
		"openPorts":    openPorts,
		"hostsEntries": hostsEntries,
		"cpuCores":     minCPU,
	}
	if vip, ok := params["vip"].(string); ok && vip != "" {
		cluster["vip"] = vip
	}

	node := map[string]any{}
	if nodeIndex >= 0 && nodeIndex < len(nodes) {
		node = nodes[nodeIndex]
	}

	software := map[string]any{}
	for k, v := range plan.SoftwareMeta {
		software[k] = v
	}

	return map[string]any{
		"params":   params,
		"cluster":  cluster,
		"nodes":    nodes,
		"node":     node,
		"facts":    node["facts"],
		"software": software,
		"plugin": map[string]any{
			"name":        plan.PluginName,
			"version":     plan.PluginVersion,
			"installRoot": plan.PluginRoot,
		},
		"env": map[string]any{
			"taskId":       taskID,
			"timestamp":    time.Now().Unix(),
			"randomSuffix": fmt.Sprintf("%06d", time.Now().UnixNano()%1000000),
		},
		"secrets": map[string]any{},
		"result": map[string]any{
			"exitCode":   0,
			"stdout":     "",
			"stderr":     "",
			"durationMs": 0,
		},
	}
}

// SetResult 把上一步结果写入变量，供后续 assert 使用。
// 输出去掉行尾换行，便于插件写 result.stdout == 'Permissive' 这类整串比较。
func SetResult(vars map[string]any, res executor.Result) {
	vars["result"] = map[string]any{
		"exitCode":   res.ExitCode,
		"stdout":     strings.TrimRight(res.Stdout, "\r\n"),
		"stderr":     strings.TrimRight(res.Stderr, "\r\n"),
		"durationMs": res.Duration.Milliseconds(),
	}
}

// FactsToMap 把 facts 结构体转为模板可访问的 map。
func FactsToMap(f executor.Facts) map[string]any {
	disks := map[string]any{}
	for k, v := range f.DiskAvailGB {
		disks[k] = v
	}
	idLike := make([]any, 0, len(f.OS.IDLike))
	for _, v := range f.OS.IDLike {
		idLike = append(idLike, v)
	}
	ports := make([]any, 0, len(f.UsedPorts))
	for _, p := range f.UsedPorts {
		ports = append(ports, map[string]any{"proto": p.Proto, "port": p.Port, "process": p.Process})
	}
	return map[string]any{
		"os": map[string]any{
			"family":     f.OS.Family,
			"id":         f.OS.ID,
			"versionId":  f.OS.VersionID,
			"prettyName": f.OS.PrettyName,
			"idLike":     idLike,
		},
		"kernel":      f.Kernel,
		"arch":        f.Arch,
		"hostname":    f.Hostname,
		"cpuCores":    f.CPUCores,
		"memTotalMB":  f.MemTotalMB,
		"diskAvailGB": disks,
		"selinux":     f.SELinux,
		"swapEnabled": f.SwapEnabled,
		"ulimits": map[string]any{
			"nofile": f.ULimits.Nofile,
			"nproc":  f.ULimits.Nproc,
		},
		"timezone":   f.Timezone,
		"timeSynced": f.TimeSynced,
		"initSystem": f.InitSystem,
		"pkgManager": f.PkgManager,
		"usedPorts":  ports,
		"partial":    f.Partial,
	}
}

func toInt(v any) (int, bool) {
	switch val := v.(type) {
	case int:
		return val, true
	case int32:
		return int(val), true
	case int64:
		return int(val), true
	case float64:
		return int(val), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(val))
		return n, err == nil
	}
	return 0, false
}
