# MWDeploy · 中间件部署配置平台（设计稿）

面向物理机/虚拟机环境的中间件自动化部署平台：浏览器选中间件、选拓扑、选主机、填参数，平台通过 SSH 完成**系统基线 → 安装 → 配置 → 启动 → 集群组建 → 健康校验**的完整链路。

平台不硬编码任何中间件逻辑，**所有中间件能力由声明式部署包（插件）提供**：新增一个中间件 = 新增一个目录，平台代码零改动。

> **当前状态**：设计阶段。本仓库只包含设计文档与示例插件包，不含业务代码。

---

## 核心设计

| 维度 | 选择 |
| --- | --- |
| 执行方式 | Agentless，平台直连 SSH + SFTP，目标机零预装 |
| 插件形态 | YAML 声明式包（`manifest.yaml` + 参数 Schema + 步骤 + 模板 + 脚本 + 健康检查） |
| 执行引擎 | 通用解释器：固定 7 阶段流水线，动作白名单，步骤级幂等与重试 |
| 后端 | Go 1.23 + Gin + GORM + SQLite（默认）/ MySQL |
| 前端 | React 18 + TypeScript + Ant Design 5 + xterm.js |
| 推送 | WebSocket 实时日志与状态，DB 为权威源 |
| 交付 | 单二进制（内嵌前端），无外部依赖 |

```mermaid
flowchart LR
    UI[浏览器控制台] --> API[Go API]
    API --> SVC[领域服务]
    SVC --> REG[插件注册表]
    SVC --> ORCH[任务编排器]
    ORCH --> SSH[SSH 执行器池]
    SSH --> HOST[目标主机]
    ORCH --> BUS[事件总线]
    BUS --> WS[WebSocket]
    ORCH --> DB[(元数据库)]
    REG --> PKG[(插件目录)]
```

**固定流水线**：

```text
precheck → baseline → install → configure → start → cluster → verify
```

每个步骤必须声明 `check`（幂等探测），因此任务中断后可从失败步骤续跑；重复部署会大量出现 `skipped(already_done)`。

---

## 文档索引

| 文档 | 内容 | 读者 |
| --- | --- | --- |
| [docs/01-architecture.md](docs/01-architecture.md) | 分层架构、领域模型、执行时序、任务状态机、并发与安全模型、ADR | 后端 |
| [docs/02-plugin-spec.md](docs/02-plugin-spec.md) | **插件包规范**：manifest 全字段、拓扑与角色、步骤 DSL、8 种动作、变量命名空间、校验与签名 | 插件作者 / 后端 |
| [docs/03-host-baseline.md](docs/03-host-baseline.md) | 主机与凭据管理、SSH/SFTP 细节、facts 采集、10 个系统基线模块的命令与校验 | 后端 / 运维 |
| [docs/04-data-model-api.md](docs/04-data-model-api.md) | 12 张表结构、REST API、WebSocket 协议、控制台页面与表单渲染规范 | 前后端 |
| [docs/05-deploy-workflows.md](docs/05-deploy-workflows.md) | Redis 哨兵与 MySQL InnoDB Cluster 端到端流程、其余拓扑要点、故障处置 | 全员 |
| [docs/06-roadmap-risk.md](docs/06-roadmap-risk.md) | 分阶段实施路线、14 项风险、关键取舍、扩展预留 | 负责人 |

**推荐阅读顺序**：`README → 01 → 02 → 05 → 示例插件 → 03/04（按角色）`。

---

## 目录结构

```text
deploy/
├── README.md
├── docs/
│   ├── 01-architecture.md
│   ├── 02-plugin-spec.md
│   ├── 03-host-baseline.md
│   ├── 04-data-model-api.md
│   ├── 05-deploy-workflows.md
│   └── 06-roadmap-risk.md
└── examples/plugins/
    ├── README.md
    ├── redis/          # 最完整参考：单机 + 主从哨兵
    ├── mysql/          # 单机 + InnoDB Cluster（Shell + Router）
    ├── nginx/          # 单机 + Keepalived VIP
    ├── rabbitmq/       # 单机 + 集群
    └── elasticsearch/  # 单机 + 集群
```

---

## 插件长什么样

一个插件就是这样一个目录：

```text
redis/
├── manifest.yaml          # 元信息 + 版本 + 拓扑 + 阶段映射 + 健康检查
├── schema/params.json     # 参数 JSON Schema（含 x-ui 表单渲染提示）
├── steps/
│   ├── precheck.yaml      # 前置校验
│   ├── baseline.yaml      # 系统基线（hosts/SELinux/swap/ulimit/sysctl/THP/chrony/防火墙）
│   ├── install.yaml       # 分发 + 编译/解包 + 用户目录
│   ├── configure.yaml     # 模板渲染 + systemd 单元
│   ├── start.yaml         # 启动 + 端口等待
│   ├── cluster-sentinel.yaml  # 集群组建（仅多节点拓扑）
│   └── verify.yaml        # 终态校验
├── templates/redis.conf.tmpl
├── scripts/install-redis.sh
├── checksums.txt
└── README.md
```

