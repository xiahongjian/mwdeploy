# 06 实施路线、风险与取舍

> 本文回答三个问题：**先做什么、会遇到什么、为什么这样取舍**。

---

## 1. 实施路线

### M0 设计资产（本期已完成）

| 项 | 交付 |
| --- | --- |
| 架构设计 | `docs/01-architecture.md` |
| 插件规范 | `docs/02-plugin-spec.md` |
| 主机与基线 | `docs/03-host-baseline.md` |
| 数据与接口 | `docs/04-data-model-api.md` |
| 端到端流程 | `docs/05-deploy-workflows.md` |
| 示例插件 | `examples/plugins/{redis,mysql,nginx,rabbitmq,elasticsearch}` |

**验收**：一名未参与设计的工程师可依据文档实现插件加载器；一名运维可依据示例写出新中间件插件。

### M1 平台骨架（2–3 周）

| 任务 | 关键点 |
| --- | --- |
| 工程初始化 | `cmd/mwdeploy`、`internal/*`、`go:embed` 前端、配置加载（viper）、slog |
| 数据库 | GORM 自动迁移 12 张表、仓储接口、SQLite/MySQL 双驱动 |
| 认证与 RBAC | 登录、JWT、三角色中间件、首次启动引导管理员 |
| 主机与凭据 | CRUD、AES-256-GCM 加密、SSH 连通性测试、facts 采集（复合脚本一次往返） |
| 插件注册表 | 目录扫描、manifest 解析（`yaml.Node` 保序）、引用校验、状态落库、`GET /plugins` |
| CLI 子命令 | `mwdeploy plugin validate <dir>`（先于 Web 实现，插件开发依赖它） |

**验收**：可登录、可登记 3 台主机并看到 facts、插件列表正确显示 5 个示例包及状态。

### M2 执行引擎（3–4 周）

| 任务 | 关键点 |
| --- | --- |
| Planner | 参数 Schema 校验、拓扑/角色分配、端口冲突、变量装配、步骤展开、计划快照 |
| Runner | 7 阶段调度、`scope` 扇出、`when` 求值、`check` 幂等、重试退避、失败聚合 |
| Executor | SSH 连接池、`command`/`script`/`upload`/`template`/`wait`/`assert`/`sleep` |
| 模板引擎 | text/template + sprig + 自定义函数、未知变量检测、渲染预览（dry-run） |
| 事件与日志 | 事件总线、WS 推送、批量落库、脱敏、补拉接口 |
| 基线库 | 10 个 module 实现 + 单元测试（用容器或 mock 命令） |

**验收**：用 `redis` 插件在 1 台主机完成单机部署，任务日志实时可见；重复执行全部 `already_done`。

### M3 高可用闭环（2–3 周）

| 任务 | 关键点 |
| --- | --- |
| 集群拓扑 | 节点/角色分配 UI 与 API、`colocated` 角色展开、端口冲突动态校验 |
| 集群阶段 | `order: serial/rolling`、上游失败隔离、`onFailure` 策略 |
| 续跑 | 失败步骤续跑、`resume_from`、`onlyFailedNodes`、`check` 复用 |
| 快照 | 失败时记录备份路径/已创建目录/已启动服务 |
| 健康校验 | `verify` 阶段汇总、按检查项展示、`rolling` 闸门 |

**验收**：3 节点 Redis 哨兵部署成功；人为 kill 一个从节点后重试可修复；中途取消后可续跑。

### M4 五类中间件打磨（4–6 周）

