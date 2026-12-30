# 04 数据模型、API 协议与控制台规范

> 本文定义平台的数据持久化结构、对外 HTTP/WebSocket 契约，以及控制台的页面与表单规范。
> 前端实现以 Ant Design 5 为基础，视觉规则按"数据密集型运维控制台"设计系统执行（§7）。

---

# 第一部分：数据模型

## 1. 建模约定

| 约定 | 说明 |
| --- | --- |
| 主键 | 自增 `uint64`，字段名 `id` |
| 时间 | 统一 UTC 存储，`created_at` / `updated_at` 自动维护；API 输出 RFC3339 |
| 软删除 | 仅 `hosts`（`disabled`）、`plugins`（`status=removed`）需要；其余物理删除并级联 |
| JSON 字段 | SQLite 用 `TEXT`，MySQL 用 `JSON`；GORM 自定义类型 `types.JSON` 统一读写 |
| 枚举 | 存字符串（可读、可排查），应用层校验 |
| 命名 | 表名复数下划线；索引 `idx_<table>_<cols>`；唯一索引 `uk_<table>_<cols>` |
| 迁移 | GORM `AutoMigrate`，仅允许新增表/列/索引；删改列必须走独立迁移脚本 |

## 2. 表结构

### 2.1 users

```sql
CREATE TABLE users (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  username      VARCHAR(64)  NOT NULL,
  password_hash VARCHAR(255) NOT NULL,      -- bcrypt(cost=10)
  display_name  VARCHAR(64)  NOT NULL,
  role          VARCHAR(16)  NOT NULL,      -- admin | operator | viewer
  status        VARCHAR(16)  NOT NULL DEFAULT 'active', -- active | disabled
  last_login_at DATETIME,
  created_at    DATETIME NOT NULL,
  updated_at    DATETIME NOT NULL,
  CONSTRAINT uk_users_username UNIQUE (username)
);
```

### 2.2 credentials

```sql
CREATE TABLE credentials (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  name              VARCHAR(64) NOT NULL,
  type              VARCHAR(16) NOT NULL,   -- password | ssh_key
  username          VARCHAR(64) NOT NULL,
  secret_enc        BLOB        NOT NULL,   -- nonce||ciphertext||tag
  sudo_password_enc BLOB,
  passphrase_enc    BLOB,
  key_id            VARCHAR(32) NOT NULL DEFAULT 'v1',
  fingerprint       VARCHAR(128),           -- SHA256:xxxx（ssh_key）
  created_by        BIGINT,
  created_at        DATETIME NOT NULL,
  updated_at        DATETIME NOT NULL,
  CONSTRAINT uk_credentials_name UNIQUE (name)
);
```

### 2.3 hosts

```sql
CREATE TABLE hosts (
  id                 INTEGER PRIMARY KEY AUTOINCREMENT,
  name               VARCHAR(64) NOT NULL,
  hostname           VARCHAR(128),
  ip                 VARCHAR(45) NOT NULL,
  ssh_port           INTEGER NOT NULL DEFAULT 22,
  ssh_user           VARCHAR(64) NOT NULL DEFAULT 'root',
  credential_id      BIGINT NOT NULL REFERENCES credentials(id),
  sudo_mode          VARCHAR(16) NOT NULL DEFAULT 'nopasswd', -- nopasswd|password|root
  known_hosts_policy VARCHAR(16) NOT NULL DEFAULT 'tofu',
  labels             TEXT,                  -- {"env":"prod","idc":"bj-a"}
  status             VARCHAR(16) NOT NULL DEFAULT 'unknown',  -- unknown|reachable|unreachable
  facts_json         TEXT,                  -- 最近一次 facts 快照
  last_probe_at      DATETIME,
  last_error         VARCHAR(512),
  disabled           BOOLEAN NOT NULL DEFAULT 0,
  note               VARCHAR(255),
  created_at         DATETIME NOT NULL,
  updated_at         DATETIME NOT NULL,
  CONSTRAINT uk_hosts_ip UNIQUE (ip)
);
CREATE INDEX idx_hosts_status ON hosts(status);
CREATE INDEX idx_hosts_disabled ON hosts(disabled);
```

### 2.4 known_hosts

```sql
CREATE TABLE known_hosts (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  host_id     BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
  key_type    VARCHAR(32) NOT NULL,      -- ssh-ed25519 / rsa-sha2-256
  fingerprint VARCHAR(128) NOT NULL,     -- SHA256:base64
  public_key  TEXT NOT NULL,
  created_at  DATETIME NOT NULL,
  CONSTRAINT uk_known_hosts UNIQUE (host_id, key_type)
);
```

### 2.5 plugins

```sql
CREATE TABLE plugins (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  name         VARCHAR(64) NOT NULL,      -- metadata.name
  version      VARCHAR(32) NOT NULL,      -- metadata.version
  api_version  VARCHAR(32) NOT NULL,
  display_name VARCHAR(128) NOT NULL,
  category     VARCHAR(32) NOT NULL,
  path         VARCHAR(512) NOT NULL,     -- 绝对路径
  manifest_hash VARCHAR(64) NOT NULL,     -- sha256(manifest.yaml)
  status       VARCHAR(16) NOT NULL,      -- loaded|invalid|incompatible|untrusted|removed
  error_json   TEXT,                      -- [{path,message,severity}]
  software_versions TEXT,                 -- ["7.2.5","7.0.15"]
  topologies   TEXT,                      -- [{name,displayName,nodeMin,nodeMax}]
  loaded_at    DATETIME,
  created_at   DATETIME NOT NULL,
  updated_at   DATETIME NOT NULL,
  CONSTRAINT uk_plugins_name_version UNIQUE (name, version)
);
CREATE INDEX idx_plugins_status ON plugins(status);
```

