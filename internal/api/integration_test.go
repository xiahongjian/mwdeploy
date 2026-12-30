package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mwdeploy/mwdeploy/internal/api"
	"github.com/mwdeploy/mwdeploy/internal/config"
	"github.com/mwdeploy/mwdeploy/internal/engine"
	"github.com/mwdeploy/mwdeploy/internal/executor"
	"github.com/mwdeploy/mwdeploy/internal/metrics"
	"github.com/mwdeploy/mwdeploy/internal/pkg/cryptoutil"
	"github.com/mwdeploy/mwdeploy/internal/plugin"
	"github.com/mwdeploy/mwdeploy/internal/service"
	"github.com/mwdeploy/mwdeploy/internal/store"
	"github.com/mwdeploy/mwdeploy/internal/webfs"
	"github.com/mwdeploy/mwdeploy/internal/ws"
)

type testApp struct {
	t      *testing.T
	base   string
	token  string
	userID uint64
	server *httptest.Server
	db     *sql.DB
	st     *store.Store
	exec   *executor.Factory
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Server.Addr = ":0"
	cfg.Server.ReadTimeout = 30 * time.Second
	cfg.Server.WriteTimeout = 60 * time.Second
	cfg.Database.Driver = "sqlite"
	cfg.Database.DSN = filepath.Join(dir, "test.db")
	cfg.Database.MaxOpenConns = 5
	cfg.Database.MaxIdleConns = 2
	cfg.Auth.TokenTTL = time.Hour
	cfg.Auth.BootstrapAdmin.Username = "admin"
	cfg.Auth.BootstrapAdmin.Password = "admin12345"
	cfg.Plugins.Dir = filepath.Join("..", "..", "examples", "plugins")
	cfg.Plugins.Watch = false
	cfg.Executor.Mode = "fake"
	cfg.Executor.MaxParallelHosts = 8
	cfg.Security.MasterKeyFile = filepath.Join(dir, "master.key")

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()

	keyring, err := cryptoutil.LoadKeyring("", cfg.Security.MasterKeyFile)
	if err != nil {
		t.Fatalf("加载主密钥失败: %v", err)
	}
	st, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}

	authSvc := service.NewAuthService(st.Users, cfg, keyring)
	auditSvc := service.NewAuditService(st)
	service.StartRetentionLoop(ctx, st, cfg.Security, logger)
	if _, err := authSvc.Bootstrap(ctx); err != nil {
		t.Fatalf("初始化管理员失败: %v", err)
	}
	credSvc := service.NewCredentialService(st.Credentials, st.Hosts, keyring)
	execFactory := executor.NewFactory(cfg)
	hostSvc := service.NewHostService(st.Hosts, credSvc, st.KnownHosts, execFactory, cfg)

	registry := plugin.NewRegistry(plugin.Options{
		Dir:             cfg.Plugins.Dir,
		PlatformVersion: "0.1.0",
		Logger:          logger,
	})
	loaded, err := registry.LoadAll()
	if err != nil {
		t.Fatalf("加载插件失败: %v", err)
	}
	pluginSvc := service.NewPluginService(registry, st.Plugins)
	if err := pluginSvc.Sync(ctx, loaded); err != nil {
		t.Fatalf("同步插件失败: %v", err)
	}

	m := metrics.New()
	bus := ws.NewBus(st, m, logger)
	runner := engine.NewRunner(st, execFactory, hostSvc, bus, 8, logger)
	clusterSvc := service.NewClusterService(st, pluginSvc, keyring)
	taskSvc := service.NewTaskService(st, clusterSvc, runner, bus)
	taskSvc.SetMetrics(m)

	router := api.NewRouter(api.Deps{
		Config:      cfg,
		Store:       st,
		Auth:        authSvc,
		Audits:      auditSvc,
		Hosts:       hostSvc,
		Credentials: credSvc,
		Plugins:     pluginSvc,
		Clusters:    clusterSvc,
		Tasks:       taskSvc,
		Hub:         ws.NewHub(bus),
		Metrics:     m,
		WebFS:       webfs.FS(),
		Version:     "test",
		StartedAt:   time.Now(),
	})

	srv := httptest.NewServer(router)
	app := &testApp{t: t, base: srv.URL + "/api/v1", server: srv, st: st, exec: execFactory}
	if raw, derr := st.DB.DB(); derr == nil {
		app.db = raw
	}
	t.Cleanup(func() {
		srv.Close()
		// 等待日志批量落库完成，避免临时目录无法清理
		time.Sleep(300 * time.Millisecond)
		if app.db != nil {
			_ = app.db.Close()
		}
	})
	return app
}