清单片段（完整字段见 02 文档）：

```yaml
apiVersion: mwdeploy.io/v1alpha1
kind: MiddlewarePlugin
metadata:
  name: redis
  version: 1.0.0
  displayName: Redis
  category: cache
topologies:
  - name: sentinel
    nodeRange: {min: 3, max: 9}
    roles:
      master:  {min: 1, max: 1, primary: true, alsoRuns: [sentinel]}
      replica: {min: 2, max: 8, alsoRuns: [sentinel]}
      sentinel: {assign: colocated, min: 3, max: 9, requireOdd: true}
    ports:
      - {name: client,   port: 6379,  protocol: tcp, scope: perNode}
      - {name: sentinel, port: 26379, protocol: tcp, scope: perNode}
    steps:
      precheck: steps/precheck.yaml
      baseline: steps/baseline.yaml
      install: steps/install.yaml
      configure: steps/configure.yaml
      start: steps/start.yaml
      cluster: steps/cluster-sentinel.yaml
      verify: steps/verify.yaml
```

步骤片段（`scope` 决定执行范围，`check` 决定幂等，`actions` 是白名单动作）：

```yaml
- id: render-redis-conf
  name: 渲染 redis.conf
  scope: {targets: all, order: parallel}
  check:
    type: command
    run: "grep -q '^# managed-by: mwdeploy' /etc/redis/redis.conf"
  actions:
    - type: template
      src: templates/redis.conf.tmpl
      dst: /etc/redis/redis.conf
      mode: "0640"
      owner: redis:redis
      backup: true
```

---

## 示例插件一览

| 插件 | 单机 | 高可用 | 覆盖的关键能力 |
| --- | --- | --- | --- |
| `redis` | ✅ | 主从 + 哨兵（3–9 节点） | 共置角色、编译安装、配置模板、复制与哨兵仲裁校验 |
| `mysql` | ✅ | InnoDB Cluster（3–9 节点） | Group Replication、mysqlsh 编排、密码 stdin 传递、Router bootstrap |
| `nginx` | ✅ | Keepalived VIP 双机 | VIP 校验、`rolling` 发布、系统包安装分支 |
| `rabbitmq` | ✅ | 集群（3–5 节点） | Erlang Cookie 分发、集群加入幂等、分区检测 |
| `elasticsearch` | ✅ | 集群（3–9 节点） | 内核参数强依赖、bootstrap checks、堆配置、分片校验 |

> 示例中 `software[].source.sha256` 为占位符，使用前必须替换为官方摘要。`checksums.txt` 已生成，修改文件后需重新生成。

---

## 新增一个中间件的三步

1. 复制最接近的示例目录，改 `metadata`、`software`、`topologies`。
2. 按 7 个阶段填写 `steps/*.yaml`，复用内置 `baseline` 模块（hosts/selinux/swap/ulimit/sysctl/firewalld/chrony/timezone/thp/users）。
3. `mwdeploy plugin validate ./your-plugin` 校验 → 生成 `checksums.txt` → 投放到插件目录，平台热加载。

详见 [examples/plugins/README.md](examples/plugins/README.md)。

---

## 设计约束（务必遵守）

| 约束 | 原因 |
| --- | --- |
| 阶段固定为 7 个，插件只能填充 | UI 进度、续跑语义、审计口径统一 |
| 每个步骤必须提供 `check`（`alwaysRun` 除外） | 幂等与续跑的基础 |
| 动作为白名单（command/script/upload/template/wait/assert/sleep/baseline） | 防止插件执行任意本地代码 |
| 密码类参数必须 `secret: true`，优先走 stdin | 避免命令行与日志泄露 |
| 模板首行写 `# managed-by: mwdeploy` | 便于幂等探测与人工识别 |
| 危险基线（关闭 SELinux/防火墙）需二次确认 | 防误操作 |

---

## 后续计划

| 里程碑 | 内容 |
| --- | --- |
| M1 | 骨架：配置/DB/鉴权/主机/凭据/插件加载 + `plugin validate` CLI |
| M2 | 引擎：Planner + Runner + SSH 执行器 + 实时日志（redis 单机闭环） |
| M3 | 高可用闭环：角色分配、集群阶段、续跑、快照、健康校验 |
| M4 | 五类中间件单机/高可用全覆盖 + 失败注入测试 |
| M5 | 生产就绪：审计、指标、打包、运维手册 |

详见 [docs/06-roadmap-risk.md](docs/06-roadmap-risk.md)。