### 2.6 clusters

```sql
CREATE TABLE clusters (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  name             VARCHAR(64) NOT NULL,
  plugin_name      VARCHAR(64) NOT NULL,
  plugin_version   VARCHAR(32) NOT NULL,
  topology         VARCHAR(32) NOT NULL,
  software_version VARCHAR(32) NOT NULL,
  params_json      TEXT NOT NULL,        -- 明文参数（secret 字段单独加密）
  secret_params_enc BLOB,                -- secret 参数加密存储
  node_count       INTEGER NOT NULL,
  status           VARCHAR(16) NOT NULL, -- draft|deploying|running|failed|partial|stopped
  last_task_id     BIGINT,
  health_json      TEXT,                 -- 最近一次 verify/健康校验快照（按检查项汇总）
  health_at        DATETIME,             -- 健康快照写入时间
  created_by       BIGINT NOT NULL,
  created_at       DATETIME NOT NULL,
  updated_at       DATETIME NOT NULL,
  CONSTRAINT uk_clusters_name UNIQUE (name)
);
CREATE INDEX idx_clusters_plugin ON clusters(plugin_name, plugin_version);
CREATE INDEX idx_clusters_status ON clusters(status);
```

**`clusters.status` 语义**（与任务状态解耦）：

| 值 | 含义 |
| --- | --- |
| `draft` | 已创建未部署 |
| `deploying` | 有正在执行的 deploy/retry 任务 |
| `running` | 最近一次 verify 全部通过 |
| `failed` | 最近任务失败且 verify 未通过 |
| `partial` | 部分节点可用 |
| `stopped` | 人工标记停止（本期仅展示） |

### 2.7 cluster_nodes

```sql
CREATE TABLE cluster_nodes (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  cluster_id  BIGINT NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
  host_id     BIGINT NOT NULL REFERENCES hosts(id),
  node_index  INTEGER NOT NULL,          -- 0 基，0 为主节点
  role        VARCHAR(32) NOT NULL,      -- 主角色
  roles_json  TEXT,                      -- ["master","sentinel"]
  status      VARCHAR(16) NOT NULL DEFAULT 'pending',
  created_at  DATETIME NOT NULL,
  CONSTRAINT uk_cluster_nodes_index UNIQUE (cluster_id, node_index),
  CONSTRAINT uk_cluster_nodes_host UNIQUE (cluster_id, host_id)
);
CREATE INDEX idx_cluster_nodes_host ON cluster_nodes(host_id);
```

> **健康快照**（`GET /clusters/{id}` 的 `health` 字段，由 `verify` 阶段执行 `manifest.health` 后写入）：
>
> ```jsonc
> {
>   "taskId": 42, "updatedAt": "2026-12-28T06:00:00Z", "status": "passed",   // passed | warning | failed
>   "summary": {"total": 3, "passed": 3, "failed": 0, "warning": 0, "skipped": 0},
>   "checks": [{"id": "redis-ping", "name": "健康检查: PING 探活", "severity": "critical",
>               "host": "10.0.0.11", "hostId": 7, "hostName": "node1", "nodeIndex": 0,
>               "status": "passed", "message": "", "durationMs": 120}]
> }
> ```

### 2.8 tasks

```sql
CREATE TABLE tasks (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  cluster_id       BIGINT NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
  type             VARCHAR(16) NOT NULL,   -- deploy|verify|retry
  status           VARCHAR(16) NOT NULL,   -- pending|running|canceling|succeeded|partial|failed|canceled
  phase            VARCHAR(16),            -- 当前阶段
  progress         INTEGER NOT NULL DEFAULT 0,  -- 0-100
  plan_snapshot    BLOB NOT NULL,          -- 生成后的 Plan（JSON，gzip）
  context_snapshot BLOB,                   -- 失败时写入：备份路径、已创建目录等
  parent_task_id   BIGINT,
  resume_from_json TEXT,                   -- {phase,step,onlyFailedNodes}
  error_code       VARCHAR(64),
  error_message    VARCHAR(1024),
  operator_id      BIGINT NOT NULL,
  created_at       DATETIME NOT NULL,
  started_at       DATETIME,
  finished_at      DATETIME,
  CONSTRAINT fk_tasks_cluster FOREIGN KEY (cluster_id) REFERENCES clusters(id)
);
CREATE INDEX idx_tasks_cluster ON tasks(cluster_id, created_at DESC);
CREATE INDEX idx_tasks_status ON tasks(status);
```

### 2.9 step_executions

```sql
CREATE TABLE step_executions (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id       BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  phase         VARCHAR(16) NOT NULL,
  step_id       VARCHAR(64) NOT NULL,
  step_name     VARCHAR(128) NOT NULL,
  host_id       BIGINT NOT NULL,
  node_index    INTEGER NOT NULL,
  status        VARCHAR(16) NOT NULL,      -- pending|running|retrying|succeeded|failed|skipped|canceled
  skip_reason   VARCHAR(32),               -- condition_false|already_done|carried_over|upstream_failed
  attempt       INTEGER NOT NULL DEFAULT 0,
  exit_code     INTEGER,
  error_code    VARCHAR(64),
  error_message VARCHAR(1024),
  started_at    DATETIME,
  finished_at   DATETIME,
  duration_ms   INTEGER,
  CONSTRAINT uk_step_exec UNIQUE (task_id, step_id, host_id)
);
CREATE INDEX idx_step_exec_task ON step_executions(task_id, phase);
CREATE INDEX idx_step_exec_status ON step_executions(task_id, status);
```

### 2.10 task_logs

