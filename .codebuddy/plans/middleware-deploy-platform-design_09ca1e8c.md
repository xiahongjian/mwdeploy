---
name: middleware-deploy-platform-design
overview: 设计一个 Go 后端 + BS 前端的中间件部署配置平台，采用 Agentless SSH 执行与 YAML 声明式插件包（含系统基线初始化能力），交付架构设计文档、插件包规范与示例插件包结构，不写完整实现代码。
todos:
  - id: doc-architecture
    content: 编写 docs/01-architecture.md：分层架构、模块职责、执行时序、任务状态机与日志推送
    status: completed
  - id: doc-plugin-spec
    content: 编写 docs/02-plugin-spec.md：清单全字段、拓扑模型、步骤 DSL、变量与幂等规范
    status: completed
    dependencies:
      - doc-architecture
  - id: doc-baseline
    content: 编写 docs/03-host-baseline.md：主机凭据管理、SSH 执行与系统基线库命令清单
    status: completed
    dependencies:
      - doc-plugin-spec
  - id: doc-data-api
    content: Use [skill:ui-ux-pro-max] 编写 docs/04-data-model-api.md：表结构、REST 与 WebSocket 协议、页面表单规范
    status: completed
    dependencies:
      - doc-architecture
  - id: example-plugins
    content: 编写 examples/plugins 下 redis、mysql、nginx、rabbitmq、elasticsearch 示例插件包
    status: completed
    dependencies:
      - doc-plugin-spec
  - id: doc-workflows
    content: 编写 docs/05-deploy-workflows.md：MySQL 集群与 Redis 哨兵端到端流程及故障处置
    status: completed
    dependencies:
      - doc-plugin-spec
      - example-plugins
  - id: doc-readme-roadmap
    content: 编写 README.md 与 docs/06-roadmap-risk.md：索引、实施路线与风险取舍
    status: completed
    dependencies:
      - doc-workflows
      - doc-data-api
---

## 用户需求
构建一个中间件部署配置平台，采用 BS 架构、后端使用 Go 实现，用于统一部署与配置常见中间件。

## 产品概述
平台以浏览器控制台为入口，运维人员登记目标主机后，选择中间件、拓扑形态与版本，填写参数即可完成从系统初始化到集群组装的整条部署链路，并实时查看每一步执行日志与健康状态。平台自身不硬编码任何中间件逻辑，所有中间件能力均由可独立投放的部署包（插件）提供，新增中间件只需新增插件包，平台代码不改动。

## 核心功能
- 主机管理：登记目标主机、连接凭据、标签分组，批量连通性与资源检查（CPU、内存、磁盘、内核、端口占用）
- 插件加载：自动发现并加载插件包，展示支持的中间件、版本与拓扑，支持热加载与校验失败提示
- 参数与拓扑编排：按插件声明的参数定义自动生成表单，按拓扑声明校验节点数量与角色分配（如 3 节点 MySQL 集群、3 节点 Redis 主从哨兵）
- 系统基线初始化：由插件声明并在部署前执行的操作系统准备，包括写入 hosts、关闭 SELinux、关闭 swap、调整最大打开文件数、内核参数、防火墙端口放行、时间同步校验
- 部署执行：按检查、基线、安装、配置渲染、启动、集群组建、校验的阶段顺序编排，分主机并行执行，失败按策略重试
- 部署形态覆盖：MySQL 单机与 InnoDB Cluster、Redis 单机与主从加哨兵、Nginx 单机与双机 Keepalived VIP、RabbitMQ 单机与集群、Elasticsearch 单机与多节点集群
- 健康校验：部署后自动探测进程、端口、命令级探活与集群一致性状态，输出通过或失败明细
- 任务日志：步骤级日志与主机级日志实时推送，支持重跑失败步骤与断点续跑
- 插件包规范：定义部署包的目录结构、清单文件、参数定义、步骤描述、模板与健康检查文件的完整约定，并提供可直接参考的示例插件包

## 本期交付边界
仅交付设计文档与示例插件包结构（Markdown 与 YAML 声明文件），不编写完整业务代码，不做工程脚手架。升级、回滚、卸载、备份恢复、监控大盘不在本期范围，但规范中为其预留扩展位置，避免后续破坏兼容性。


## 技术栈选型
- 后端：Go 1.23+，HTTP 框架选用 Gin（生态成熟、中间件丰富）；分层清晰也可换 chi，不影响后续设计
- SSH 执行：`golang.org/x/crypto/ssh` 自建执行器，配合 `github.com/pkg/sftp` 传输文件；不引入 Ansible 等外部依赖，保证单二进制交付
- 模板渲染：标准库 `text/template` + `sprig` 函数库，模板由插件包提供
- 元数据存储：默认 SQLite（单机开箱即用，`modernc.org/sqlite` 免 CGO），可通过配置切换 MySQL 8，数据访问层使用 GORM
- 前端：React 18 + TypeScript + Vite + Ant Design 5；日志终端使用 xterm.js，拓扑展示使用 React Flow（本期仅规范，不实现）
- 实时推送：WebSocket（`gorilla/websocket`）单向推送任务日志与状态事件
- 鉴权：JWT + RBAC（管理员、运维、只读），凭据使用 AES-256-GCM 加密落库，主密钥来自环境变量或本地密钥文件

