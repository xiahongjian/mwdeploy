# MWDeploy · 中间件部署配置平台

面向物理机/虚拟机环境的中间件自动化部署平台：浏览器选中间件、选拓扑、选主机、填参数，平台通过 SSH 完成**系统基线 → 安装 → 配置 → 启动 → 集群组建 → 健康校验**的完整链路。

平台不硬编码任何中间件逻辑，**所有中间件能力由声明式部署包（插件）提供**：新增一个中间件 = 新增一个目录，平台代码零改动。

> **当前状态**：M1–M5 已全部实现并通过端到端验证（Go 后端 + React 控制台 + 单二进制内嵌前端与契约 Schema）：插件热加载与校验、七阶段编排、幂等与续跑、实时日志、RBAC、凭据加密、全量命令审计与日志保留、Prometheus 指标与成功率/慢步骤面板、写操作审计、失败现场快照与健康校验；**14 个插件随发布包分发**（13 个中间件/运行时 + 1 个系统基线，二进制 + `plugins/` 目录），契约已转正 `mwdeploy.io/v1`，并在 Docker 真实 SSH 目标机下全部部署成功（含端口占用/断网/磁盘满/进程中断四类故障演练与断点续跑）。交付支持 systemd 托管、平台/插件分包与离线全量包。凭据轮换、RPM/DEB 打包未纳入本期范围。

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
| 交付 | 单二进制（内嵌前端与契约 Schema），无外部依赖；支持平台/插件分包、离线全量包与 systemd 托管 |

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

## 快速开始

```bash
# 1) 从发布包运行（推荐）
# Windows 发布包（zip）
./build.ps1 -Package
# Linux 发布包（tar.gz，可在 Windows 上交叉编译）
./build.ps1 -Target linux-amd64 -Package
# 解压 dist/mwdeploy-<version>-<os>-<arch>.zip 或 .tar.gz 后：
./mwdeploy --config config.example.yaml
# Windows 可执行文件名为 mwdeploy.exe
# 浏览器打开 http://localhost:8080
# 首次启动会打印 admin 初始密码；插件从可执行文件同级的 plugins/ 加载

# 2) 源码运行（开发；此时没有 <exeDir>/plugins，需显式指定插件目录）
go run ./cmd/mwdeploy --plugins-dir ./examples/plugins --config config.example.yaml

# 3) 假执行器模式：无需真实主机即可完整演示
MWDEPLOY_EXECUTOR_MODE=fake MWDEPLOY_ADMIN_PASSWORD=admin12345 \
  go run ./cmd/mwdeploy --plugins-dir ./examples/plugins --addr :8080
```

演示路径：登录 → 「系统设置 / 凭据管理」新建凭据 → 「主机」添加 3 台主机（fake 模式下会返回模拟 facts）→ 「中间件目录」直接可见 Redis / MySQL / Nginx / RabbitMQ / Elasticsearch / Logstash / OpenJDK / Prometheus / Node Exporter / Grafana / XXL-JOB / Nacos / MinIO 与「系统基线」共 14 个随包插件 → 选择 Redis 哨兵 → 选择 3 台主机 → 填参数 → 创建实例 → 「开始部署」→ 在任务详情页查看阶段进度、步骤表与实时日志。

> 部署中间件前如需统一处理 SELinux、防火墙、swap、文件句柄、内核参数（含 ES 的 `vm.max_map_count`）与透明大页，可先创建并部署「系统基线」插件实例。

> 插件管理页用「随包 / 自定义」区分来源；把插件目录复制到 `plugins.dir`（默认 `./data/plugins`）即可覆盖同名同版本的随包插件，无需重启。

```bash
# 前端开发模式（热更新，/api 代理到 :8080）
cd web && npm install && npm run dev

# 一键构建（Windows 默认 windows-amd64）
./build.ps1
./build.ps1 -Target linux-amd64
# 仅构建后端（复用已内嵌前端）
./build.ps1 -SkipWeb
# 打包：一体化 / 平台与插件分包 / 离线全量包（含全部安装包、SHA256SUMS）
./build.ps1 -Package
./build.ps1 -PackagePlatform -PackagePlugins
./build.ps1 -PackageOffline
# 清理构建产物（保留 web/node_modules）
./build.ps1 -Clean
# 一键构建（Linux/macOS）
make build

# 测试与插件校验
go test ./... -count=1
go run ./cmd/mwdeploy plugin validate ./examples/plugins/redis
```

> 配置项见 `config.example.yaml`；假执行器仅用于演示与测试，真实部署请使用 `executor.mode: ssh`。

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
| [docs/07-install-guide.md](docs/07-install-guide.md) | 安装与运维手册：目录规划、systemd 托管、监控告警、备份恢复、升级与故障演练 | 运维 |
| [docs/08-single-node-production-guide.md](docs/08-single-node-production-guide.md) | **生产环境单机中间件部署指南**：用控制台在一台生产服务器上安装 14 个内置插件，只讲单机拓扑；含界面截图、依赖顺序、完成判定与生产注意事项 | 运维 / 最终用户 |

**推荐阅读顺序**：`README → 01 → 02 → 05 → 示例插件 → 03/04（按角色）`；准备在生产主机部署内置中间件：`07 → 08`。

---

## 目录结构

