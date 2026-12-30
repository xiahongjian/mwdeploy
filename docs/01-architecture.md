# 01 总体架构设计

> 项目代号：**MWDeploy**（Middleware Deployment Platform）
> 文档版本：v0.1（设计阶段）
> 适用读者：后端开发、前端开发、插件（部署包）作者、运维

---

## 1. 文档定位

本文是整个平台的技术总纲，定义分层结构、模块边界、领域模型、执行链路、状态机、并发与安全模型。后续文档在此基础上展开：

| 文档 | 内容 |
| --- | --- |
| 02-plugin-spec.md | 部署包（插件）的目录结构与字段级规范 |
| 03-host-baseline.md | 主机/凭据管理、SSH 执行细节、内置系统基线库 |
| 04-data-model-api.md | 表结构、REST/WebSocket 协议、控制台页面规范 |
| 05-deploy-workflows.md | MySQL InnoDB Cluster、Redis 哨兵等端到端流程 |
| 06-roadmap-risk.md | 实施路线、风险与取舍 |

---

## 2. 设计目标与非目标

### 2.1 目标

| 编号 | 目标 | 可验证标准 |
| --- | --- | --- |
| G1 | 中间件能力全部由插件提供 | 平台源码中不存在 `mysql`/`redis` 等中间件专有逻辑分支；新增中间件只新增目录 |
| G2 | 单机与高可用拓扑同源 | 同一插件内通过 `topologies` 声明差异，共用同一套阶段流水线 |
| G3 | 目标机零预装 | 仅在目标机具备 SSH + sudo 的前提下可完成部署 |
| G4 | 过程可观测 | 任务可下钻到 阶段 → 步骤 → 主机 → 原始输出，日志延迟 ≤ 1s |
| G5 | 失败可续跑 | 从失败步骤重新执行，已完成步骤通过 `check` 探测跳过 |
| G6 | 部署形态简单 | 单二进制（内嵌前端静态资源）+ 单文件元数据库，无外部依赖 |
| G7 | 插件可审可签 | 插件包为纯文本声明，支持摘要校验与签名信任 |

### 2.2 非目标（本期）

- 不做升级 / 回滚 / 卸载 / 备份恢复的执行实现（规范中预留 `reserved` 段，见 02 文档 §9）。
- 不做监控采集与告警（插件可保留 `health` 供手动校验调用）。
- 不做多租户隔离（仅 RBAC 三种角色）。
- 不做容器/K8s 部署编排，仅面向物理机/虚拟机。
- 不在平台上执行业务 SQL、配置变更热更新。

---

## 3. 技术栈与版本基线

| 层次 | 选型 | 说明 |
| --- | --- | --- |
| 语言 | Go 1.23+ | 单二进制交付，`CGO_ENABLED=0` |
| HTTP | Gin v1 | 路由分组、中间件（JWT、RBAC、审计、恢复） |
| 实时推送 | gorilla/websocket | 单向 server → client 事件流 |
| SSH / SFTP | golang.org/x/crypto/ssh + github.com/pkg/sftp | 自建执行器，不依赖 Ansible |
| 模板 | text/template + Masterminds/sprig v3 | 渲染配置模板 |
| 元数据 | GORM v2 + modernc.org/sqlite（默认）/ MySQL 8 驱动 | SQLite 免 CGO，开箱即用 |
| 配置 | spf13/viper | YAML + 环境变量覆盖 |
| 日志 | log/slog | JSON 结构化，可与任务日志分离 |
| 插件热加载 | fsnotify | 目录变更增量失效 |
| 前端 | React 18 + TypeScript + Vite + Ant Design 5 | xterm.js（日志）、React Flow（拓扑，后续） |
| 鉴权 | JWT（HS256）+ RBAC | 角色：admin / operator / viewer |

> 选型原则：**核心链路尽量少依赖**。执行链路只依赖标准库 + ssh/sftp/template，任何第三方框架故障都不影响已有任务继续运行。

---

## 4. 总体架构

### 4.1 分层视图

```mermaid
flowchart TB
    subgraph L1["接入层 internal/api"]
        A1[REST Handler]
        A2[WebSocket Hub]
        A3[中间件: JWT / RBAC / 审计 / 限流 / 恢复]
    end

    subgraph L2["应用层 internal/service"]
        S1[HostService 主机]
        S2[ClusterService 集群实例]
        S3[PluginService 插件]
        S4[TaskService 任务]
        S5[AuthService 认证]
    end

    subgraph L3["领域/引擎层"]
        E1[plugin.Registry 注册表]
        E2[engine.Planner 计划生成]
        E3[engine.Runner 任务执行]
        E4[engine.Vars 变量求值]
        E5[baseline.Library 基线库]
    end

    subgraph L4["基础设施层 internal/infra"]
        I1[executor.SSH 执行器 + 连接池]
        I2[template.Renderer]
        I3[store 仓储 GORM]
        I4[event.Bus 事件总线]
        I5[crypto.Credential 凭据加密]
    end

    T[(元数据库)]
    P[插件目录]
    H[目标主机]

    L1 --> L2 --> L3 --> L4
    I3 --> T
    E1 --> P
    I1 --> H
    L3 --> I4 --> A2
```