| 插件 | 主要工作量 | 当前状态 |
| --- | --- | --- |
| MySQL InnoDB Cluster | mysqlsh 输出解析、Router 生命周期、clone 超时与大库场景 | 假执行器端到端通过；真实主机待演练 |
| RabbitMQ | Erlang 版本兼容矩阵、Cookie 管理、quorum queue 最佳实践 | 假执行器端到端通过；真实主机待演练 |
| Elasticsearch | bootstrap checks 全量校验、堆与角色规划、磁盘水位保护 | 假执行器端到端通过；真实主机待演练 |
| Nginx | Keepalived 漂移测试、VIP 冲突检测 | 假执行器端到端通过；VIP 漂移待演练 |
| Redis | 哨兵切换演练、密码轮换路径 | 假执行器端到端通过（含二次部署幂等）；切换演练待做 |

**已完成**（本轮）：
- 六个插件（五个中间件 + 系统基线）在假执行器下各自完成「创建实例 → 部署 → 成功」，共 7 个用例纳入 `internal/api` 集成测试。
- 修复插件缺陷：`range` 内根变量需用 `$.` 引用（MySQL `my.cnf` 集群种子）、nginx `vrrpPassword` 长度、ES `nodeRoles` 类型。
- 假执行器补齐代表性输出：`_cluster/health` 的 `number_of_nodes`/`unassigned_primary_shards`、`df -P`、`uname -r`、Erlang OTP 版本、`rabbit_nodes:all_running()`。
- 故障注入回归：步骤重试后成功、`onFailure: continue` 不阻断后续（任务标 failed）、断点续跑前置阶段 `carried_over`、同计划二次执行全部 `already_done`。

**验收**：5 类中间件 × 单机/高可用共 10 个场景全部通过；每个场景有失败注入测试（断网、端口占用、磁盘满）。当前完成假执行器层面（5 个高可用拓扑 + 1 个单机场景的回归骨架），真实主机与单机拓扑需在 M5 阶段补齐。

### M5 生产就绪（已完成）

| 任务 | 说明 | 状态 |
| --- | --- | --- |
| 审计与合规 | 全量命令审计（写操作中间件 + 脱敏）、日志保留策略；凭据轮换未纳入本期 | ✅（凭据轮换除外） |
| 可观测性 | `/metrics` 指标埋点、任务成功率面板、慢步骤 Top N | ✅ |
| 安装交付 | systemd unit、安装/卸载脚本、平台/插件分包、离线全量安装包（含 SHA256SUMS）；RPM/DEB 打包未纳入本期 | ✅（RPM/DEB 除外） |
| 文档与演练 | 运维手册（`docs/07`）、故障演练脚本（`test/drill`）、插件开发指南定稿、契约转正 `mwdeploy.io/v1`、契约 Schema 内嵌 | ✅ |

**验收**：14 个插件在 Docker 真实 SSH 目标机全部部署通过并产出 `health=passed`；端口占用、断网、磁盘满、平台进程中断四类故障演练通过；`go test ./...`、`plugin validate` 与 `checksums.txt` 全部通过。

**总工期估算**：单人全栈约 4–5 个月；2 人（后端 + 前端/插件）约 2.5–3 个月。

---

## 2. 风险清单