## 实现策略
本期只产出可指导编码的设计资产，核心策略是把"中间件差异"全部下沉到声明式插件包，平台只实现一个通用解释执行引擎。引擎由四部分组成：插件注册表（扫描目录、解析清单、校验、热加载）、参数与拓扑校验器（JSON Schema 子集 + 拓扑角色约束）、任务编排器（阶段化步骤序列，按主机维度扇出并行）、执行器（SSH 通道上的命令、上传、模板三类原子动作）。插件新增不改代码，只需投放目录。

关键决策与理由：
- 选用声明式 YAML 而非 Go 代码插件：零编译、可热加载、运维可审计、无版本耦合；代价是无法表达任意逻辑，因此规范中提供 `assert`、`wait`、`template`、`command` 组合与条件表达式来覆盖绝大多数场景
- Agentless SSH 而非 Agent：目标机零预装，符合用户选择；代价是依赖 SSH 与 sudo，需在网络抖动、长任务、幂等重入上专门设计
- 阶段化固定流水线（precheck、baseline、install、configure、start、cluster、verify）而非自由 DAG：约束插件作者行为、便于 UI 统一呈现进度、便于失败定位；同一阶段内允许多步骤与主机级并行
- 幂等优先：每个步骤必须声明 `check`（判断是否已完成）与 `idempotent` 标记，任务从失败步骤续跑而不是整体重来

## 插件包规范要点（设计文档核心内容）
清单 `manifest.yaml` 关键字段：`apiVersion`、`kind`、`metadata`（name、version、displayName、category、vendor、description）、`platform`（兼容平台版本区间、OS 家族与版本约束、架构）、`software`（支持的软件版本列表，每个版本含安装包来源、SHA256、下载地址或内置文件路径）、`topologies`（名称、节点数范围、角色定义、角色与步骤的绑定、端口占用声明）、`params`（引用 JSON Schema 文件）、`phases`（各阶段步骤文件）、`health`（健康检查定义）、`reserved`（upgrade、uninstall、backup 占位，本期忽略）。

步骤 DSL 原子动作：`command`（远端命令，支持 sudo、超时、忽略错误码）、`script`（上传并执行脚本，执行后可清理）、`upload`（文件分发，支持权限与属主）、`template`（渲染模板后落盘，支持备份与校验）、`wait`（等待端口、等待进程、等待集群状态）、`assert`（断言表达式，失败即中止）、`local`（受限的本地只读动作，如解析清单、计算变量）。每个步骤含 `name`、`desc`、`when`（条件表达式）、`retry`（次数、退避、可重试错误模式）、`check`（幂等探测命令）、`timeout`、`on_failure`（abort、continue、rollback_hint）。

变量命名空间：`params.*`（用户输入）、`cluster.*`（集群级派生值）、`nodes[i].*`（节点 IP、角色、序号）、`host.facts.*`（预采集的系统事实：CPU、内存、磁盘、OS、内核、SELinux、ulimit）。所有变量在渲染前后各做一次未知变量检测，避免空值落盘。

系统基线能力以独立可复用片段提供：插件可声明 `baseline` 引用内置基线库（hosts、selinux、swap、ulimit、sysctl、firewalld、chrony、limits.conf、THP、文件句柄），也可自定义步骤，保证多个插件间行为一致且可审。

安全与可审计：插件包要求清单签名（SHA256 摘要 + 可选 Ed25519 签名），平台维护信任列表；引擎仅允许规范内动作类型，禁止任意本地执行；所有远端命令、渲染结果摘要、退出码写入审计日志；密码类参数在日志中脱敏。

## 性能与可靠性
- SSH 连接按主机维度复用（连接池），单任务并发主机数默认 20 可配，避免目标机被打爆
- 日志按 200ms 批量合并推送，落库采用批量插入，避免高频单条写放大；步骤日志表按 task_id 建索引
- 插件目录扫描结果缓存，文件变更用 fsnotify 增量失效，100 个插件量级下加载在百毫秒内
- 模板渲染按插件版本缓存解析结果，仅执行期做数据绑定
- 半失败场景：阶段级快照（渲染前的目标文件备份路径、已生成目录列表）写入任务上下文，为后续升级与回滚阶段提供基础；本期不做自动回滚，只在文档中给出人工处置指引与校验命令

## 架构设计
```mermaid
flowchart TD
    UI[React 控制台] --> API[Go API 层 JWT+RBAC]
    API --> SVC[领域服务: 主机 集群 插件 任务]
    SVC --> REG[插件注册表 扫描校验热加载]
    SVC --> ORCH[任务编排器 阶段流水线]
    ORCH --> POOL[SSH 执行器池 连接复用]
    POOL --> TARGET[目标主机 sudo]
    ORCH --> BUS[日志与事件总线]
    BUS --> WS[WebSocket 推送]
    BUS --> STORE[(元数据库 SQLite/MySQL)]
    SVC --> STORE
    FS[插件包目录] --> REG
```