### 4.2 模块职责

| 包路径 | 职责 | 禁止事项 |
| --- | --- | --- |
| `internal/api` | 路由、DTO 转换、参数绑定、鉴权、审计埋点 | 不写业务判断、不直接访问 DB |
| `internal/service` | 用例编排、事务边界、领域校验、状态流转入口 | 不拼接远端命令、不做 SSH |
| `internal/plugin` | 扫描插件目录、解析 `manifest.yaml`、JSON Schema 校验、注册表维护、热加载 | 不执行任何远端操作 |
| `internal/engine` | 阶段计划生成、变量求值、步骤调度、条件判断、断言、重试决策、结果聚合 | 不直接持有 SSH 连接 |
| `internal/executor` | SSH 连接池、命令执行、SFTP 上传/下载、facts 采集、sudo 处理 | 不感知中间件语义 |
| `internal/baseline` | 内置系统基线片段（hosts/selinux/swap/ulimit/sysctl/firewalld/chrony/THP） | 不包含中间件业务步骤 |
| `internal/store` | GORM 模型、仓储接口实现、迁移 | 不写业务规则 |
| `internal/ws` | 事件总线、订阅者管理、批量推送、背压策略 | 不做权限判断（由握手阶段完成） |
| `internal/pkg/*` | 通用工具（错误码、脱敏、表达式求值、文件摘要） | 不依赖上层包 |

**依赖方向**：`api → service → engine → executor/store`，禁止反向依赖。`engine` 通过接口依赖 `executor` 与 `store`，便于单测替换为内存实现。

### 4.3 关键运行时对象

| 对象 | 生命周期 | 说明 |
| --- | --- | --- |
| `Registry` | 进程级单例 | 保存 `map[pluginName]map[version]*Plugin`，读写用 `sync.RWMutex` |
| `ExecutorPool` | 进程级单例 | `map[hostID]*sshExecutor`，带空闲回收 |
| `Bus` | 进程级单例 | 每任务一个 `Topic`，订阅者 channel 缓冲 1024 |
| `TaskRunner` | 每任务一个 goroutine | 持有任务上下文（变量、步骤游标、取消函数） |
| `TaskContext` | 每次执行 | 变量快照 + 失败信息 + 快照目录，可序列化用于续跑 |

---

## 5. 领域模型

### 5.1 核心概念

| 概念 | 英文 | 定义 |
| --- | --- | --- |
| 插件 | Plugin | 一个中间件部署包，含清单与全部声明式步骤 |
| 拓扑 | Topology | 插件内声明的一种部署形态（standalone / innodbcluster / sentinel ...） |
| 集群实例 | Cluster | 一次"用某插件某拓扑部署一套中间件"的业务对象，是部署结果的聚合根 |
| 节点 | ClusterNode | 集群实例与主机的绑定，携带角色（primary/replica/sentinel/...）与序号 |
| 任务 | Task | 一次执行动作（deploy / verify / retry），是并发与日志的单位 |
| 阶段 | Phase | 固定流水线的一段：precheck → baseline → install → configure → start → cluster → verify |
| 步骤 | Step | 插件声明的原子操作单元，含动作、执行范围、幂等探测 |
| 步骤执行 | StepExecution | 步骤在某一主机上的一次执行记录（含重试次数） |
| 事实 | Facts | 部署前采集的目标机信息（OS、CPU、内存、磁盘、SELinux、ulimit 等） |

### 5.2 聚合关系

```mermaid
erDiagram
    PLUGIN ||--o{ CLUSTER : "被使用"
    CLUSTER ||--|{ CLUSTER_NODE : "包含"
    HOST ||--o{ CLUSTER_NODE : "承载"
    CLUSTER ||--o{ TASK : "产生"
    TASK ||--|{ STEP_EXEC : "展开"
    STEP_EXEC ||--o{ TASK_LOG : "输出"
    HOST }o--|| CREDENTIAL : "引用"
```

### 5.3 固定阶段流水线

```mermaid
flowchart LR
    P0[precheck] --> P1[baseline] --> P2[install] --> P3[configure] --> P4[start] --> P5[cluster] --> P6[verify]
```