```sql
CREATE TABLE task_logs (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id      BIGINT NOT NULL,
  step_exec_id BIGINT,
  host_id      BIGINT,
  seq          BIGINT NOT NULL,          -- 任务内单调递增，用于补拉与缺口检测
  ts           DATETIME NOT NULL,
  level        VARCHAR(8) NOT NULL,      -- trace|debug|info|warn|error
  stream       VARCHAR(8),               -- stdout|stderr|platform
  line         TEXT NOT NULL             -- 已脱敏、单行 ≤ 8KB
);
CREATE INDEX idx_task_logs_seq ON task_logs(task_id, seq);
CREATE INDEX idx_task_logs_host ON task_logs(task_id, host_id, id);
```

**清理策略**：任务创建超过 `log.retentionDays`（默认 30）后按批次删除；单任务日志超过 `log.maxTaskLogBytes`（2MB）后仅保留首尾各 200KB 与全部 `warn/error`。

### 2.11 audit_logs

```sql
CREATE TABLE audit_logs (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  actor_id    BIGINT,
  actor_name  VARCHAR(64) NOT NULL,
  action      VARCHAR(64) NOT NULL,   -- host.create / plugin.reload / task.create / command.exec ...
  target_type VARCHAR(32),
  target_id   VARCHAR(64),
  detail_json TEXT,
  ip          VARCHAR(45),
  request_id  VARCHAR(64),
  created_at  DATETIME NOT NULL
);
CREATE INDEX idx_audit_created ON audit_logs(created_at DESC);
CREATE INDEX idx_audit_action ON audit_logs(action);
```

### 2.12 settings

```sql
CREATE TABLE settings (
  key        VARCHAR(64) PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at DATETIME NOT NULL
);
```

存放：`bootstrap.completed`、`log.retentionDays`、`danger.confirmedPlugins` 等运行时可调项。

## 3. 枚举总表（前后端共享契约）

| 枚举 | 取值 |
| --- | --- |
| `TaskStatus` | `pending` `running` `canceling` `succeeded` `partial` `failed` `canceled` |
| `StepStatus` | `pending` `running` `retrying` `succeeded` `failed` `skipped` `canceled` |
| `Phase` | `precheck` `baseline` `install` `configure` `start` `cluster` `verify` |
| `SkipReason` | `condition_false` `already_done` `carried_over` `upstream_failed` `not_applicable` |
| `ClusterStatus` | `draft` `deploying` `running` `failed` `partial` `stopped` |
| `PluginStatus` | `loaded` `invalid` `incompatible` `untrusted` `removed` |
| `HostStatus` | `unknown` `reachable` `unreachable` |
| `Severity` | `critical` `warning` |
| `Role` | `admin` `operator` `viewer` |

---

# 第二部分：HTTP API

## 4. 通用约定

### 4.1 基础

| 项 | 约定 |
| --- | --- |
| Base URL | `/api/v1` |
| 认证 | `Authorization: Bearer <jwt>`（`/auth/login`、`/healthz`、`/readyz`、`/metrics` 除外） |
| 内容类型 | `application/json; charset=utf-8` |
| 时间 | RFC3339，带时区 |
| 命名 | 请求/响应字段 `camelCase` |
| 分页 | `?page=1&pageSize=20`（`pageSize` ≤ 100） |
| 排序 | `?sort=createdAt:desc`（白名单字段） |
| 过滤 | 显式参数，如 `?status=failed&pluginName=redis` |
| 幂等 | 创建类接口支持 `Idempotency-Key` 头（10 分钟内同 key 返回首次结果） |

### 4.2 响应格式

成功（无分页）：

```json
{ "id": 12, "name": "prod-redis", "status": "draft" }
```

成功（分页）：

```json
{ "items": [ ... ], "total": 137, "page": 1, "pageSize": 20 }
```

失败：

```json
{
  "error": {
    "code": "host_unreachable",
    "message": "主机 10.0.0.11 认证失败",
    "details": [{ "field": "credentialId", "reason": "permission denied (publickey)" }],
    "requestId": "b1f2c3d4"
  }
}
```

### 4.3 错误码

| HTTP | code | 场景 |
| --- | --- | --- |
| 400 | `invalid_param` | 请求体/查询参数校验失败 |
| 400 | `invalid_expression` | 表达式语法错误（来自插件） |
| 401 | `unauthenticated` | 未带 token |
| 401 | `token_expired` | 过期 |
| 403 | `forbidden` | 角色不足 |
| 404 | `not_found` | 资源不存在 |
| 404 | `plugin_not_found` | 插件/版本不存在 |
| 409 | `conflict` | 唯一键冲突（主机 IP、集群名） |
| 409 | `cluster_busy` | 该集群有运行中任务 |
| 409 | `host_in_use` | 主机被集群引用 |
| 422 | `plan_invalid` | 拓扑/参数/端口校验失败（`details` 给出全部问题） |
| 422 | `plugin_invalid` | 插件状态非 `loaded` |
| 502 | `host_unreachable` | SSH 连接失败 |
| 502 | `host_auth_failed` | 认证失败 |
| 504 | `host_timeout` | 连接/命令超时 |
| 500 | `internal_error` | 兜底 |

## 5. 接口清单