模块职责：`internal/api`（路由、DTO、鉴权）、`internal/service`（主机、集群、插件、任务用例）、`internal/plugin`（清单解析、Schema 校验、注册表、热加载）、`internal/engine`（阶段调度、变量解析、步骤执行）、`internal/executor`（SSH、SFTP、原子动作实现）、`internal/store`（GORM 模型与仓储）、`internal/ws`（日志总线与推送）、`internal/baseline`（内置系统基线片段库）。

## 执行注意事项
- 仅文档与示例包，不生成 `go.mod` 与业务源码，避免半成品工程干扰后续编码
- 规范中的字段必须给到类型、是否必填、示例值，避免"概念性描述"导致后续二次返工
- 每个中间件拓扑需明确端口、目录、用户、依赖包与冲突项（如 ES 需 `vm.max_map_count`、MySQL 集群需 group_replication 参数），文档中给出真实可用的关键配置片段
- 示例插件包文件需保证 YAML 可解析、变量引用与 Schema 定义自洽

## 目录结构
```
deploy/
├── README.md                          # [NEW] 文档索引、阅读顺序、插件包速览与快速上手说明
├── docs/
│   ├── 01-architecture.md             # [NEW] 总体架构：分层、模块职责、执行链路时序、任务状态机、并发与连接池、日志推送、安全模型
│   ├── 02-plugin-spec.md              # [NEW] 插件包规范：目录结构、manifest 全字段表、参数 Schema 与表单映射、拓扑与角色模型、步骤 DSL 全动作、变量命名空间、条件表达式、重试与幂等、健康检查、签名与信任、版本兼容、热加载
│   ├── 03-host-baseline.md            # [NEW] 主机与凭据管理、SSH 连接与 sudo、系统事实采集、内置基线库清单（hosts/selinux/swap/ulimit/sysctl/防火墙/chrony/THP）及每项的命令与校验方式
│   ├── 04-data-model-api.md           # [NEW] 数据模型与表结构、REST API 清单与示例请求响应、WebSocket 事件协议、错误码规范、控制台页面与参数表单渲染规范
│   ├── 05-deploy-workflows.md         # [NEW] 端到端部署流程：MySQL InnoDB Cluster 与 Redis 主从哨兵的分阶段步骤分解、关键配置、常见失败与处置；并简述 nginx/rabbitmq/es 拓扑要点
│   └── 06-roadmap-risk.md             # [NEW] 分阶段实施路线（文档后编码里程碑）、风险清单与取舍、扩展预留（升级回滚备份监控）
└── examples/
    └── plugins/
        ├── README.md                  # [NEW] 示例包说明、复制新增中间件插件的操作步骤
        ├── redis/                     # [NEW] 完整示例：manifest、params schema、standalone 与 sentinel 拓扑、分阶段步骤、redis.conf 与 sentinel.conf 模板、健康检查
        ├── mysql/                     # [NEW] 示例：单机与 innodbcluster 拓扑、group_replication 关键参数、MySQL Shell 与 Router 步骤片段
        ├── nginx/                     # [NEW] 示例：单机与 keepalived VIP 双机、upstream 模板与健康检查
        ├── rabbitmq/                  # [NEW] 示例：集群拓扑、erlang cookie 分发、quorum queue 说明
        └── elasticsearch/             # [NEW] 示例：多节点集群、role 划分、discovery 配置、内核参数前置要求
```

## 关键结构
清单顶层结构（各插件包共享的唯一契约，字段级定义在 02-plugin-spec.md 展开）：

```go
type Manifest struct {
    APIVersion string     `yaml:"apiVersion"`
    Kind       string     `yaml:"kind"`
    Metadata   Metadata   `yaml:"metadata"`
    Platform   Platform   `yaml:"platform"`
    Software   []Software `yaml:"software"`
    Topologies []Topology `yaml:"topologies"`
    Params     SchemaRef  `yaml:"params"`
    Phases     PhaseSet   `yaml:"phases"`
    Health     []Check    `yaml:"health"`
}

type Topology struct {
    Name      string            `yaml:"name"`
    NodeRange NodeRange         `yaml:"nodeRange"`
    Roles     map[string]Role   `yaml:"roles"`
    Ports     []PortClaim       `yaml:"ports"`
    Steps     map[string]string `yaml:"steps"`
}
```

执行器抽象（平台侧唯一扩展点，SSH 与未来 Agent 共用）：

```go
type Executor interface {
    Run(ctx context.Context, cmd Command) (Result, error)
    Upload(ctx context.Context, src LocalPath, dst RemotePath) error
    Render(ctx context.Context, tpl TemplateRef, vars Vars) (Rendered, error)
}
```


## Agent Extensions
### Skill
- **ui-ux-pro-max**
  - Purpose：为 04-data-model-api.md 中的控制台页面规划、参数表单渲染与状态反馈规范提供 UI/UX 设计参考，保证插件 Schema 到表单的映射在交互层可落地
  - Expected outcome：形成结构化的页面区块与表单交互规范（字段控件映射、分组、联动、校验提示、日志与进度呈现），并保持全平台视觉一致性