| 阶段 | 语义 | 典型内容 | 失败默认处理 |
| --- | --- | --- | --- |
| `precheck` | 前置校验 | OS/内核/内存/磁盘/端口占用/连通性/包管理器可用 | abort（不污染环境） |
| `baseline` | 系统基线 | hosts、SELinux、swap、ulimit、sysctl、防火墙、时间同步 | abort |
| `install` | 软件安装 | 分发安装包、解包、创建用户与目录、安装依赖 | abort |
| `configure` | 配置渲染 | 渲染配置文件、设置权限属主、分发证书 | abort |
| `start` | 单机启动 | 启动服务、守护进程、开机自启 | abort |
| `cluster` | 集群组建 | 建立复制、加入集群、选举、Router 注册 | abort（保留现场） |
| `verify` | 健康校验 | 端口/进程/命令探活/集群一致性 | 标记失败但不销毁现场 |

阶段集合由平台固定，插件只能**填充**不能新增或重排。理由：UI 进度条、失败定位、重试语义统一；插件作者不会因阶段划分不当导致无法续跑。

---

## 6. 执行链路

### 6.1 部署主流程时序

```mermaid
sequenceDiagram
    autonumber
    participant U as 浏览器
    participant API as API 层
    participant SVC as TaskService
    participant REG as Registry
    participant PLN as Planner
    participant RUN as Runner
    participant EXE as SSH Executor
    participant T as 目标主机
    participant BUS as Event Bus

    U->>API: POST /api/v1/clusters/{id}/tasks {type:deploy, dryRun:false}
    API->>SVC: Create(task)
    SVC->>REG: Resolve(plugin, version)
    REG-->>SVC: *Plugin（清单 + 步骤 + schema）
    SVC->>PLN: BuildPlan(cluster, plugin)
    PLN->>PLN: 校验参数、拓扑节点数、角色分配、端口冲突
    PLN-->>SVC: Plan{Phases[].StepGroups[]}
    SVC->>SVC: 落库 task(status=pending) 并返回 taskId
    API-->>U: 202 {taskId}

    SVC->>RUN: go Run(ctx, taskId, plan)
    RUN->>BUS: task.status(running)
    loop 每个 Phase（串行）
        RUN->>RUN: 展开 StepGroup
        loop 每个主机（并行，信号量限流）
            RUN->>EXE: Run(cmd) / Upload(file)
            EXE->>T: SSH exec / SFTP
            T-->>EXE: stdout/stderr/exitCode
            EXE-->>RUN: Result
            RUN->>BUS: step.status + log（批量 200ms）
            BUS-->>U: WebSocket push
        end
        RUN->>RUN: 汇聚结果，判定 phase 状态
    end
    RUN->>BUS: task.status(succeeded/failed)
```

### 6.2 计划（Plan）生成

`Planner` 将插件声明展开为可执行的步骤组（StepGroup），是"声明"到"动作"的唯一转换点，具备以下职责：

1. **参数校验**：用插件 `params.schema.json` 校验用户输入，填充默认值。
2. **拓扑校验**：节点数落在 `topologies[].nodeRange` 内；每个 `role` 的副本数满足 `min`/`max`；`requires` 依赖角色齐备。
3. **端口冲突校验**：同一集群内所有 `ports` 声明不得重复；与主机已占用端口（来自 precheck facts）比对。
4. **变量装配**：构造 `params` / `cluster` / `nodes` / `facts` 四类命名空间（见 02 文档 §7）。
5. **步骤展开**：把每一步的 `scope` 展开成"步骤 × 主机"的笛卡尔积，按 `order` 决定串行/并行/滚动。
6. **条件预判**：`when` 表达式在渲染前求值，不满足则生成 `skipped` 占位（保留在计划中便于 UI 展示）。

> 设计要点：Plan 一旦生成即**只读**并随任务持久化（`task.plan_snapshot`），保证执行期间插件升级不影响正在运行的任务（可复现）。

### 6.3 步骤执行单元

每个步骤在主机上按以下顺序执行：

```
1. evaluate when      → false: 标记 skipped，结束
2. run check          → 成功: 标记 skipped(already_done)，写入日志，结束
3. fetch artifacts    → upload / template 渲染后落盘（带备份 .bak.<ts>）
4. run action         → command / script / wait / assert
5. post-verify        → 可选 verify 断言（exitCode + 输出匹配）
6. record             → 记录 exitCode、耗时、stdout 尾部 8KB
```

失败时进入重试决策：命中 `retry.on` 模式（默认 `exitCode != 0`）且未超过 `retry.times` 则按 `retry.interval` 退避重试；超限后按 `onFailure` 处理。

---

## 7. 状态机

### 7.1 任务状态