### 5.1 认证

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/auth/login` | 用户名密码换 token |
| POST | `/auth/logout` | 客户端丢弃 token（服务端记录登出时间） |
| GET | `/auth/me` | 当前用户与权限 |
| POST | `/auth/password` | 修改自己的密码（任意登录用户） |
| GET | `/users` | 用户列表（admin） |
| POST | `/users` | 创建用户（admin） |
| PATCH | `/users/:id` | 修改显示名 / 角色 / 状态（admin） |
| POST | `/users/:id/password` | 重置指定用户密码（admin） |

> 账号管理语义：`PATCH /users/:id` 的三个字段均为可选，传 `status: "disabled"` 即禁用、`"active"` 即启用；
> 角色变更与启停**即时生效**——`AuthRequired` 每次请求都会读取库中的状态与角色，禁用后已签发的 token 在下次请求即返回 403。
> 护栏：不能禁用或降级自己；操作者不是唯一启用的管理员时才能降级/禁用其他管理员。

```jsonc
// POST /auth/login
{ "username": "admin", "password": "******" }
// 200
{ "token": "eyJ...", "expiresAt": "2026-11-28T18:00:00+08:00",
  "user": { "id": 1, "username": "admin", "displayName": "管理员", "role": "admin" } }
```

### 5.2 主机

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/hosts` | 列表，支持 `status`、`label`、`keyword` |
| POST | `/hosts` | 新增 |
| GET | `/hosts/{id}` | 详情（含最近 facts 摘要） |
| PATCH | `/hosts/{id}` | 更新 |
| DELETE | `/hosts/{id}` | 删除（被引用则 409） |
| POST | `/hosts/test` | 未保存前测试连通性 |
| POST | `/hosts/{id}/probe` | 连通性测试 + facts 采集（同步，≤ 30s） |
| POST | `/hosts/batch-probe` | 批量探测，返回 `jobId`（异步，进度走 WS） |
| POST | `/hosts/import` | CSV 导入（`multipart/form-data`） |
| POST | `/hosts/{id}/reset-fingerprint` | 重置主机密钥指纹 |

```jsonc
// POST /hosts
{
  "name": "redis-01", "ip": "10.0.0.11", "sshPort": 22, "sshUser": "root",
  "credentialId": 3, "sudoMode": "nopasswd",
  "labels": { "env": "prod", "idc": "bj-a" }, "note": "哨兵主节点"
}

// POST /hosts/{id}/probe → 200
{
  "status": "reachable",
  "facts": {
    "os": { "family": "rhel", "id": "rocky", "versionId": "9.3", "prettyName": "Rocky Linux 9.3" },
    "kernel": "5.14.0-362.el9.x86_64", "arch": "amd64",
    "hostname": "redis-01", "cpuCores": 8, "memTotalMB": 15884,
    "diskAvailGB": { "/": 42, "/var": 38, "/data": 190 },
    "selinux": "enforcing", "swapEnabled": true,
    "ulimits": { "nofile": 1024, "nproc": 63488 },
    "timezone": "Asia/Shanghai", "timeSynced": true, "initSystem": "systemd"
  },
  "warnings": ["SELinux 处于 enforcing", "swap 已启用", "nofile=1024 偏低"]
}
```

### 5.3 凭据

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/credentials` | 列表（不含密文，返回 `hasSecret`、`fingerprint`） |
| POST | `/credentials` | 新增 |
| PATCH | `/credentials/{id}` | 更新（`secret` 为空表示不修改） |
| DELETE | `/credentials/{id}` | 删除（被引用则 409） |
| POST | `/credentials/{id}/verify` | 用该凭据测试指定主机 |

### 5.4 插件

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/plugins` | 列表，按 `name` 聚合，含各版本与状态 |
| GET | `/plugins/{name}/{version}` | 完整清单（`manifest` + 校验结果） |
| GET | `/plugins/{name}/{version}/params-schema` | 参数 Schema（前端渲染表单用） |
| GET | `/plugins/{name}/{version}/topologies` | 拓扑与角色（用于节点分配 UI） |
| POST | `/plugins/reload` | 重新扫描目录（`{"path":"redis"}` 可选，缺省全量） |
| POST | `/plugins/{name}/{version}/disable` | 禁用（不可新建集群） |
| GET | `/plugins/{name}/{version}/artifacts` | 安装包缓存状态与校验结果 |

```jsonc
// GET /plugins  → 200
{
  "items": [
    {
      "name": "redis", "latestVersion": "1.0.0",
      "displayName": "Redis", "category": "cache",
      "versions": [
        { "version": "1.0.0", "status": "loaded",
          "softwareVersions": ["7.2.5", "7.0.15"],
          "topologies": [
            { "name": "standalone", "displayName": "单机", "nodeMin": 1, "nodeMax": 1 },
            { "name": "sentinel", "displayName": "主从 + 哨兵", "nodeMin": 3, "nodeMax": 9 }
          ],
          "loadedAt": "2026-11-28T09:00:00+08:00" }
      ]
    }
  ],
  "total": 5, "page": 1, "pageSize": 20
}
```

### 5.5 集群

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/clusters` | 列表（`status`、`pluginName`、`keyword`） |
| POST | `/clusters` | 创建（`dryRun=true` 仅校验，不落库） |
| PATCH | `/clusters/{id}` | 修改参数（仅参数可变；`dryRun=true` 仅校验；参数传 `******` 表示保留原敏感值） |
| GET | `/clusters/{id}` | 详情（含节点、最近任务、健康快照 `health`） |
| GET | `/clusters/{id}/params/reveal` | 编辑页回显：解密已保存的敏感参数，仅返回 `secret` 字段（需 admin/operator） |
| DELETE | `/clusters/{id}` | 删除（有运行中任务 409） |
| GET | `/clusters/{id}/plan` | 预览执行计划（阶段 → 步骤 → 主机，含将执行的命令摘要） |
| GET | `/clusters/{id}/nodes` | 节点与角色 |

```jsonc
// POST /clusters?dryRun=true
{
  "name": "prod-redis",
  "pluginName": "redis", "pluginVersion": "1.0.0",
  "topology": "sentinel", "softwareVersion": "7.2.5",
  "nodes": [ { "hostId": 7, "role": "master" },
             { "hostId": 8, "role": "replica" },
             { "hostId": 9, "role": "sentinel" } ],
  "params": {
    "installDir": "/opt/redis", "dataDir": "/data/redis", "password": "S3cure#2026",
    "sentinelQuorum": 2
  }
}