| 编号 | 风险 | 影响 | 概率 | 缓解措施 |
| --- | --- | --- | --- | --- |
| R1 | SSH 长任务中断（编译、clone 恢复） | 任务失败、环境半成品 | 高 | `wait` + 幂等 `check` + 分步执行；编译类步骤独立阶段并放宽超时；失败后从该步续跑 |
| R2 | 插件 `check` 写得不准 | 误跳过（漏部署）或重复执行（破坏数据） | 高 | validate 强制校验；提供"检查模拟"命令 `mwdeploy plugin check --dry-run`；示例中统一用标记文件/版本号判定 |
| R3 | 半失败现场难以回滚 | 环境脏、需人工介入 | 高 | `context_snapshot` 记录变更；文档给出每类中间件回退命令；模板落盘前备份 |
| R4 | 密码/密钥泄露 | 安全事件 | 中 | AES-GCM 加密、`secret` 参数脱敏、stdin 传递、审计不落明文、配置文件 0640 |
| R5 | 插件包投毒 | 任意命令执行 | 中 | 动作白名单、摘要校验、Ed25519 签名、目录权限检查、`strictCommandPolicy` |
| R6 | SELinux/防火墙差异导致失败 | 部署中断 | 高 | 基线模块统一处理 + precheck 探测；Debian 无 SELinux 时返回 `not_applicable` |
| R7 | 时间不同步导致集群异常 | 选举失败、数据不一致 | 中 | baseline 强制 chrony 校验；集群插件 `verify` 断言 |
| R8 | 大文件分发带宽打满 | 影响生产网络 | 中 | artifacts 缓存 + 单主机只传一次；可选 SFTP 限速；>50 主机自动降并发 |
| R9 | SQLite 并发写瓶颈 | 任务状态更新延迟 | 低 | WAL 模式 + 单写者 + 批量写；超过 20 并发任务建议切 MySQL |
| R10 | 计划快照膨胀 | DB 体积增长 | 低 | gzip 压缩（约 1:8）；任务保留 90 天；快照可只保留结构与参数摘要 |
| R11 | 拓扑角色模型不够表达（如 ES master/data 分离） | 需拆集群实例 | 中 | 当前用参数折中；v1.1 引入 `roleGroups`（一个集群多角色组，每组独立主机池） |
| R12 | 中间件版本快速迭代 | 插件维护成本 | 中 | `software[]` 多版本声明；`platform.compat` 解耦；插件版本独立演进 |
| R13 | 目标机 sshd 限制（MaxStartups） | 并发连接被拒 | 中 | 单主机最多 2 条命令通道；批量操作分批；失败重试退避 |
| R14 | 用户误在生产执行危险基线 | 生产事故 | 中 | 危险模块二次确认、变更预览、`confirmDangerous` 标志、审计留痕 |

---

## 3. 关键取舍

### 3.1 声明式插件 vs 代码插件

选择声明式，代价是无法表达任意逻辑。实践中的兜底手段：

| 需求 | 表达方式 |
| --- | --- |
| 条件分支 | `when` 表达式 |
| 循环（按节点生成配置） | 模板 `range` + `discovery.seed_hosts` 等 |
| 解析命令输出 | `assert` 引用 `result.stdout`；复杂解析用 `script` |
| 等待外部状态 | `wait until: command/cluster` |
| 特殊安装逻辑 | `script`（但仍受动作白名单约束） |

**红线**：如果某中间件的部署必须依赖复杂状态机（如 K8s 控制面），应评估是否适合本平台，而不是无限扩展 DSL。

### 3.2 Agentless vs Agent

Agentless 让落地成本最低，但承受 R1/R13。v2.0 计划增加 Agent：

- `executor.Executor` 接口已预留，新增 `AgentExecutor` 实现即可。
- Agent 带来的能力：断点续传、离线内网、实时资源采集、命令队列持久化。
- 迁移路径：集群级别配置 `executionMode: ssh | agent`，同集群内不可混用。

### 3.3 固定 7 阶段 vs 自由 DAG

固定阶段的收益是 UI/续跑/审计统一，代价是灵活性。补偿手段：

- 阶段内用 `order` 与多步骤表达顺序。
- `verify` 阶段可重复执行（健康巡检复用）。
- 未来若需 `upgrade`，通过 `apiVersion` 升级引入第 8 阶段，并在 Planner 中做版本分支。

### 3.4 日志 DB 为权威源

WebSocket 只做体验层，断线可补拉。代价是写放大，通过 200ms 批量 + 单任务 2MB 上限 + 30 天保留控制。

### 3.5 不做自动回滚（本期）

自动回滚需要对每个中间件编写"逆操作"，成本高且容易造成二次损坏（如回滚集群时误删数据）。本期策略：**记录变更 + 人工处置 + 文档指引**。演进方向：

1. 先做"安全回滚"：仅回滚配置文件（有备份）与服务状态。
2. 再做"集群解散"：调用中间件原生 API（`dba.dropMetadataSchema`、`rabbitmqctl forget_cluster_node`）。
3. 最后才考虑数据级回滚（依赖备份恢复能力）。