```text
.
├── cmd/mwdeploy/            # 服务入口 + plugin validate CLI
├── internal/
│   ├── api/                 # 路由、中间件、处理器、审计
│   ├── service/             # 主机、凭据、插件、实例、任务用例、保留策略
│   ├── plugin/              # 清单解析、四层校验、注册表热加载
│   ├── engine/              # Planner、Runner、动作执行、变量与表达式
│   ├── executor/            # SSH/SFTP 执行器、facts 采集、假执行器
│   ├── baseline/            # 10 个系统基线模块
│   ├── template/            # 模板渲染与自定义函数
│   ├── metrics/             # Prometheus 指标
│   ├── store/               # GORM 模型与仓储
│   ├── ws/                  # 事件总线与 WebSocket
│   └── webfs/               # 内嵌前端静态资源
├── schema/                  # 插件契约 JSON Schema（v1，内嵌进平台二进制）
├── deploy/                  # systemd 单元、install.sh / uninstall.sh
├── web/                     # React + TS + AntD 控制台
├── docs/                    # 设计文档（1–7，含安装与运维手册）
├── examples/plugins/        # 14 个插件包（打包时复制为发布包的 plugins/）
├── test/
│   ├── docker/              # Docker 容器端到端验证与故障快照验证
│   └── drill/               # 故障演练脚本（断网/端口占用/磁盘满/中断）
├── config.example.yaml
├── Makefile / build.ps1
└── README.md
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
apiVersion: mwdeploy.io/v1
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
| `nginx` | ✅ | Keepalived VIP 双机 | VIP 校验、`rolling` 发布、命令软链、默认配置软链 |
| `rabbitmq` | ✅ | 集群（3–5 节点） | Erlang Cookie 分发、插件启用、STOMP、CLI locale 处理、分区检测 |
| `elasticsearch` | ✅ | 集群（3–9 节点） | 内核参数强依赖、bootstrap checks、堆配置、分片校验 |
| `logstash` | ✅ | 多实例批量（1–10 节点） | 管道配置、JVM 调优、批量部署 |
| `openjdk` | ✅ | –（可多机安装） | 解压安装 JDK、`JAVA_HOME`、全局命令软链 |
| `prometheus` | ✅ | – | TSDB、自监控、`promtool` 配置校验、可追加 scrape_configs |
| `node-exporter` | ✅ | –（1–100 台批量） | 主机指标采集、可配置端口、textfile collector |
| `grafana` | ✅ | – | SQLite 后端、管理员初始化、`/api/health` 校验 |
| `xxl-job` | ✅ | 多节点共享 MySQL（2–10 节点） | 外部 MySQL 连接参数化、SQL 单次幂等初始化、Java/Spring Boot 服务 |
| `nacos` | ✅ | 集群（3–9 节点 + 外部 MySQL） | 外部 MySQL 参数化建库建表、`cluster.conf` 渲染、Raft 端口校验 |
| `minio` | ✅ | – | S3 对象存储、minio/mc 二进制安装与软链、凭据 env 文件注入、健康端点校验 |
| `os-baseline` | ✅ | –（主机基线，1–100 台批量） | SELinux/防火墙/swap/ulimit/sysctl/THP/chrony |

> 安装包不入库，插件清单中的 `software[].source` 同时记录官方 URL、本地 `files/` 路径和 SHA256；`checksums.txt` 覆盖插件文本文件，修改插件文件后需重新生成。`examples/plugins/download-packages.ps1` 可按清单批量下载安装包。

---

## 新增一个中间件

1. 复制最接近的示例目录到 `examples/plugins/`，改 `metadata`、`software`、`topologies`。
2. 按 7 个阶段填写 `steps/*.yaml`，复用内置 `baseline` 模块（hosts/selinux/swap/ulimit/sysctl/firewalld/chrony/timezone/thp/users）。
3. `mwdeploy plugin validate ./examples/plugins/your-plugin` 校验，并生成 `checksums.txt`。
4. 选择分发方式：

| 方式 | 操作 | 适用场景 |
| --- | --- | --- |
| **随发布包分发** | 放到 `examples/plugins/` 后执行 `./build.ps1 -Package` 或 `./build.ps1 -Target linux-amd64 -Package`（或 `make web package`），插件随包提供 | 发行版、离线交付、开箱即用 |
| **现场投放** | 直接把目录复制到 `plugins.dir`（默认 `./data/plugins`），500ms 内热加载，无需重启 | 现场修补、私有插件、灰度验证 |

自定义目录中**同名同版本**的插件会覆盖随包版本，便于快速替换；删除自定义目录后自动回落到随包版本。

> `software.source.type: file` 的安装包统一放在插件根目录的 `files/` 下，`source.file` 与 `upload.src` 使用相对路径（如 `files/redis-5.0.14.tar.gz`）。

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

## 里程碑（M1–M5 已全部完成）

| 里程碑 | 内容 | 状态 |
| --- | --- | --- |
| M1 | 骨架：配置/DB/鉴权/主机/凭据/插件加载 + `plugin validate` CLI | ✅ |
| M2 | 引擎：Planner + Runner + SSH 执行器 + 实时日志（redis 单机闭环） | ✅ |
| M3 | 高可用闭环：角色分配、集群阶段、续跑、快照、健康校验 | ✅ |
| M4 | 十类中间件/运行时与系统基线插件全覆盖 + 失败注入测试 | ✅（14 个插件，Docker 真实 SSH 目标机全量验证） |
| M5 | 生产就绪：审计与日志保留、指标与可观测面板、分包与离线安装包、Linux 交叉编译、systemd 托管、运维手册与故障演练、契约转正 `v1` | ✅（凭据轮换、RPM/DEB 打包未纳入本期） |

后续演进（角色组、升级/回滚、Agent 模式）见 [docs/06-roadmap-risk.md](docs/06-roadmap-risk.md)。