// 422 plan_invalid
{
  "error": {
    "code": "plan_invalid",
    "message": "部署计划校验未通过",
    "details": [
      { "field": "nodes[2].role", "reason": "角色 sentinel 至少需要 3 个节点，当前 1 个" },
      { "field": "params.password", "reason": "长度不得小于 8" },
      { "field": "nodes", "reason": "主机 10.0.0.13 端口 6379 已被 redis-server 占用" }
    ],
    "requestId": "a7c1"
  }
}
```

### 5.6 任务

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/clusters/{id}/tasks` | 创建任务（`type=deploy\|verify\|retry`） |
| GET | `/tasks` | 列表（`clusterId`、`status`、`type`） |
| GET | `/tasks/{id}` | 详情（阶段进度、步骤汇总、错误）；失败/取消任务附带解析后的 `contextSnapshot`（备份、已创建目录、已启动服务、已渲染文件） |
| GET | `/tasks/{id}/steps` | 步骤执行明细（可按 `phase`、`status`、`hostId` 过滤） |
| GET | `/tasks/{id}/logs` | 日志补拉（`afterSeq`、`hostId`、`level`，`limit` ≤ 1000） |
| POST | `/tasks/{id}/cancel` | 取消（协作式） |
| POST | `/tasks/{id}/retry` | 续跑（生成子任务） |
| DELETE | `/tasks/{id}` | 删除已结束任务（级联删除步骤与日志；运行中返回 409） |
| GET | `/tasks/{id}/diagnostics` | 导出诊断 JSON |
| GET | `/tasks/{id}/commands` | 该任务执行过的远端命令清单（审计视图） |

```jsonc
// POST /clusters/12/tasks
{ "type": "deploy", "force": true, "confirmDangerous": true, "operatorNote": "强制重新部署" }
// 202
{ "taskId": 102, "status": "pending", "streamUrl": "/api/v1/tasks/102/stream" }

// POST /tasks/102/retry
{ "resumeFrom": { "phase": "cluster", "step": "redis-replicaof" }, "onlyFailedNodes": true, "force": true }
```

`force=true` 时任务忽略所有步骤的 `check` 幂等探测，重新执行动作；前端实例详情页的「强制部署」按钮会传该参数。

### 5.7 系统

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/system/info` | 版本、启动时间、DB 类型、插件数 |
| GET | `/system/settings` | 可调项 |
| PATCH | `/system/settings` | 更新（admin） |
| GET | `/audit-logs` | 审计查询（时间范围、actor、action） |
| GET | `/healthz` `/readyz` | 存活/就绪（无鉴权） |
| GET | `/metrics` | Prometheus 指标（无鉴权，建议网络层限制） |

---

# 第三部分：WebSocket 协议

## 6.1 连接

```
ws://<host>/api/v1/tasks/{taskId}/stream?token=<jwt>&afterSeq=<n>
```

- 浏览器 WebSocket 无法设置 Header，token 走 query（仅此端点接受 query token），服务端校验后立即从 URL 中剔除记录，不写访问日志原文。
- 握手校验：token 有效 + 对该集群有读权限；否则 `403` 关闭。
- 子协议：`mwdeploy.task.v1`（`Sec-WebSocket-Protocol`），便于未来多版本共存。

## 6.2 帧格式

服务端 → 客户端，统一信封：

```jsonc
{
  "v": 1,
  "type": "log",          // task.status | phase.status | step.status | log | heartbeat | error
  "seq": 88421,           // 任务内单调递增
  "taskId": 102,
  "ts": "2026-11-28T10:21:33.412+08:00",
  "data": { }
}
```

各类型 `data`：

| type | data |
| --- | --- |
| `task.status` | `{status, phase, progress, hostStats:{ok,fail,skip}, errorCode?}` |
| `phase.status` | `{phase, status:"running\|succeeded\|failed", startedAt, finishedAt?, hostStats}` |
| `step.status` | `{stepExecId, stepId, stepName, phase, hostId, nodeIndex, status, attempt, exitCode?, durationMs?, skipReason?}` |
| `log` | `{stepExecId?, hostId?, level, stream:"stdout\|stderr\|platform", line}` |
| `heartbeat` | `{serverTime}`（15s 一次） |
| `error` | `{code, message}`（随后服务端关闭连接） |

客户端 → 服务端仅两类控制帧（文本 JSON）：

```jsonc
{ "type": "subscribe", "hostId": 8 }        // 只接收该主机日志（null 表示全部）
{ "type": "ping" }                          // 客户端保活，服务端回 pong 帧
```

## 6.3 可靠性与补拉

| 场景 | 行为 |
| --- | --- |
| 慢消费 | 服务端每连接缓冲 1024 帧，满则对 `log` 帧丢弃并发送 `{type:"error",data:{code:"slow_consumer"}}`，客户端降级为分批补拉 |
| 断线 | 客户端 2s 后重连，携带 `afterSeq`；服务端从内存 ring buffer（2000 条）回放 |
| 缺口 | 客户端检测 `seq` 跳变，调用 `GET /tasks/{id}/logs?afterSeq=` 补齐 |
| 任务结束 | 服务端发送终态 `task.status` 后 10s 关闭；客户端收到即停止重连 |
| 重连上限 | 指数退避 2s → 30s，超过 10 次停止并提示手动刷新 |

## 6.4 批量探测进度

`POST /hosts/batch-probe` 返回 `jobId`，通过 `ws://.../jobs/{jobId}/stream` 推送同构帧（`type=job.progress`，`data:{done,total,currentHost,status}`）。