```mermaid
stateDiagram-v2
    [*] --> pending
    pending --> running: Runner 取到任务
    pending --> canceled: 用户在启动前取消
    running --> succeeded: 全部阶段成功
    running --> failed: 出现 abort 类失败
    running --> partial: 出现 continue 类失败且后续完成
    running --> canceling: 用户取消
    canceling --> canceled: 正在执行的步骤收敛后
    failed --> running: 重试（新建子任务，父任务关联）
    partial --> running: 重试失败主机
    succeeded --> [*]
    canceled --> [*]
    failed --> [*]
    partial --> [*]
```

| 状态 | 终态 | 允许的操作 |
| --- | --- | --- |
| `pending` | 否 | 取消 |
| `running` | 否 | 取消（协作式） |
| `canceling` | 否 | 仅等待 |
| `succeeded` | 是 | 查看、作为后续任务基线 |
| `partial` | 是 | 重试失败节点、查看 |
| `failed` | 是 | 重试续跑、查看 |
| `canceled` | 是 | 重试续跑 |

### 7.2 步骤执行状态

```mermaid
stateDiagram-v2
    [*] --> pending
    pending --> running
    pending --> skipped: when=false
    running --> succeeded
    running --> retrying: 命中重试策略
    retrying --> running
    running --> failed
    running --> canceled
    skipped --> [*]
    succeeded --> [*]
    failed --> [*]
    canceled --> [*]
```

**关键约束**：

- 同一 `(taskId, stepId, hostId)` 唯一索引，重试时 `attempt+1` 覆盖式更新，不产生重复行（历史输出写入 `task_log` 保留）。
- `skipped` 分两种原因写入 `skip_reason`：`condition_false` / `already_done`，UI 需区分展示（后者说明幂等生效）。

### 7.3 续跑语义

续跑 = 新建任务，`parent_task_id` 指向原任务，`resume_from` 记录起始阶段与步骤：

```yaml
# task 记录片段
type: retry
parent_task_id: 102
resume_from:
  phase: cluster
  step: mysqlsh-create-cluster
  only_failed_nodes: true
```

规则：
- `resume_from` 之前的阶段直接标记 `skipped(carried_over)`，不重复执行。
- 失败节点集合来自父任务中 `status=failed` 的记录；`only_failed_nodes=true` 时其他节点不进入计划。
- 续跑仍执行每步的 `check`，因此"人工已修复"的情况会被识别为 `already_done`。

---

## 8. 并发模型

### 8.1 并发维度

| 维度 | 是否并行 | 控制参数 | 默认值 |
| --- | --- | --- | --- |
| 阶段之间 | 串行 | — | 固定顺序 |
| 步骤组之间 | 由 `order` 决定 | `order: parallel\|serial\|rolling` | `serial` |
| 跨主机 | 并行 | `limits.maxParallelHosts` | 20 |
| 单主机内步骤 | 串行 | — | 强制 |
| 多任务之间 | 并行（不同集群） | `limits.maxConcurrentTasks` | 4 |
| 同集群任务 | 串行（互斥） | 集群级租约 | 强制 |

### 8.2 实现要点

```go
// 阶段内主机扇出（伪代码，体现结构而非实现）
func (r *Runner) runGroup(ctx context.Context, g StepGroup) error {
    sem := r.semaphore(g.Concurrency)        // 全局 maxParallelHosts 与组内并发取小
    switch g.Order {
    case Parallel:
        return errgroupFanout(ctx, g.Targets, sem, r.runStep)
    case Serial:
        return forEachSequential(ctx, g.Targets, r.runStep)
    case Rolling:                            // 滚动：逐个执行并等待健康
        return rolling(ctx, g.Targets, r.runStep, r.waitHealthy)
    }
    return nil
}
```

- **取消**：`context.WithCancel` 贯穿 SSH（`session.Signal(SIGINT)` 后 30s 强制关闭 channel），所有 worker 收到 `ctx.Done()` 立即停止取新任务。
- **超时**：任务级 `timeout`（默认 2h）、步骤级 `timeout`（默认 300s，`install` 类可放宽到 1800s）、SSH 连接级 `connectTimeout`（10s）。
- **连接池**：`hostID → *sshExecutor`，每主机最多 3 条连接（命令 2 + 传输 1），空闲 5min 回收；连接失效（`io.EOF`）自动重建一次。
- **背压**：日志先进入有界 channel（1024），满时对 `debug/trace` 丢弃并计数，对 `info` 以上阻塞 100ms 后落库兜底，避免 OOM。
- **互斥**：集群级分布式无关（单实例），用 `IN` 语义的行锁 + 内存租约双保险，避免同集群并发部署产生竞争。