func (a *testApp) do(method, path string, body any, out any) int {
	a.t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			a.t.Fatalf("序列化请求失败: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, a.base+path, reader)
	if err != nil {
		a.t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatalf("请求 %s %s 失败: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		body := string(data)
		if len(body) > 900 {
			body = body[:900]
		}
		a.t.Logf("响应 %s %s -> %d: %s", method, path, resp.StatusCode, body)
	}
	if out != nil && len(data) > 0 {
		if uerr := json.Unmarshal(data, out); uerr != nil {
			a.t.Fatalf("解析 %s %s 响应失败: %v，原始内容: %s", method, path, uerr, string(data))
		}
	}
	return resp.StatusCode
}

func (a *testApp) login() {
	a.t.Helper()
	var login map[string]any
	if code := a.do("POST", "/auth/login", map[string]string{
		"username": "admin", "password": "admin12345",
	}, &login); code != http.StatusOK {
		a.t.Fatalf("登录失败，状态码 %d", code)
	}
	token, _ := login["token"].(string)
	if token == "" {
		a.t.Fatal("登录未返回 token")
	}
	a.token = token
	if user, ok := login["user"].(map[string]any); ok {
		if id, ok := user["id"].(float64); ok {
			a.userID = uint64(id)
		}
	}
}

type deployCase struct {
	name             string
	plugin           string
	topology         string
	nodes            int
	network          string
	softwareVersion  string
	params           func() map[string]any
	verifyIdempotent bool
}

var deployCases = []deployCase{
	{
		name: "redis-sentinel", plugin: "redis", topology: "sentinel", nodes: 3, network: "10.21.1.",
		verifyIdempotent: true,
		params: func() map[string]any {
			return map[string]any{
				"installDir":     "/opt/redis",
				"password":       "Redis#2026Pass",
				"appendonly":     true,
				"sentinelQuorum": 2,
			}
		},
	},
	{
		name: "redis-standalone", plugin: "redis", topology: "standalone", nodes: 1, network: "10.21.6.",
		params: func() map[string]any {
			return map[string]any{
				"installDir": "/opt/redis",
				"password":   "Redis#2026Pass",
			}
		},
	},
	{
		name: "mysql-innodbcluster", plugin: "mysql", topology: "innodbcluster", nodes: 3, network: "10.21.2.",
		params: func() map[string]any {
			return map[string]any{
				"installDir":        "/opt/mysql",
				"rootPassword":      "Mysql#2026Pass",
				"innodbClusterName": "it-mysql-cluster",
				"bufferPoolSize":    "256m",
			}
		},
	},
	{
		name: "nginx-ha", plugin: "nginx", topology: "ha", nodes: 2, network: "10.21.3.",
		params: func() map[string]any {
			return map[string]any{
				"installDir":      "/opt/nginx",
				"serverName":      "app.example.com",
				"upstreamServers": []string{"10.21.3.101:8080", "10.21.3.102:8080"},
				"vip":             "10.21.3.200",
				"vipInterface":    "eth0",
				"virtualRouterId": 51,
				"vrrpPassword":    "Vrrp2026",
			}
		},
	},
	{
		name: "rabbitmq-cluster", plugin: "rabbitmq", topology: "cluster", nodes: 3, network: "10.21.4.",
		params: func() map[string]any {
			return map[string]any{
				"installDir":    "/opt/rabbitmq",
				"erlangCookie":  "ITCOOKIEVALUE0123456789ABCDEF",
				"adminUser":     "mqadmin",
				"adminPassword": "Rabbit#2026Pass",
			}
		},
	},
	{
		name: "elasticsearch-cluster", plugin: "elasticsearch", topology: "cluster", nodes: 3, network: "10.21.5.",
		params: func() map[string]any {
			return map[string]any{
				"installDir":    "/opt/elasticsearch",
				"esClusterName": "it-es-cluster",
				"heapSize":      "1g",
				"nodeRoles":     "master,data,ingest",
			}
		},
	},
	{
		name: "os-baseline-hosts", plugin: "os-baseline", topology: "hosts", nodes: 2, network: "10.21.7.",
		params: func() map[string]any {
			return map[string]any{
				"selinuxState":  "permissive",
				"firewallState": "stopped",
				"sysctlProfile": "es",
				"maxMapCount":   262144,
			}
		},
	},
	{
		name: "openjdk-standalone", plugin: "openjdk", topology: "standalone", nodes: 2, network: "10.21.10.",
		params: func() map[string]any {
			return map[string]any{
				"installDir":   "/opt/openjdk",
				"configDir":    "/etc/opt/openjdk",
				"linkCommands": true,
			}
		},
	},
	{
		name: "elasticsearch-6-standalone", plugin: "elasticsearch", topology: "standalone", nodes: 1,
		network: "10.21.11.", softwareVersion: "6.8.12",
		params: func() map[string]any {
			return map[string]any{
				"installDir":    "/opt/elasticsearch",
				"esClusterName": "it-es6-standalone",
				"heapSize":      "1g",
				"nodeRoles":     "master,data,ingest",
			}
		},
	},
	{
		name: "mysql-8-standalone", plugin: "mysql", topology: "standalone", nodes: 1,
		network: "10.21.12.", softwareVersion: "8.0.42",
		params: func() map[string]any {
			return map[string]any{
				"installDir":   "/opt/mysql",
				"dataDir":      "/var/opt/mysql/data",
				"rootPassword": "123456",
			}
		},
	},
	{
		name: "logstash-standalone", plugin: "logstash", topology: "standalone", nodes: 1,
		network: "10.21.13.",
		params: func() map[string]any {
			return map[string]any{
				"installDir": "/opt/logstash",
				"dataDir":    "/var/opt/logstash/data",
				"configDir":  "/etc/opt/logstash",
				"esHosts":    "http://127.0.0.1:9200",
			}
		},
	},
	{
		name: "logstash-multi", plugin: "logstash", topology: "standalone", nodes: 2,
		network: "10.21.14.",
		params: func() map[string]any {
			return map[string]any{
				"installDir": "/opt/logstash",
				"dataDir":    "/var/opt/logstash/data",
				"configDir":  "/etc/opt/logstash",
				"esHosts":    "http://10.21.1.1:9200,http://10.21.1.2:9200",
			}
		},
	},
	{
		name: "prometheus-standalone", plugin: "prometheus", topology: "standalone", nodes: 1,
		network: "10.21.15.",
		params: func() map[string]any {
			return map[string]any{
				"installDir": "/opt/prometheus",
				"dataDir":    "/var/opt/prometheus/data",
				"configDir":  "/etc/opt/prometheus",
			}
		},
	},
	{
		name: "node-exporter-batch", plugin: "node-exporter", topology: "standalone", nodes: 2,
		network: "10.21.16.",
		params: func() map[string]any {
			return map[string]any{
				"installDir":  "/opt/node_exporter",
				"textfileDir": "/var/lib/node_exporter/textfile_collector",
			}
		},
	},
	{
		name: "grafana-standalone", plugin: "grafana", topology: "standalone", nodes: 1,
		network: "10.21.17.",
		params: func() map[string]any {
			return map[string]any{
				"installDir":    "/opt/grafana",
				"dataDir":       "/var/opt/grafana",
				"configDir":     "/etc/opt/grafana",
				"adminPassword": "Grafana#2026Pass",
			}
		},
	},
	{
		name: "xxl-job-cluster", plugin: "xxl-job", topology: "cluster", nodes: 3,
		network: "10.21.18.",
		params: func() map[string]any {
			return map[string]any{
				"installDir": "/opt/xxl-job",
				"configDir":  "/etc/opt/xxl-job",
				"dataDir":    "/var/opt/xxl-job",
				"javaBin":    "/opt/openjdk/bin/java",
				"dbHost":     "10.21.10.10",
				"dbPort":     3306,
				"dbName":     "xxl_job",
				"dbUser":     "xxl_job",
				"dbPassword": "XxlJob#2026Pass",
			}
		},
	},
	{
		name: "minio-standalone", plugin: "minio", topology: "standalone", nodes: 1,
		network: "10.21.19.",
		params: func() map[string]any {
			return map[string]any{
				"installDir":   "/opt/minio",
				"dataDir":      "/var/opt/minio/data",
				"configDir":    "/etc/opt/minio",
				"rootUser":     "minioadmin",
				"rootPassword": "Minio#2026Pass",
			}
		},
	},
}

func (a *testApp) createCluster(tc deployCase) uint64 {
	a.t.Helper()
	var cred map[string]any
	if code := a.do("POST", "/credentials", map[string]any{
		"name": "cred-" + tc.name, "type": "password", "username": "root", "secret": "Passw0rd!123",
	}, &cred); code != http.StatusCreated {
		a.t.Fatalf("创建凭据失败: %d", code)
	}
	credID := uint64(cred["id"].(float64))

	hostIDs := make([]uint64, 0, tc.nodes)
	for i := 1; i <= tc.nodes; i++ {
		var host map[string]any
		body := map[string]any{
			"name": fmt.Sprintf("%s-node-%d", tc.name, i), "ip": fmt.Sprintf("%s%d", tc.network, i),
			"sshPort": 22, "sshUser": "root", "credentialId": credID,
			"sudoMode": "nopasswd", "knownHostsPolicy": "tofu",
		}
		if code := a.do("POST", "/hosts", body, &host); code != http.StatusCreated {
			a.t.Fatalf("创建主机失败: %d", code)
		}
		id := uint64(host["id"].(float64))
		hostIDs = append(hostIDs, id)

		var probe map[string]any
		if code := a.do("POST", fmt.Sprintf("/hosts/%d/probe", id), nil, &probe); code != http.StatusOK {
			a.t.Fatalf("探测主机失败: %d", code)
		}
	}

	var created struct {
		Cluster struct {
			Cluster struct {
				ID uint64 `json:"id"`
			} `json:"cluster"`
			Nodes []any `json:"nodes"`
		} `json:"cluster"`
	}
	body := map[string]any{
		"name":            "it-" + tc.name,
		"pluginName":      tc.plugin,
		"pluginVersion":   "1.0.0",
		"topology":        tc.topology,
		"softwareVersion": tc.softwareVersion,
		"hostIds":         hostIDs,
		"params":          tc.params(),
	}
	if code := a.do("POST", "/clusters", body, &created); code != http.StatusCreated {
		a.t.Fatalf("创建实例失败: %d", code)
	}
	if created.Cluster.Cluster.ID == 0 {
		a.t.Fatal("实例 ID 为空")
	}
	if len(created.Cluster.Nodes) != tc.nodes {
		a.t.Fatalf("期望 %d 个节点，实际 %d", tc.nodes, len(created.Cluster.Nodes))
	}
	return created.Cluster.Cluster.ID
}

// deploy 触发一次部署并等待结束，返回任务 ID。
func (a *testApp) deploy(clusterID uint64, expectSuccess bool) uint64 {
	a.t.Helper()
	var taskResp struct {
		TaskID uint64 `json:"taskId"`
	}
	if code := a.do("POST", fmt.Sprintf("/clusters/%d/tasks", clusterID), map[string]any{
		"type": "deploy",
	}, &taskResp); code != http.StatusAccepted {
		a.t.Fatalf("创建任务失败: %d", code)
	}

	deadline := time.Now().Add(120 * time.Second)
	var status string
	var last map[string]any
	for time.Now().Before(deadline) {
		var task map[string]any
		if code := a.do("GET", fmt.Sprintf("/tasks/%d", taskResp.TaskID), nil, &task); code != http.StatusOK {
			a.t.Fatalf("查询任务失败: %d", code)
		}
		last = task
		status, _ = task["status"].(string)
		if status == "succeeded" || status == "failed" || status == "canceled" {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if status == "" || (status != "succeeded" && status != "failed" && status != "canceled") {
		a.t.Fatalf("任务超时未结束，最后状态: %s", status)
	}
	if expectSuccess && status != "succeeded" {
		a.t.Fatalf("任务未成功: %s，错误: %v（阶段 %v）", status, last["errorMessage"], last["phase"])
	}
	return taskResp.TaskID
}

func (a *testApp) steps(taskID uint64) []struct {
	Status     string `json:"status"`
	StepID     string `json:"stepId"`
	Phase      string `json:"phase"`
	SkipReason string `json:"skipReason"`
	Error      string `json:"errorMessage"`
} {
	a.t.Helper()
	var steps struct {
		Items []struct {
			Status     string `json:"status"`
			StepID     string `json:"stepId"`
			Phase      string `json:"phase"`
			SkipReason string `json:"skipReason"`
			Error      string `json:"errorMessage"`
		} `json:"items"`
	}
	if code := a.do("GET", fmt.Sprintf("/tasks/%d/steps", taskID), nil, &steps); code != http.StatusOK {
		a.t.Fatalf("查询步骤失败: %d", code)
	}
	if len(steps.Items) == 0 {
		a.t.Fatal("步骤记录为空")
	}
	return steps.Items
}

// TestUserAccountManagement 覆盖自助改密、管理员重置、启停、角色调整与安全护栏。
func TestUserAccountManagement(t *testing.T) {
	app := newTestApp(t)
	app.login()
	adminToken := app.token
	adminID := app.userID

	createUser := func(username, role, password string) uint64 {
		t.Helper()
		var out map[string]any
		if code := app.do("POST", "/users", map[string]any{
			"username": username, "displayName": username, "role": role, "password": password,
		}, &out); code != http.StatusCreated {
			t.Fatalf("创建用户 %s 失败: %d", username, code)
		}
		return uint64(out["id"].(float64))
	}
	loginAs := func(username, password string) (string, int) {
		t.Helper()
		var out map[string]any
		code := app.do("POST", "/auth/login", map[string]string{
			"username": username, "password": password,
		}, &out)
		if code != http.StatusOK {
			return "", code
		}
		token, _ := out["token"].(string)
		return token, code
	}

	opsID := createUser("ops", "operator", "Ops#12345678")
	admin2ID := createUser("admin2", "admin", "Admin2#12345678")

	// 1. 自助修改密码：旧密码失效，新密码可登录
	opsToken, code := loginAs("ops", "Ops#12345678")
	if code != http.StatusOK {
		t.Fatalf("ops 首次登录失败: %d", code)
	}
	app.token = opsToken
	if code := app.do("POST", "/auth/password", map[string]string{
		"oldPassword": "Ops#12345678", "newPassword": "Ops#87654321",
	}, nil); code != http.StatusOK {
		t.Fatalf("修改密码失败: %d", code)
	}
	if _, code := loginAs("ops", "Ops#12345678"); code != http.StatusUnauthorized {
		t.Fatalf("旧密码登录应被拒绝，实际 %d", code)
	}
	opsToken2, code := loginAs("ops", "Ops#87654321")
	if code != http.StatusOK {
		t.Fatalf("新密码登录失败: %d", code)
	}

	// 2. 非管理员访问用户管理接口应 403
	app.token = opsToken2
	if code := app.do("GET", "/users", nil, nil); code != http.StatusForbidden {
		t.Fatalf("非管理员访问 /users 应 403，实际 %d", code)
	}

	// 3. 管理员重置他人密码
	app.token = adminToken
	if code := app.do("POST", fmt.Sprintf("/users/%d/password", opsID), map[string]string{
		"newPassword": "Ops#Reset99",
	}, nil); code != http.StatusOK {
		t.Fatalf("重置密码失败: %d", code)
	}
	opsToken3, code := loginAs("ops", "Ops#Reset99")
	if code != http.StatusOK {
		t.Fatalf("重置后应能用新密码登录，实际 %d", code)
	}
	if _, code := loginAs("ops", "Ops#87654321"); code != http.StatusUnauthorized {
		t.Fatalf("重置后旧密码应失效，实际 %d", code)
	}

	// 4. 禁用账号：登录被拒，且已登录会话立即失效
	if code := app.do("PATCH", fmt.Sprintf("/users/%d", opsID), map[string]any{
		"status": "disabled",
	}, nil); code != http.StatusOK {
		t.Fatalf("禁用账号失败: %d", code)
	}
	if _, code := loginAs("ops", "Ops#Reset99"); code != http.StatusForbidden {
		t.Fatalf("禁用后登录应 403，实际 %d", code)
	}
	app.token = opsToken3
	if code := app.do("GET", "/clusters", nil, nil); code != http.StatusForbidden {
		t.Fatalf("禁用后已有会话应立即失效（403），实际 %d", code)
	}

	// 5. 启用账号后恢复登录
	app.token = adminToken
	if code := app.do("PATCH", fmt.Sprintf("/users/%d", opsID), map[string]any{
		"status": "active",
	}, nil); code != http.StatusOK {
		t.Fatalf("启用账号失败: %d", code)
	}
	if _, code := loginAs("ops", "Ops#Reset99"); code != http.StatusOK {
		t.Fatalf("启用后应可登录，实际 %d", code)
	}

	// 6. 安全护栏：不能禁用或降级自己
	if code := app.do("PATCH", fmt.Sprintf("/users/%d", adminID), map[string]any{
		"status": "disabled",
	}, nil); code != http.StatusConflict {
		t.Fatalf("禁用当前账号应 409，实际 %d", code)
	}
	if code := app.do("PATCH", fmt.Sprintf("/users/%d", adminID), map[string]any{
		"role": "operator",
	}, nil); code != http.StatusConflict {
		t.Fatalf("降级当前账号应 409，实际 %d", code)
	}

	// 7. 可以调整他人角色与显示名
	var updated map[string]any
	if code := app.do("PATCH", fmt.Sprintf("/users/%d", admin2ID), map[string]any{
		"role": "viewer", "displayName": "只读管理员",
	}, &updated); code != http.StatusOK {
		t.Fatalf("调整他人角色失败: %d", code)
	}
	if updated["role"] != "viewer" || updated["displayName"] != "只读管理员" {
		t.Fatalf("更新结果不符: %v", updated)
	}

	// 8. 降级后角色即时生效：admin2 已无管理员权限
	admin2Token, code := loginAs("admin2", "Admin2#12345678")
	if code != http.StatusOK {
		t.Fatalf("admin2 登录失败: %d", code)
	}
	app.token = admin2Token
	if code := app.do("GET", "/users", nil, nil); code != http.StatusForbidden {
		t.Fatalf("降级后应立即失去管理员权限（403），实际 %d", code)
	}
}

// TestTaskDelete 验证已结束任务可删除，运行中任务被拒绝。
func TestTaskDelete(t *testing.T) {
	app := newTestApp(t)
	app.login()

	tc := deployCases[0] // redis-sentinel
	clusterID := app.createCluster(tc)
	taskID := app.deploy(clusterID, true)

	if code := app.do("DELETE", fmt.Sprintf("/tasks/%d", taskID), nil, nil); code != http.StatusOK {
		t.Fatalf("删除任务失败: %d", code)
	}
	if code := app.do("GET", fmt.Sprintf("/tasks/%d", taskID), nil, nil); code != http.StatusNotFound {
		t.Fatalf("任务应已删除，实际 %d", code)
	}
	if code := app.do("GET", fmt.Sprintf("/tasks/%d/steps", taskID), nil, nil); code != http.StatusOK {
		// 步骤接口返回空列表而不是 404，避免前端报错
		t.Logf("steps after delete: %d", code)
	}

	// 未结束的任务不允许删除
	running := &store.Task{
		ClusterID: clusterID,
		Type:      store.TaskTypeDeploy,
		Status:    store.TaskStatusRunning,
	}
	if err := app.st.Tasks.Create(context.Background(), running); err != nil {
		t.Fatalf("创建运行中任务失败: %v", err)
	}
	if code := app.do("DELETE", fmt.Sprintf("/tasks/%d", running.ID), nil, nil); code != http.StatusConflict {
		t.Fatalf("运行中任务删除应 409，实际 %d", code)
	}
}

// TestRetryResumesFromFailedStep 验证续跑从失败步骤继续，而不是重跑整个流水线。
func TestRetryResumesFromFailedStep(t *testing.T) {
	app := newTestApp(t)
	app.login()

	tc := deployCase{
		name: "redis-retry", plugin: "redis", topology: "standalone", nodes: 1, network: "10.21.8.",
		params: func() map[string]any {
			return map[string]any{"installDir": "/opt/redis", "password": "Redis#2026Pass"}
		},
	}
	clusterID := app.createCluster(tc)

	// 让 start 阶段独有的 systemctl enable --now redis 必然失败，任务停在 start
	app.exec.FakeRegistry().AddFault(executor.FaultRule{Match: "enable --now redis", Times: 999})
	failedTaskID := app.deploy(clusterID, false)
	app.exec.FakeRegistry().ClearFaults()

	var failed map[string]any
	if code := app.do("GET", fmt.Sprintf("/tasks/%d", failedTaskID), nil, &failed); code != http.StatusOK {
		t.Fatalf("查询失败任务出错: %d", code)
	}
	if failed["status"] != "failed" {
		t.Fatalf("期望首次任务失败，实际 %v", failed["status"])
	}

	// 失败任务应带失败现场快照（contextSnapshot）：已渲染文件与已创建目录
	snap, ok := failed["contextSnapshot"].(map[string]any)
	if !ok || snap == nil {
		t.Fatalf("失败任务应返回 contextSnapshot，实际 %v", failed["contextSnapshot"])
	}
	rendered, _ := snap["renderedFiles"].([]any)
	foundRedisConf := false
	for _, item := range rendered {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		if path, _ := m["path"].(string); strings.HasSuffix(path, "redis.conf") {
			foundRedisConf = true
			if sum, _ := m["sha256"].(string); len(sum) != 64 {
				t.Fatalf("渲染文件摘要异常: %v", m)
			}
		}
	}
	if !foundRedisConf {
		t.Fatalf("失败快照应包含 redis.conf：%v", snap)
	}
	if dirs, _ := snap["createdDirs"].([]any); len(dirs) == 0 {
		t.Fatalf("失败快照应包含已创建目录：%v", snap)
	}

	var diag map[string]any
	if code := app.do("GET", fmt.Sprintf("/tasks/%d/diagnostics", failedTaskID), nil, &diag); code != http.StatusOK {
		t.Fatalf("查询诊断信息失败: %d", code)
	}
	if diag["contextSnapshot"] == nil {
		t.Fatal("诊断信息应包含 contextSnapshot")
	}

	var retryResp struct {
		TaskID uint64 `json:"taskId"`
	}
	if code := app.do("POST", fmt.Sprintf("/tasks/%d/retry", failedTaskID), map[string]any{
		"onlyFailedNodes": true,
	}, &retryResp); code != http.StatusOK && code != http.StatusAccepted {
		t.Fatalf("续跑失败: %d", code)
	}

	deadline := time.Now().Add(120 * time.Second)
	status := ""
	for time.Now().Before(deadline) {
		var child map[string]any
		if code := app.do("GET", fmt.Sprintf("/tasks/%d", retryResp.TaskID), nil, &child); code != http.StatusOK {
			t.Fatalf("查询续跑任务出错: %d", code)
		}
		status, _ = child["status"].(string)
		if status == "succeeded" || status == "failed" || status == "canceled" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if status != "succeeded" {
		t.Fatalf("续跑任务应成功，实际 %s", status)
	}

	// 健康校验：verify 阶段执行 manifest.health 并写入实例健康快照
	var detail struct {
		Health *struct {
			Status  string         `json:"status"`
			Summary map[string]int `json:"summary"`
			Checks  []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"checks"`
		} `json:"health"`
	}
	if code := app.do("GET", fmt.Sprintf("/clusters/%d", clusterID), nil, &detail); code != http.StatusOK {
		t.Fatalf("查询实例健康快照失败: %d", code)
	}
	if detail.Health == nil {
		t.Fatal("续跑成功后实例应包含健康快照")
	}
	if detail.Health.Status != "passed" || detail.Health.Summary["failed"] != 0 || len(detail.Health.Checks) == 0 {
		t.Fatalf("健康快照应全部通过，实际 %+v", detail.Health)
	}
	hasPing := false
	for _, c := range detail.Health.Checks {
		if c.ID == "redis-ping" && c.Status == "passed" {
			hasPing = true
		}
	}
	if !hasPing {
		t.Fatalf("健康快照应包含 redis-ping 检查：%+v", detail.Health.Checks)
	}

	carried := 0
	firstPhase := ""
	for _, s := range app.steps(retryResp.TaskID) {
		if s.SkipReason == "carried_over" {
			carried++
			continue
		}
		if firstPhase == "" && s.Status != "skipped" {
			firstPhase = s.Phase
		}
	}
	if carried == 0 {
		t.Fatal("续跑应把之前的步骤标记为 carried_over，实际从头执行")
	}
	if firstPhase != "start" {
		t.Fatalf("续跑应从 start 阶段开始，实际 %s", firstPhase)
	}
}

// TestClusterUpdateDeleteAndStatus 覆盖：修改参数、失败后的实例状态与进度、删除实例级联任务。
func TestClusterUpdateDeleteAndStatus(t *testing.T) {
	app := newTestApp(t)
	app.login()

	tc := deployCase{
		name: "redis-upd", plugin: "redis", topology: "standalone", nodes: 1, network: "10.21.9.",
		params: func() map[string]any {
			return map[string]any{"installDir": "/opt/redis", "password": "Redis#2026Pass"}
		},
	}
	clusterID := app.createCluster(tc)

	// 第一步即可校验名称是否重复
	var nameTaken struct {
		Available bool   `json:"available"`
		Reason    string `json:"reason"`
	}
	if code := app.do("POST", "/clusters/check-name", map[string]any{
		"name": "it-" + tc.name,
	}, &nameTaken); code != http.StatusOK {
		t.Fatalf("名称检查接口失败: %d", code)
	}
	if nameTaken.Available {
		t.Fatal("已存在的实例名应判定为不可用")
	}
	var nameFree struct {
		Available bool `json:"available"`
	}
	if code := app.do("POST", "/clusters/check-name", map[string]any{
		"name": "it-" + tc.name + "-free",
	}, &nameFree); code != http.StatusOK {
		t.Fatalf("名称检查接口失败: %d", code)
	}
	if !nameFree.Available {
		t.Fatal("未占用的实例名应判定为可用")
	}

	// 1. 非部署中允许修改参数
	var updated struct {
		Cluster struct {
			Params map[string]any `json:"params"`
		} `json:"cluster"`
	}
	if code := app.do("PATCH", fmt.Sprintf("/clusters/%d", clusterID), map[string]any{
		"params": map[string]any{"installDir": "/opt/redis2", "password": "Redis#2026Pass"},
	}, &updated); code != http.StatusOK {
		t.Fatalf("修改参数失败: %d", code)
	}
	if updated.Cluster.Params["installDir"] != "/opt/redis2" {
		t.Fatalf("参数未更新，实际 %v", updated.Cluster.Params["installDir"])
	}

	// 1.1 编辑页需要回显已填写的密码：解密接口只返回敏感字段
	var revealed struct {
		Params map[string]any `json:"params"`
	}
	if code := app.do("GET", fmt.Sprintf("/clusters/%d/params/reveal", clusterID), nil, &revealed); code != http.StatusOK {
		t.Fatalf("解密敏感参数失败: %d", code)
	}
	if revealed.Params["password"] != "Redis#2026Pass" {
		t.Fatalf("敏感参数回显异常，实际 %v", revealed.Params["password"])
	}
	if _, leaked := revealed.Params["installDir"]; leaked {
		t.Fatal("解密接口不应返回非敏感参数")
	}

	// 1.2 未改动密码时前端回传掩码，应沿用已保存的密码
	if code := app.do("PATCH", fmt.Sprintf("/clusters/%d", clusterID), map[string]any{
		"params": map[string]any{"installDir": "/opt/redis3", "password": "******"},
	}, &updated); code != http.StatusOK {
		t.Fatalf("按掩码修改参数失败: %d", code)
	}
	revealed.Params = nil
	if code := app.do("GET", fmt.Sprintf("/clusters/%d/params/reveal", clusterID), nil, &revealed); code != http.StatusOK {
		t.Fatalf("解密敏感参数失败: %d", code)
	}
	if revealed.Params["password"] != "Redis#2026Pass" {
		t.Fatalf("掩码提交后密码被改写，实际 %v", revealed.Params["password"])
	}

	// 2. 部署失败后实例状态应为 failed，进度不应是 100
	app.exec.FakeRegistry().AddFault(executor.FaultRule{Match: "enable --now redis", Times: 999})
	taskID := app.deploy(clusterID, false)
	app.exec.FakeRegistry().ClearFaults()

	var detail struct {
		Cluster struct {
			Status string `json:"status"`
		} `json:"cluster"`
	}
	app.do("GET", fmt.Sprintf("/clusters/%d", clusterID), nil, &detail)
	if detail.Cluster.Status != "failed" {
		t.Fatalf("任务失败后实例状态应为 failed，实际 %q", detail.Cluster.Status)
	}

	var task struct {
		Status   string `json:"status"`
		Progress int    `json:"progress"`
	}
	app.do("GET", fmt.Sprintf("/tasks/%d", taskID), nil, &task)
	if task.Status != "failed" {
		t.Fatalf("任务应失败，实际 %s", task.Status)
	}
	if task.Progress >= 100 {
		t.Fatalf("失败任务的进度不应为 100，实际 %d", task.Progress)
	}

	// 3. 删除实例时级联删除关联任务
	if code := app.do("DELETE", fmt.Sprintf("/clusters/%d", clusterID), nil, nil); code != http.StatusOK {
		t.Fatalf("删除实例失败: %d", code)
	}
	if code := app.do("GET", fmt.Sprintf("/tasks/%d", taskID), nil, nil); code != http.StatusNotFound {
		t.Fatalf("关联任务应被级联删除，实际 %d", code)
	}
}

// TestPluginsResponseShape 确保切片字段序列化为 []，避免前端访问 null 数组导致页面白屏。
func TestPluginsResponseShape(t *testing.T) {
	app := newTestApp(t)
	app.login()

	req, err := http.NewRequest(http.MethodGet, app.base+"/plugins", nil)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+app.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("状态码 %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)

	var raw struct {
		Items []struct {
			Versions []map[string]json.RawMessage `json:"versions"`
		} `json:"items"`
	}
	if uerr := json.Unmarshal(body, &raw); uerr != nil {
		t.Fatalf("解析响应失败: %v", uerr)
	}
	if len(raw.Items) != 14 {
		t.Fatalf("期望 14 个插件，实际 %d", len(raw.Items))
	}

	fields := []string{"issues", "topologies", "softwareVersions"}
	for i, item := range raw.Items {
		if len(item.Versions) == 0 {
			t.Fatalf("插件 #%d 没有版本", i)
		}
		for _, ver := range item.Versions {
			for _, field := range fields {
				val, ok := ver[field]
				if !ok {
					t.Fatalf("字段 %s 缺失", field)
				}
				text := string(val)
				if text == "null" || text == "" || text[0] != '[' {
					t.Fatalf("字段 %s 应为 JSON 数组，实际 %s", field, text)
				}
			}
		}
	}
}

// TestDeployAllPlugins 在假执行器下逐个跑通全部插件的完整部署。
func TestDeployAllPlugins(t *testing.T) {
	app := newTestApp(t)
	app.login()

	var pluginsResp struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if code := app.do("GET", "/plugins", nil, &pluginsResp); code != http.StatusOK {
		t.Fatalf("查询插件失败: %d", code)
	}
	if len(pluginsResp.Items) != 14 {
		t.Fatalf("期望加载 14 个插件，实际 %d", len(pluginsResp.Items))
	}

	for _, tc := range deployCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			// 子测试内的失败应归属当前子测试
			prevT := app.t
			app.t = t
			defer func() { app.t = prevT }()

			clusterID := app.createCluster(tc)
			taskID := app.deploy(clusterID, true)

			healthSteps := 0
			for _, s := range app.steps(taskID) {
				if s.Status != "succeeded" && s.Status != "skipped" {
					t.Fatalf("步骤 %s/%s 状态异常: %s（%s）", s.Phase, s.StepID, s.Status, s.Error)
				}
				if strings.HasPrefix(s.StepID, "health-") {
					healthSteps++
				}
			}
			if tc.plugin != "os-baseline" && healthSteps == 0 {
				t.Fatal("verify 阶段应执行 manifest.health 健康检查步骤")
			}

			var logs struct {
				Items  []map[string]any `json:"items"`
				MaxSeq int64            `json:"maxSeq"`
			}
			if code := app.do("GET", fmt.Sprintf("/tasks/%d/logs?limit=50", taskID), nil, &logs); code != http.StatusOK {
				t.Fatalf("查询日志失败: %d", code)
			}
			if len(logs.Items) == 0 {
				t.Fatal("任务日志为空")
			}

			var clusterView struct {
				Cluster struct {
					Status string `json:"status"`
				} `json:"cluster"`
			}
			if code := app.do("GET", fmt.Sprintf("/clusters/%d", clusterID), nil, &clusterView); code != http.StatusOK {
				t.Fatalf("查询实例失败: %d", code)
			}
			if clusterView.Cluster.Status != "running" {
				t.Fatalf("实例状态应为 running，实际 %s", clusterView.Cluster.Status)
			}

			var detail struct {
				Health *struct {
					Status  string         `json:"status"`
					Summary map[string]int `json:"summary"`
					Checks  []any          `json:"checks"`
				} `json:"health"`
			}
			if code := app.do("GET", fmt.Sprintf("/clusters/%d", clusterID), nil, &detail); code != http.StatusOK {
				t.Fatalf("查询实例健康快照失败: %d", code)
			}
			if tc.plugin != "os-baseline" {
				if detail.Health == nil || len(detail.Health.Checks) == 0 {
					t.Fatalf("实例应包含最近一次健康校验快照，实际 %+v", detail.Health)
				}
				if detail.Health.Status != "passed" || detail.Health.Summary["failed"] != 0 {
					t.Fatalf("健康快照应全部通过，实际 %+v", detail.Health.Summary)
				}
			}

			if tc.verifyIdempotent {
				second := app.deploy(clusterID, true)
				already := 0
				for _, s := range app.steps(second) {
					if s.SkipReason == "already_done" {
						already++
					}
				}
				if already == 0 {
					t.Fatal("重复部署应出现 already_done 的步骤")
				}
				t.Logf("重复部署已完成，幂等跳过 %d 个步骤", already)
			}
		})
	}
}