---

# 第四部分：控制台规范

## 7. 设计系统

依据"数据密集型运维控制台"风格：信息密度优先、去装饰、强筛选、可下钻。

### 7.1 设计令牌

| 角色 | 值 | 用途 |
| --- | --- | --- |
| Primary | `#1E40AF` | 主按钮、选中态、链接 |
| PrimaryHover | `#1D4ED8` | 悬停 |
| Secondary | `#3B82F6` | 次级强调、进度 |
| Accent | `#F59E0B` | 危险确认、待处理提示、CTA |
| Background | `#F8FAFC` | 页面底色 |
| Surface | `#FFFFFF` | 卡片/表格 |
| Border | `#E2E8F0` | 分隔线、卡片描边 |
| TextPrimary | `#1E3A8A`（标题）/ `#0F172A`（正文） | 正文对比度 ≥ 4.5:1 |
| TextMuted | `#475569` | 次要说明（不低于此） |
| Success | `#15803D` | 成功 |
| Warning | `#B45309` | 警告 |
| Danger | `#B91C1C` | 失败 |
| Info | `#2563EB` | 运行中 |

字体：正文 `Fira Sans`，数字/日志/代码 `Fira Code`（等宽对齐端口、耗时、IP）。

间距：4 的倍数；表格行高 40px（紧凑 32px 可切换）；卡片圆角 6px；阴影仅用于浮层，不用大面积投影。

### 7.2 Ant Design 主题映射

```ts
// web/src/theme.ts
export const theme = {
  token: {
    colorPrimary: '#1E40AF',
    colorInfo: '#2563EB',
    colorSuccess: '#15803D',
    colorWarning: '#B45309',
    colorError: '#B91C1C',
    colorBgLayout: '#F8FAFC',
    colorBorderSecondary: '#E2E8F0',
    colorText: '#0F172A',
    colorTextSecondary: '#475569',
    fontFamily: '"Fira Sans", -apple-system, "Segoe UI", sans-serif',
    fontFamilyCode: '"Fira Code", ui-monospace, monospace',
    borderRadius: 6,
    controlHeight: 32,
  },
  components: {
    Table: { headerBg: '#F1F5F9', rowHoverBg: '#EFF6FF', cellPaddingBlockSM: 8 },
    Layout: { siderBg: '#0F172A', bodyBg: '#F8FAFC' },
    Menu: { darkItemSelectedBg: '#1E40AF' },
  },
};
```

### 7.3 禁用项

- 不使用 emoji 作为图标，统一 `lucide-react`（24×24 viewBox，尺寸 16/20/24）。
- 不使用渐变、玻璃拟态、装饰插画；不使用骨架屏超过 3 个占位块。
- 不用纯颜色区分状态，必须"颜色 + 图标 + 文案"三重编码。

## 8. 信息架构

```text
/                        概览
/hosts                   主机列表
/hosts/:id               主机详情
/catalog                 中间件目录（插件市场）
/catalog/:plugin/:ver    插件详情（拓扑、参数、健康检查、校验结果）
/clusters                部署实例列表
/clusters/new            创建部署向导
/clusters/:id            实例详情（概览 / 节点 / 任务 / 配置 / 健康）
/clusters/:id/edit       修改参数（复用创建向导，回填原配置与参数）
/tasks                   任务列表
/tasks/:id               任务详情（时间线 + 步骤 + 日志）
/plugins                 插件管理（加载状态、重载、错误详情）
/settings                系统设置（用户、凭据、审计、全局参数）
/login                   登录
```

**布局**：左侧固定 220px 深色导航（`#0F172A`）+ 顶部 56px 面包屑与全局操作条 + 内容区最大宽 1600px（数据页可全宽）。移动端（<768px）收为抽屉导航，仅支持查看与取消任务。

## 9. 页面规格

### 9.1 概览 `/`

| 区块 | 内容 |
| --- | --- |
| KPI 卡片行（4 列） | 中间件实例数、运行中任务、失败实例数、在线主机数；失败实例按集群状态统计，续跑成功后会自动减少 |
| 进行中任务 | 表格：集群、类型、阶段、进度条、开始时间、操作（查看/取消） |
| 最近失败 | 列表：集群、阶段、步骤、错误摘要、跳转 |
| 插件健康 | 若有 `invalid/incompatible` 插件，顶部琥珀色警告条，带"查看原因" |

空状态：无主机时显示主操作"添加主机"与"导入 CSV"两个按钮，不显示空白图表。

### 9.2 主机列表 `/hosts`

- 顶部筛选：关键字、状态、标签（多选）、凭据。
- 表格列：名称（可点）、IP、SSH 用户、状态标签、OS、规格（vCPU/内存）、最后探测、操作。
- 批量操作条：探测、打标签、删除（选中后浮现，显示已选数量）。
- 行内状态使用 `Badge` + 图标 + 文案（如 `● 可达` / `▲ 未探测` / `✕ 不可达`）。
- 探测中：行内按钮转 loading，成功后就地刷新该行，不整表刷新。

### 9.3 创建部署向导 `/clusters/new`

四步，顶部 `Steps` 组件；每步可回退且保留已填内容。