### 8.3 主机级失败隔离

一个主机失败时：
1. 该主机后续步骤不再执行（标记 `canceled(upstream_failed)`）。
2. 其他主机继续执行完当前 StepGroup（避免半途丢弃已完成工作）。
3. 阶段结束后统一判定：`onFailure=abort` 则任务失败，`continue` 则记录错误后进入下一阶段。

---

## 9. 日志与事件总线

### 9.1 事件类型

| type | 触发时机 | 载荷关键字段 |
| --- | --- | --- |
| `task.status` | 任务状态变化 | `taskId,status,phase,progress,durationMs` |
| `phase.status` | 阶段开始/结束 | `taskId,phase,status,hostStats{ok,fail,skip}` |
| `step.status` | 步骤状态变化 | `stepExecId,stepId,hostId,status,exitCode,attempt` |
| `log` | 远端输出/平台日志 | `stepExecId,hostId,level,stream,line,ts` |
| `heartbeat` | 每 15s | `taskId,serverTime` |

### 9.2 传输与落库

```jsonc
// WS 帧（服务端 → 客户端）
{
  "type": "log",
  "seq": 88421,
  "taskId": 102,
  "stepExecId": 9911,
  "hostId": 7,
  "level": "info",
  "stream": "stdout",
  "line": "Cluster 'prod-cluster' created successfully",
  "ts": "2026-11-28T10:21:33.412+08:00"
}
```

- **批量**：服务端 200ms 或累计 64 条触发 flush，单帧最大 32KB。
- **顺序**：每任务单调递增 `seq`，客户端检测到缺口则调用 `GET /tasks/{id}/logs?afterSeq=` 补拉。
- **落库策略**：`info` 及以上全量落库；`debug` 由 `log.persistDebug`（默认 false）控制；单行截断 8KB；单步骤日志总量上限 2MB，超出后写一条 `truncated` 标记。
- **脱敏**：写入前经 `pkg/redact` 处理（密码、token、私钥块、连接串中的 `://user:pass@`）。
- **断线重连**：客户端带 `Last-Event-Seq` 重连，服务端从该 seq 之后回放内存 ring buffer（每任务 2000 条），超出则提示补拉。

### 9.3 与任务解耦

事件总线失败不得影响任务执行：`publish` 为非阻塞投递，`Bus` 满则丢弃并计数暴露到 `/metrics`。任务日志的**权威来源是数据库**，WebSocket 仅为体验优化。

---

## 10. 插件运行时

### 10.1 加载流程

```mermaid
flowchart LR
    A[启动扫描 plugins 目录] --> B[读取 manifest.yaml]
    B --> C{YAML 解析}
    C -- 失败 --> X[状态 invalid + 错误入库]
    C -- 成功 --> D[apiVersion/kind 校验]
    D --> E[引用文件完整性校验: 步骤/schema/模板/健康检查]
    E --> F[JSON Schema 自校验]
    F --> G[摘要校验 + 签名可选]
    G --> H[注册到 Registry 状态 loaded]
    B -.fsnotify 变更.-> B
```

### 10.2 目录约定

```
<plugins-dir>/<plugin-name>/
├── manifest.yaml            # 唯一入口，必填
├── schema/params.json       # 参数 JSON Schema，由 manifest.params.ref 指向
├── steps/                   # 步骤文件，由 manifest.phases 指向
│   ├── precheck.yaml
│   ├── baseline.yaml
│   ├── install.yaml
│   ├── configure.yaml
│   ├── start.yaml
│   ├── cluster-<topology>.yaml
│   └── verify.yaml
├── templates/               # 配置模板（text/template + sprig）
│   └── redis.conf.tmpl
├── scripts/                 # 需要分发的脚本
│   └── install-redis.sh
├── files/                   # 安装包/证书等二进制（可选，或用 software[].url）
├── checksums.txt            # 所有文件 SHA256（生成命令见 02 文档 §10）
└── README.md                # 作者说明（可选）
```

### 10.3 版本与兼容

- 插件自身 `metadata.version` 遵循 SemVer；平台维护多版本共存（`name + version` 唯一）。
- `platform.compat` 声明支持的平台版本区间（如 `>=0.1.0 <0.3.0`），不满足则状态置 `incompatible`，不允许创建新集群，但已存在的集群仍可查看/重试。
- `apiVersion` 变化才代表契约破坏性变更（`mwdeploy.io/v1`）。

### 10.4 安全边界

- 引擎只解释**白名单动作**（`command/script/upload/template/wait/assert/sleep`），无 `exec` 任意本地执行能力。
- `command` 中的远端命令会写入审计表（含完整命令与目标主机），便于追溯。
- 插件包可要求签名：`trust.enabled=true` 时仅加载 `checksums.txt.sig` 通过 Ed25519 校验的插件。
- 插件目录必须由平台进程用户可读、非全局可写（启动时校验权限，`0777` 目录告警）。

