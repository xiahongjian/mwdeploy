package engine

import (
	"testing"

	"github.com/mwdeploy/mwdeploy/internal/plugin"
	"github.com/mwdeploy/mwdeploy/internal/store"
)

func redisSentinelTopology() *plugin.Topology {
	return &plugin.Topology{
		Name:      "sentinel",
		NodeRange: plugin.NodeRange{Min: 3, Max: 9},
		Roles: map[string]plugin.Role{
			"master":   {Min: 1, Max: 1, Primary: true, AlsoRuns: []string{"sentinel"}},
			"replica":  {Min: 2, Max: 8, AlsoRuns: []string{"sentinel"}},
			"sentinel": {Assign: "colocated", Min: 3, Max: 9, RequireOdd: true},
		},
		RoleOrder: []string{"master", "replica", "sentinel"},
		Ports: []plugin.PortClaim{
			{Name: "client", Port: 6379},
			{Name: "sentinel", Port: 26379},
		},
	}
}

func hosts(n int) []store.Host {
	out := make([]store.Host, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, store.Host{
			ID:   uint64(i + 1),
			Name: "node-" + string(rune('1'+i)),
			IP:   "10.0.0." + string(rune('1'+i)),
		})
	}
	return out
}

func TestPortValueOverride(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]any
		want   int
	}{
		{name: "默认", params: nil, want: 9100},
		{name: "顶层参数", params: map[string]any{"metricsPort": 9200}, want: 9200},
		{name: "字符串参数", params: map[string]any{"metricsPort": "9300"}, want: 9300},
		{name: "ports 对象", params: map[string]any{"ports": map[string]any{"metrics": 9400}}, want: 9400},
	}
	for _, tc := range cases {
		if got := portValue(tc.params, "metrics", 9100); got != tc.want {
			t.Fatalf("%s: 期望 %d，实际 %d", tc.name, tc.want, got)
		}
	}
}

func TestAssignRolesPrimaryFirst(t *testing.T) {
	nodes, err := assignRoles(redisSentinelTopology(), hosts(3), nil, nil)
	if err != nil {
		t.Fatalf("分配失败: %v", err)
	}
	if len(nodes) != 3 {
		t.Fatalf("期望 3 个节点，实际 %d", len(nodes))
	}
	if nodes[0].Role != "master" {
		t.Fatalf("主节点必须位于下标 0，实际 %s", nodes[0].Role)
	}
	for _, n := range nodes {
		found := false
		for _, r := range n.Roles {
			if r == "sentinel" {
				found = true
			}
		}
		if !found {
			t.Fatalf("节点 %s 未共置 sentinel 角色", n.Name)
		}
	}
	if nodes[0].Index != 0 || nodes[2].Index != 2 {
		t.Fatalf("节点下标未重新编号: %+v", nodes)
	}
}

func TestAssignRolesExpandReplica(t *testing.T) {
	nodes, err := assignRoles(redisSentinelTopology(), hosts(5), nil, nil)
	if err != nil {
		t.Fatalf("分配失败: %v", err)
	}
	counts := map[string]int{}
	for _, n := range nodes {
		counts[n.Role]++
	}
	if counts["master"] != 1 {
		t.Fatalf("master 数量错误: %d", counts["master"])
	}
	if counts["replica"] != 4 {
		t.Fatalf("replica 数量错误: %d", counts["replica"])
	}
}

func TestAssignRolesRejectsTooFewHosts(t *testing.T) {
	if _, err := assignRoles(redisSentinelTopology(), hosts(2), nil, nil); err == nil {
		t.Fatal("期望节点数不足时报错")
	}
}

func TestResolveTargets(t *testing.T) {
	nodes := []Node{
		{Index: 0, Role: "master", Roles: []string{"master", "sentinel"}},
		{Index: 1, Role: "replica", Roles: []string{"replica", "sentinel"}},
		{Index: 2, Role: "replica", Roles: []string{"replica", "sentinel"}},
	}
	cases := []struct {
		name string
		spec plugin.TargetSpec
		want []int
	}{
		{"all", plugin.TargetSpec{Raw: "all"}, []int{0, 1, 2}},
		{"default", plugin.TargetSpec{}, []int{0, 1, 2}},
		{"primary", plugin.TargetSpec{Raw: "primary"}, []int{0}},
		{"role", plugin.TargetSpec{Raw: "role:replica"}, []int{1, 2}},
		{"except", plugin.TargetSpec{Raw: "all-except-primary"}, []int{1, 2}},
		{"index", plugin.TargetSpec{Indexes: []int{0, 2}}, []int{0, 2}},
		{"colocated", plugin.TargetSpec{Raw: "role:sentinel"}, []int{0, 1, 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := resolveTargets(c.spec, nodes, "master")
			if len(got) != len(c.want) {
				t.Fatalf("期望 %v，实际 %v", c.want, got)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Fatalf("期望 %v，实际 %v", c.want, got)
				}
			}
		})
	}
}

func TestBuildVarsDerived(t *testing.T) {
	plan := &Plan{
		ClusterID:   9,
		ClusterName: "prod-redis",
		Topology:    "sentinel",
		Software:    "7.2.5",
		Nodes: []Node{
			{Index: 0, HostID: 1, Name: "n1", IP: "10.0.0.11", Role: "master", Roles: []string{"master", "sentinel"},
				Facts: map[string]any{"cpuCores": 8}},
			{Index: 1, HostID: 2, Name: "n2", IP: "10.0.0.12", Role: "replica", Roles: []string{"replica", "sentinel"},
				Facts: map[string]any{"cpuCores": 4}},
		},
		PortDefs: []PortDef{{Name: "client", Port: 6379, Protocol: "tcp"}, {Name: "sentinel", Port: 26379, Protocol: "tcp"}},
	}
	vars := BuildVars(plan, map[string]any{"password": "p"}, 0, 42)
	cluster := vars["cluster"].(map[string]any)
	if cluster["primaryIp"] != "10.0.0.11" {
		t.Fatalf("primaryIp 错误: %v", cluster["primaryIp"])
	}
	if cluster["nodeCount"] != 2 {
		t.Fatalf("nodeCount 错误: %v", cluster["nodeCount"])
	}
	if cluster["cpuCores"] != 4 {
		t.Fatalf("cpuCores 应取最小值，实际 %v", cluster["cpuCores"])
	}
	openPorts := cluster["openPorts"].([]any)
	if len(openPorts) != 2 {
		t.Fatalf("openPorts 错误: %v", openPorts)
	}
	node := vars["node"].(map[string]any)
	if node["ip"] != "10.0.0.11" {
		t.Fatalf("当前节点错误: %v", node)
	}
}