| 步骤 | 内容 | 校验 |
| --- | --- | --- |
| 1 选择中间件 | 卡片网格（图标 + 名称 + 分类 + 版本下拉 + 拓扑单选）；不可用插件置灰并显示原因 | 必须选 `loaded` 状态插件 |
| 2 选择主机与角色 | 左侧主机池（按标签筛选，显示已用/规格），右侧角色槽位（每个角色一个拖拽区）；支持"自动分配"按钮 | 节点数 ∈ nodeRange；角色 min/max；同集群主机不可重复；主机 `reachable` |
| 3 配置参数 | 由 Schema 渲染（§10），分组 Tab 或折叠面板；顶部显示拓扑说明与端口清单 | 失焦校验 + 提交全量校验 |
| 4 确认 | 变更预览：将创建的目录、将修改的系统配置（SELinux/swap/ulimit）、将开放的端口、将执行的阶段列表；危险项琥珀色标注；需勾选"我已知悉将在 N 台主机上修改系统配置" | 二次确认 |

底部操作栏固定：`上一步` / `下一步`（主按钮）/ `取消`。第 4 步主按钮文案为"开始部署"，点击后按钮 loading 并跳转任务页。

### 9.4 实例详情 `/clusters/:id`

Tab：`概览`（节点拓扑图、状态、关键参数、最近任务）、`节点`（角色、IP、状态、端口）、`任务`（历史列表）、`配置`（当前参数，敏感项脱敏）、`健康`（最近一次 verify 结果，按检查项列出）。

「修改参数」跳转 `/clusters/:id/edit`，复用创建向导：中间件、插件版本、软件版本、拓扑与主机按实例现状回填并锁定，仅参数可改；已保存的敏感参数（如密码）经 `/clusters/{id}/params/reveal` 解密后填入输入框，点击眼睛可直接查看原密码。

节点拓扑图使用 React Flow，主节点实心，其他节点描边；边表示复制/集群关系；节点状态用边框色 + 角标。

### 9.5 任务详情 `/tasks/:id`

三栏（≥1280px）/ 上下布局（<1280px）：

```text
┌────────────── 任务头部 ──────────────┐
│ 状态 · 集群 · 类型 · 耗时 · 操作按钮  │
├──────── 阶段时间线 ────────┬─ 步骤表 ─┤
│ ✓ precheck   12s           │ 步骤列表 │
│ ✓ baseline   38s           │ 可筛选   │
│ ● install    running 45%   │ 按主机   │
│ ○ configure                │          │
├────────────────────────────┴─────────┤
│ 日志面板（按主机 Tab，支持全部合并）    │
└──────────────────────────────────────┘
```

- 阶段时间线：每阶段显示图标、状态、耗时、主机统计（`12/12 成功`）。
- 步骤表：`步骤` `阶段` `主机` `状态` `尝试` `耗时`；行展开显示错误与最近 20 行输出；失败行左侧 4px 红色边框。
- 日志面板见 §11。
- 失败时头部显示错误摘要 + `重试失败节点` 主按钮（需 operator 权限）。

### 9.6 插件管理 `/plugins`

表格：插件名、显示名、版本、状态、软件版本数、拓扑数、加载时间、操作（详情/重载/禁用）。

- 状态 `invalid` 展开显示 `error_json` 列表（字段路径 + 原因 + 修复建议）。
- 顶部"重新扫描"按钮；扫描中显示进度与已发现数量。
- 空状态：提示插件目录路径，并提供"如何编写插件"文档链接。

## 10. 参数表单渲染规范

### 10.1 渲染流程

```text
GET /plugins/{name}/{version}/params-schema
  → 解析 schema.properties（按 x-ui.group 分组，按 x-ui.order 排序）
  → 按 §10.2 映射控件
  → 与 cluster/topology 上下文一起求值 x-ui.visibleWhen（联动显隐）
  → 提交前本地 JSON Schema 校验（ajv）+ 服务端二次校验
```

### 10.2 控件映射

| Schema 特征 | 控件 | 说明 |
| --- | --- | --- |
| `type=string` | `Input` | 有 `pattern` 时显示实时提示 |
| `x-ui.widget=password` 或 `secret` | `Input.Password` | 创建时留空；编辑时经 reveal 接口回显原值，点击眼睛可查看；回显失败时留空并提示"已设置则留空表示不修改" |
| `type=string` + `enum` | `Select` | 可搜索（>8 项） |
| `type=integer/number` | `InputNumber` | 带 `min/max/step`，右侧显示 `unit` |
| `type=boolean` | `Switch` | 标签右侧，附 `help` 说明 |
| `x-ui.widget=textarea` | `Input.TextArea` | 自动高度 3–8 行 |
| `x-ui.widget=path` | `Input` + 目录前缀校验 | 提示必须以 `/` 开头 |
| `x-ui.widget=port` | `InputNumber` | 1–65535，与 `ports` 声明比对提示 |
| `x-ui.widget=ip` | `Input` | IPv4 格式校验 |
| `x-ui.widget=kv` | 键值对编辑器 | 用于标签类参数 |
| `type=array` + `items.type=string` | `Select mode=tags` 或动态行 | 视长度选择 |

### 10.3 表单行为

| 规则 | 说明 |
| --- | --- |
| 分组 | 按 `params.groups` 顺序；高级组默认折叠，组标题显示字段数与必填数 |
| 必填 | 标 `*`；`required` 且无 `default` 时不允许留空 |
| 校验时机 | 单字段失焦校验；切换步骤时全量校验并滚动/聚焦首个错误；提交时以服务端结果为准 |
| 错误展示 | 字段下方红字 `帮助文本 + 原因`；不弹全局 Toast 代替字段错误 |
| 联动 | `visibleWhen` 显隐时保留值但提交时剔除隐藏字段（避免服务端收到无关键） |
| 默认值 | Schema `default` 预先填充，用户修改后标记"已修改"可一键重置 |
| 敏感值 | 输入后不进入前端状态持久化（不写 localStorage）；提交后清空内存 |
| 提交反馈 | 按钮 loading + 禁用重复提交；失败保留表单内容并定位错误字段 |