---

## 11. 执行器抽象

平台侧唯一需要为"未来 Agent 模式"预留的扩展点。

```go
// internal/executor/executor.go
package executor

type Executor interface {
    // Probe 采集目标机 facts（OS、CPU、内存、磁盘、SELinux、ulimit、已占用端口）
    Probe(ctx context.Context) (Facts, error)
    // Run 执行远端命令，支持 sudo / 环境变量 / stdin / 超时 / 输出上限
    Run(ctx context.Context, cmd Command) (Result, error)
    // Upload 上传文件（SFTP），支持权限、属主、先写临时文件再原子 rename
    Upload(ctx context.Context, req UploadRequest) error
    // Download 读取远端文件（用于校验渲染结果、导出日志）
    Download(ctx context.Context, path string, maxBytes int64) ([]byte, error)
    // Close 释放连接
    Close() error
}

type Command struct {
    Cmd        string            // 单行命令，禁止依赖交互式 shell
    Args       []string          // 可选，二者择一
    Sudo       bool              // 以 sudo -n 执行（要求目标机配置 NOPASSWD 或已缓存）
    Env        map[string]string
    Dir        string
    Stdin      string
    Timeout    time.Duration     // 0 表示用默认值 300s
    MaxOutput  int64             // 默认 1MB，超出截断并标记
    CheckMode  string            // none | exitCode | stdoutContains（供 check 使用）
}

type Result struct {
    ExitCode  int
    Stdout    string
    Stderr    string
    Truncated bool
    Duration  time.Duration
}
```

**与计划草案的差异说明**：计划中的 `Render` 从 Executor 移到 `internal/template.Renderer`。理由是渲染是纯本地计算（模板 + 变量 → 字节流），放在执行器会让"远端 IO"与"本地计算"耦合，难以单测，也无法复用渲染结果做 dry-run 预览。执行器的 `Upload` 负责落地。

**sudo 策略**：优先 `sudo -n`（非交互）；若目标机要求密码且凭据中提供了 sudo 密码，则通过 `sudo -S` 从 stdin 注入（不回显、不写历史）。两种方式均需在 precheck 阶段探测一次并缓存结果。

**为什么不用 Ansible**：单二进制交付、无 Python 依赖、可精确控制连接复用与日志粒度；代价是需要自行实现幂等与错误处理，这部分由插件 DSL 约束（每个步骤必须提供 `check`）。

---

## 12. 安全模型

### 12.1 凭据

| 项 | 设计 |
| --- | --- |
| 存储 | `credentials.secret_enc` 字段，AES-256-GCM，`nonce` 随机 12B，AAD = `credentialID` |
| 主密钥 | 环境变量 `MWDEPLOY_MASTER_KEY`（base64 32B）优先；否则读 `security.masterKeyFile`（安装后为 `/var/lib/mwdeploy/master.key`，0600，首次启动自动生成） |
| 使用 | 仅在建立 SSH 连接时解密到内存，不落日志、不返回前端（API 只返回 `hasSecret: true`） |
| 轮换 | 预留 `key_id` 字段，支持多密钥解密 + 后台重加密 |
| 传输 | 平台 → 目标机使用 SSH 通道；下发配置文件中的密码通过 `template` 渲染后立即 `chmod 600` |

### 12.2 RBAC

| 角色 | 主机 | 插件 | 集群 | 任务 | 系统设置 |
| --- | --- | --- | --- | --- | --- |
| `admin` | 读写 | 重载/启停 | 读写 | 执行/取消 | 读写 |
| `operator` | 读写 | 只读 | 读写 | 执行/取消 | 只读 |
| `viewer` | 只读 | 只读 | 只读 | 只读 | 无 |

### 12.3 审计

审计事件（写 `audit_logs`，不可修改，保留 180 天可配）：
- 登录成功/失败、凭据创建/更新/删除（不记录明文）
- 插件加载/重载/禁用、插件校验失败原因
- 任务创建/取消/重试、每个远端命令的 `(taskId, hostId, phase, step, cmd)` 摘要
- 集群删除（本期不做，预留）

### 12.4 危险操作护栏

| 风险 | 护栏 |
| --- | --- |
| 误关闭生产防火墙/SELinux | `baseline` 步骤默认 `confirm: true`，UI 二次确认并展示将执行的命令 |
| 覆盖已有配置文件 | `template` 落盘前备份为 `<file>.bak.<unixTs>`，保留最近 5 份 |
| 端口冲突 | Planner 阶段静态校验 + precheck 阶段动态探测，双重拦截 |
| 插件包投毒 | 摘要校验 + 可选签名 + 目录权限检查 |
| 命令注入 | 参数进入命令前必须经 `shellQuote`（模板函数提供 `quote`），禁止字符串拼接 IP/密码 |