---

## 4. 扩展预留

| 能力 | 预留点 | 需要改动 |
| --- | --- | --- |
| 升级 | `manifest.reserved.upgrade` + 阶段 `upgrade` | 引擎新增阶段、Planner 版本分支、`apiVersion` 升级 |
| 回滚 | `reserved.rollback` + `context_snapshot` | 新增 `rollback` 任务类型，复用步骤 DSL |
| 卸载 | `reserved.uninstall` | 新增阶段或任务类型，需处理"数据是否保留"选项 |
| 备份恢复 | `reserved.backup` + 新动作 `download`/`exec_remote_tool` | 动作白名单扩展 |
| 监控 | `manifest.health` 可被定时任务复用 | 新增 `scheduler`，写指标表 + 告警通道 |
| 多集群管理 | Cluster 已按 `plugin+topology` 聚合 | 仅前端页面 |
| 凭据托管 | `credentials.provider` 字段 | 对接 Vault/KMS |
| Agent | `executor.Executor` | 新增实现 + 主机侧程序 |

---

## 5. 版本规划

| 版本 | 内容 | 兼容性 |
| --- | --- | --- |
| v0.1 | 设计文档 + 示例插件 | — |
| v0.2 | M1 骨架：主机/凭据/插件加载 | 新增，无破坏 |
| v0.3 | M2 引擎：单机部署闭环 | 插件规范冻结 `v1alpha1` |
| v0.5 | M3 高可用闭环 + 续跑 | 可能微调 `scope`/`retry` 字段 |
| v0.8 | M4 五类中间件全覆盖 | 稳定 |
| v1.0 | M5 生产就绪 | `apiVersion` 转正 `v1`（已完成，原 `v1alpha1` 插件需同步升级） |
| v1.1 | 角色组、升级/回滚 | 破坏性变更使用 `v1alpha2` 演进 |
| v2.0 | Agent 模式、监控 | 向后兼容 |

**插件兼容策略**：`platform.compat` 声明支持的平台版本区间；平台升级时，不满足区间的插件自动置 `incompatible`，已有集群仍可查看与重试。

---

## 6. 验收标准（平台级）

| 维度 | 标准 |
| --- | --- |
| 功能 | 5 类中间件 × 单机/高可用共 10 个场景部署成功率 100%（干净环境） |
| 幂等 | 重复执行同一部署任务，所有步骤应为 `skipped(already_done)` 或 `succeeded`，无副作用 |
| 续跑 | 在任意步骤中断后重试，最终达到与一次成功部署一致的状态 |
| 可观测 | 任务日志延迟 ≤ 1s；断线重连无丢帧；诊断包可独立定位问题 |
| 安全 | 凭据无明文落库/落日志；所有远端命令可审计；插件包可校验 |
| 性能 | 20 台主机并行部署单机中间件，端到端 ≤ 10 分钟（不含安装包下载） |
| 扩展 | 新增中间件仅新增插件目录，平台零改动（以 kafka 插件为验收用例） |

---

## 7. 下一步建议

1. **冻结 `v1` 契约**：已随 M5 转正为 `mwdeploy.io/v1`，后续破坏性变更走 `v1alpha2` 演进（见 `docs/02-plugin-spec.md` §11）。
2. **先做 CLI 的 `validate` 与 `render`**：比 Web 更快验证插件规范是否可用，也能让插件作者独立工作。
3. **用 redis 插件打通最小闭环**：单机 → 哨兵 → 续跑，三关通过后再并行开发其他插件。
4. **建立失败注入测试集**：端口占用、磁盘满、SSH 中断、密码错误，作为每个插件的回归用例。
5. **提前确定交付形态**：是否需要离线安装包、是否需要适配国产化 OS（麒麟/统信）的包管理与 SELinux 差异。