### 10.4 服务端校验顺序

```text
1. JSON Schema 校验        → 422 invalid_param
2. 表达式求值（visibleWhen 忽略、when 在计划期）
3. 拓扑与角色校验           → 422 plan_invalid
4. 端口静态冲突（拓扑内）    → 422 plan_invalid
5. 端口动态冲突（facts）     → 422 plan_invalid
6. 平台兼容与插件状态        → 422 plugin_invalid
```

## 11. 日志面板规范

| 项 | 规范 |
| --- | --- |
| 渲染 | xterm.js，等宽字体，虚拟化滚动，最多保留 20000 行于内存 |
| 配色 | 深色底 `#0B1220`；`stdout` 用 `#E2E8F0`，`stderr` 用 `#FCA5A5`，`platform` 用 `#7DD3FC`，`warn/error` 行左侧 3px 色条 |
| 前缀 | 每行 `HH:mm:ss.SSS [主机名] ` 灰色；主机名按节点分配固定色相（不超过 6 色） |
| 控制 | 自动跟随（默认开，手动上滚即关闭）、清屏、下载（当前过滤结果）、搜索（高亮 + 上下跳转）、按级别过滤 |
| 容量 | 超过 5000 行显示"仅保留最近 5000 行，完整日志请下载"提示 |
| 空/等待 | 未产生日志时显示 `等待执行…` 与脉冲点动画（`prefers-reduced-motion` 时改为静态文字） |
| 性能 | 批量 200ms 合并渲染（`requestAnimationFrame` 内 flush）；断线时顶部黄条提示"日志连接中断，正在重连" |

## 12. 状态与反馈规范

### 12.1 状态视觉

| 状态 | 颜色 | 图标 | 文案（任务） |
| --- | --- | --- | --- |
| pending | `#475569` | `Circle` | 等待中 |
| running | `#2563EB` | `Loader`（旋转） | 执行中 |
| retrying | `#B45309` | `RotateCw` | 重试中（第 n 次） |
| succeeded | `#15803D` | `CheckCircle2` | 成功 |
| partially | `#B45309` | `AlertTriangle` | 部分成功 |
| failed | `#B91C1C` | `XCircle` | 失败 |
| skipped | `#64748B` | `MinusCircle` | 已跳过 |
| canceled | `#475569` | `Ban` | 已取消 |

### 12.2 交互规则

| 规则 | 说明 |
| --- | --- |
| 加载 | >300ms 的异步操作必须给出 loading；列表首次加载用骨架行（3–5 行），不用全屏遮罩 |
| 空状态 | 每个列表/区块必须有空状态：一句说明 + 一个主操作 |
| 错误恢复 | 错误提示必须包含"下一步"：重试按钮、检查项链接或联系管理员 |
| 危险操作 | 删除主机/集群、关闭 SELinux/防火墙：弹窗展示影响范围，要求输入资源名确认；按钮为 `danger` |
| 防重复 | 提交类按钮 loading 期间禁用；任务创建接口配合 `Idempotency-Key` |
| 权限 | 无权限的操作隐藏而非置灰（置灰需提供 tooltip 说明），避免误导 |
| 快捷键 | `g h` 主机、`g c` 集群、`g t` 任务、`/` 聚焦搜索（输入框内不生效） |
| 轮询 | 不使用轮询获取任务状态，统一 WS；WS 不可用时降级为 5s 轮询并提示 |

### 12.3 可访问性与响应式

- 所有图标按钮必须有 `aria-label`；表格支持键盘上下移动与回车下钻。
- 焦点态：2px `#1E40AF` 外描边，`:focus-visible` 才显示。
- 对比度：正文 ≥ 4.5:1，大字 ≥ 3:1；状态色不单独承载语义。
- 断点：1440（三栏）/ 1280（两栏）/ 1024（抽屉导航 + 单栏）/ 768（只读卡片流）。
- 动画：150–300ms，尊重 `prefers-reduced-motion`。

## 13. 前端组件清单（供实现拆分）

| 组件 | 职责 |
| --- | --- |
| `Layout/AppShell` | 侧边导航、面包屑、全局操作条、权限上下文 |
| `HostTable` + `HostProbeButton` | 主机列表、批量探测、行内状态刷新 |
| `PluginCard` / `PluginStatusBadge` | 插件市场卡片与状态 |
| `TopologySelector` / `RoleSlotEditor` | 拓扑选择与角色分配（拖拽 + 自动分配） |
| `SchemaForm` | 核心：Schema → 表单（分组、联动、校验、敏感字段） |
| `PlanPreview` | 变更预览（目录、系统配置、端口、阶段） |
| `PhaseTimeline` | 阶段状态与耗时 |
| `StepTable` | 步骤明细，行展开错误输出 |
| `LogConsole` | xterm 封装，WS 订阅、补拉、搜索、下载 |
| `StatusBadge` | 统一状态编码（颜色 + 图标 + 文案） |
| `DangerConfirm` | 危险操作二次确认（输入名称） |
| `EmptyState` | 统一空状态 |

---

## 14. 前后端契约检查清单

- [ ] 所有枚举值前后端一致（§3 为唯一来源，前端生成 TS 常量）
- [ ] 所有时间字段 RFC3339，前端按浏览器时区显示
- [ ] 分页结构统一 `{items,total,page,pageSize}`
- [ ] 错误结构统一 `{error:{code,message,details,requestId}}`，`details[].field` 可映射到表单字段
- [ ] WS 帧 `seq` 单调递增，补拉接口与 WS 数据一致
- [ ] 敏感字段在 API 响应、日志、审计三处均脱敏
- [ ] 状态色与图标映射集中在 `StatusBadge`，不散落