---

## 13. 可靠性设计

### 13.1 幂等

三层保障：
1. **步骤级**：每个步骤必须声明 `check`（探测是否已完成），执行前先跑 `check`。
2. **动作级**：`upload` 先写临时文件再 `mv`（原子）；`template` 渲染结果与目标文件做摘要比较，相同则跳过写入。
3. **状态级**：`skipped(already_done)` 与 `succeeded` 在续跑时同等看待。

### 13.2 半失败处置（本期人工）

任务失败时 `TaskContext` 落库快照：

```jsonc
{
  "backups": [{"host":"10.0.0.11","hostId":7,"path":"/etc/redis/redis.conf","backup":"/etc/redis/redis.conf.bak.1732760000"}],
  "createdDirs": [{"host":"10.0.0.11","hostId":7,"path":"/data/redis"}],
  "startedServices": [{"host":"10.0.0.11","hostId":7,"name":"redis"}],
  "renderedFiles": [{"host":"10.0.0.11","hostId":7,"path":"/etc/redis/redis.conf","sha256":"..."}]
}
```

用途：① UI 展示"已产生的变更"（任务详情页的「失败现场变更清单」，`GET /tasks/{id}` 返回 `contextSnapshot`）；② 为后续 `reserved.rollback` 提供依据；③ 支持人工按快照处置，同时并入 `GET /tasks/{id}/diagnostics`。文档层给出每类中间件的人工回退命令（见 05 文档 §5）。

采集来源（动作执行时记录，失败/取消时落库）：`template` 写入前产生的备份与渲染文件摘要、`baseline.users` 创建/确保的目录、成功执行命令中 `systemctl enable|start|restart` 的服务名；`script` 等无法静态推断的动作不自动记录。

### 13.3 容错参数

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `retry.times` | 2 | 单步骤重试次数（不含首次） |
| `retry.interval` | `5s`，指数退避 ×2 | 最长 60s |
| `retry.on` | `exitCode != 0` | 可加 `stdout =~ "timeout"` |
| `ssh.connectTimeout` | 10s | 建连 |
| `ssh.keepalive` | 30s | 心跳，连续 3 次失败判死 |
| `step.timeout` | 300s | 可被步骤覆盖 |
| `task.timeout` | 2h | 超时后协作式取消 |

### 13.4 一致性

- 任务状态变更与步骤结果写入同一事务，避免"任务成功但步骤缺失"。
- 断线重连后 Runner 通过 `taskId` 从 DB 恢复 `TaskContext`（进程重启场景：`running` 任务在启动时被标记为 `failed(interrupted)`，允许续跑）。
- 同一集群的任务互斥，避免并发部署。

---

## 14. 可观测性

| 维度 | 手段 |
| --- | --- |
| 平台日志 | `slog` JSON 到 stdout + 滚动文件 `/var/log/mwdeploy/mwdeploy.log` |
| 任务日志 | DB + WebSocket（见 §9） |
| 指标 | `/metrics`（Prometheus 文本格式）：任务总数/成功率、步骤耗时直方图、SSH 连接池使用率、事件丢弃数 |
| 健康检查 | `GET /healthz`（进程存活）、`GET /readyz`（DB 可用 + 插件目录可读） |
| 单任务诊断包 | `GET /tasks/{id}/diagnostics` 导出 JSON（计划快照、步骤结果、错误、facts 摘要） |

---

## 15. 部署形态

### 15.1 单二进制

```
/usr/local/bin/mwdeploy
/etc/mwdeploy/config.yaml          # 主配置
/var/lib/mwdeploy/master.key        # 主密钥（0600，可选）
/var/lib/mwdeploy/mwdeploy.db      # SQLite（默认）
/var/lib/mwdeploy/plugins/         # 插件目录
/var/lib/mwdeploy/artifacts/       # 安装包缓存（可选）
/var/log/mwdeploy/                 # 日志
```

前端构建产物通过 `//go:embed web/dist` 内嵌，`GET /*` 回退到 `index.html`（SPA）。

### 15.2 配置项

```yaml
server:
  addr: ":8080"
  readTimeout: 30s
  writeTimeout: 60s
  corsOrigins: ["http://localhost:5173"]

database:
  driver: sqlite          # sqlite | mysql
  dsn: "/var/lib/mwdeploy/mwdeploy.db"
  maxOpenConns: 20

auth:
  jwtSecret: ""           # 为空则从 master.key 派生
  tokenTTL: 8h
  bootstrapAdmin:         # 首次启动创建，创建后置空
    username: admin
    password: ""

plugins:
  dir: "/var/lib/mwdeploy/plugins"
  watch: true
  trust:
    enabled: false
    publicKeyFile: ""

executor:
  mode: ssh               # ssh | fake（内存模拟，用于本地演示与集成测试）
  maxParallelHosts: 20
  maxConcurrentTasks: 4
  ssh:
    connectTimeout: 10s
    keepalive: 30s
    maxConnPerHost: 3
    idleTimeout: 5m
  fake:
    latency: 0s           # 模拟每条命令耗时，便于观察进度
    seed: 0

log:
  level: info
  persistDebug: false
  maxTaskLogBytes: 2097152

security:
  masterKeyEnv: MWDEPLOY_MASTER_KEY
  auditRetentionDays: 180
```

### 15.3 启动顺序

1. 读取配置 → 校验（主密钥、插件目录权限）。
2. 打开数据库 → 自动迁移（`AutoMigrate`，不含破坏性变更）。
3. 加载插件（失败不阻塞启动，标记 `invalid`）。
4. 恢复中断任务（`running` → `failed(interrupted)`）。
5. 启动 HTTP/WS 服务。

---

## 16. 关键设计决策（ADR）

| 编号 | 决策 | 备选 | 理由 | 代价 |
| --- | --- | --- | --- | --- |
| ADR-1 | 声明式 YAML 插件 | Go plugin / gRPC 子进程 | 零编译、热加载、可审计、无版本耦合 | 无法表达任意逻辑，需 DSL 兜底 |
| ADR-2 | Agentless SSH | 主机 Agent | 目标机零预装，落地最快 | 依赖 SSH/sudo，长任务受网络影响 |
| ADR-3 | 固定 7 阶段流水线 | 自由 DAG | UI 统一、续跑语义清晰、作者不易写错 | 灵活性受限（以步骤组 order 补偿） |
| ADR-4 | SQLite 默认 | 直接 MySQL | 单机开箱即用，免外部依赖 | 并发写入弱（WAL + 单写者已足够） |
| ADR-5 | 计划快照持久化 | 执行时实时读插件 | 可复现、插件升级不影响运行中任务 | 存储开销（单任务约 50–200KB） |
| ADR-6 | 日志 DB 为权威源，WS 仅体验层 | 仅内存 | 断线/重启不丢 | 写放大（批量写入缓解） |
| ADR-7 | 步骤强制声明 `check` | 可选 | 续跑与幂等的基础 | 插件作者工作量增加（由模板与示例降低） |

---

## 17. 扩展预留

| 方向 | 预留点 | 说明 |
| --- | --- | --- |
| Agent 模式 | `executor.Executor` 接口 | 新增 `executor.Agent` 实现，注入按 `cluster.agentMode` 选择 |
| 升级/回滚 | `manifest.reserved.upgrade/rollback` + 阶段 `upgrade` | 新增阶段需放宽"固定阶段"约束（通过 `apiVersion` 升级） |
| 备份恢复 | `reserved.backup` + 步骤动作 `download` | 需要新增动作类型，走 `apiVersion` 演进 |
| 监控 | `manifest.health` 可被定时任务复用 | 新增 `scheduler` 模块周期执行 health，写指标表 |
| 多集群管理 | Cluster 已按 `plugin+topology` 聚合 | 无需改模型，仅新增页面 |
| 凭据托管 | `credentials.provider` 字段 | 可扩展对接 Vault/KMS |

---

## 18. 里程碑（概览，详见 06 文档）

| 阶段 | 交付 | 验收 |
| --- | --- | --- |
| M0 文档（本期） | docs/* + examples/plugins/* | 插件作者可照文档写出新插件并被工程师实现 |
| M1 骨架 | 配置/DB/鉴权/主机 CRUD/插件加载 | 可登录、可登记主机、可看到插件列表 |
| M2 引擎 | Planner + Runner + SSH 执行器 + 日志流 | 用 redis 插件完成单机部署并看到实时日志 |
| M3 闭环 | 健康校验、重试续跑、快照 | redis 哨兵 3 节点部署成功且可续跑 |
| M4 覆盖 | mysql/nginx/rabbitmq/es 插件打磨 | 5 类中间件单机 + 高可用全部通过 |
| M5 生产就绪 | 审计与保留策略、指标与可观测面板、systemd/离线包、运维手册与故障演练、契约转正 `v1` | 14 个插件 Docker 真实 SSH 目标机全部部署通过，四类故障演练通过；凭据轮换、RPM/DEB 打包未纳入本期 |
