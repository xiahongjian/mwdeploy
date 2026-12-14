# 05 端到端部署流程与故障处置

> 本文以两个最复杂的高可用拓扑（Redis 主从哨兵、MySQL InnoDB Cluster）为主线，逐阶段说明插件如何表达编排、平台如何执行、失败如何定位与处置；其余中间件给出要点对照。
> 所有示例步骤均可在 `examples/plugins/` 中找到对应文件。

---

## 1. 执行模型回顾

```text
任务创建 → Planner 校验/展开 → 阶段串行执行 → 阶段内按 scope 扇出到主机
                                                      ↓
                    每步：when → check → actions → verify → 记录
```

三条不变式：

1. **阶段串行**，阶段内可并行/串行/滚动。
2. **步骤幂等**：`check` 通过即 `skipped(already_done)`。
3. **失败按 `onFailure`**：`abort` 立即停止后续阶段并保留现场。

---

## 2. Redis 主从 + 哨兵

### 2.1 拓扑与角色

```text
                     ┌──────────────────────────────┐
                     │  Sentinel 仲裁（3 个，奇数）  │
                     └──────────────────────────────┘
  10.0.0.11                    10.0.0.12                 10.0.0.13
  ┌─────────────┐             ┌─────────────┐           ┌─────────────┐
  │ master:6379 │───复制─────▶│replica:6379 │◀──复制────│replica:6379 │
  │ sentinel    │             │ sentinel    │           │ sentinel    │
  │  :26379     │             │  :26379     │           │  :26379     │
  └─────────────┘             └─────────────┘           └─────────────┘
```

| 角色 | 数量 | 说明 |
| --- | --- | --- |
| `master` | 1 | 下标固定为 0，`cluster.primaryIp` 取该节点 |
| `replica` | 2–8 | 配置中带 `replicaof`，启动即同步 |
| `sentinel` | 与节点数相同，必须奇数 | `assign: colocated`，由 master/replica 的 `alsoRuns` 带入 |

**为什么哨兵共置**：中小规模场景下哨兵资源占用极低（<50MB），独立三台机器成本高；共置后节点数 = 哨兵数，天然满足奇数要求，且任意单节点故障仍有 2 个哨兵存活，满足 `quorum=2`。

### 2.2 分阶段执行表

| 阶段 | 步骤 ID | 目标 | 关键动作 | 通过标准 |
| --- | --- | --- | --- | --- |
| precheck | `check-os` | 系统兼容 | 断言 OS 家族/版本/架构 | facts 满足 `platform.os` |
| precheck | `check-resources` | 容量 | 内存 ≥2048MB、根分区 ≥20GB | 断言通过 |
| precheck | `check-ports` | 端口可用 | `ss -lntp` 过滤 `:6379`/`:26379`，排除已有 redis | 无输出 |
| precheck | `check-build-deps` | 编译依赖 | `gcc`/`make`/`tar` 是否存在 | 无 `missing:` 输出 |
| precheck | `check-sudo` | 权限 | `sudo -n id -u` | 输出 `0` |
| baseline | `baseline-os` | 系统基线 | hosts / SELinux→permissive / 关 swap / ulimit 65535 / sysctl(redis) / THP never / chrony / 放行端口 | 各模块 `changed` 或 `already` |
| install | `ensure-user-dirs` | 用户与目录 | 创建 `redis` 用户、数据/日志/配置目录 | `id redis` 成功 |
| install | `upload-artifact` | 分发 | 上传源码包并校验 SHA256 | 摘要一致 |
| install | `compile-install` | 编译安装 | `make -j` + `make PREFIX=... install` | `redis-server --version` 匹配 |
| configure | `render-redis-conf` | 主配置 | 渲染 `redis.conf`（含 `replicaof`/`requirepass`/`masterauth`） | 5 个关键项存在 |
| configure | `render-redis-service` | 单元文件 | `redis.service` | 文件存在 |
| configure | `render-sentinel-conf` | 哨兵配置 | `sentinel monitor <name> <primaryIp> 6379 2` | 至少 4 条 `sentinel` 指令 |
| configure | `render-sentinel-service` | 单元文件 | `redis-sentinel.service` | 文件存在 |
| start | `reload-systemd` → `start-redis` | 启动 | `systemctl enable --now` + 端口等待 | `is-active` + 端口可连 |
| start | `start-sentinel` | 启动哨兵 | 同上 | 端口 26379 可连 |
| cluster | `wait-replica-sync` | 复制建立 | 轮询 `INFO replication` 直到 `master_link_status:up` | 全部从节点 up |
| cluster | `wait-sentinel-quorum` | 哨兵发现 | `SENTINEL sentinels <name>` 计数 ≥ quorum | 逐个哨兵通过 |
| cluster | `verify-sentinel-master` | 一致性 | 每个哨兵 `get-master-addr-by-name` 返回主节点 IP | 与 `cluster.primaryIp` 一致 |
| verify | `verify-ping` / `verify-role` / `verify-persistence` / `verify-version` / `verify-sentinel` | 终态校验 | 见 `steps/verify.yaml` | 全部通过 |

### 2.3 关键配置

`redis.conf`（从节点差异部分）：

```conf
requirepass '<password>'
masterauth  '<password>'
replicaof 10.0.0.11 6379
replica-read-only yes
appendonly yes
maxmemory 8gb
maxmemory-policy allkeys-lru
```

> 目录遵循 FHS：程序在 `/opt/redis`，配置在 `/etc/opt/redis`（Sentinel 运行时会写回该文件，属主为 `redis`），数据与日志分别在 `/var/opt/redis/data`、`/var/opt/redis/log`。

`sentinel.conf`：

```conf
port 26379
dir /var/opt/redis/data/sentinel
sentinel monitor prod-redis 10.0.0.11 6379 2
sentinel auth-pass prod-redis '<password>'
sentinel down-after-milliseconds prod-redis 10000
sentinel failover-timeout prod-redis 60000
sentinel parallel-syncs prod-redis 1
```

> `sentinel` 运行时会**重写自身配置文件**（记录发现的其他哨兵与从节点），因此该文件必须位于 `redis` 用户可写目录（示例放在 `dataDir/sentinel/`），不能放 `/etc` 只读目录。

### 2.4 验证命令

```bash
# 主从状态
redis-cli -a "$PASS" --no-auth-warning INFO replication
# 期望：role:master / role:slave + master_link_status:up

# 哨兵视图
redis-cli -p 26379 -a "$PASS" --no-auth-warning SENTINEL master prod-redis
redis-cli -p 26379 -a "$PASS" --no-auth-warning SENTINEL sentinels prod-redis
redis-cli -p 26379 -a "$PASS" --no-auth-warning SENTINEL get-master-addr-by-name prod-redis
```

### 2.5 故障场景

| 现象 | 根因 | 定位 | 处置 |
| --- | --- | --- | --- |
| `master_link_status:down` | `masterauth` 密码不一致 / 主节点未监听 / 防火墙 | `INFO replication` 看 `master_last_io_seconds_ago`；`redis-cli -h master PING` | 修正 `masterauth` 后 `CONFIG SET masterauth` 并 `REPLICAOF NO ONE` 再 `REPLICAOF host port`，或重渲染后重启 |
| 哨兵只看到 2 个中的 1 个 | 哨兵端口被防火墙拦截 / `bind` 错误 | `SENTINEL sentinels` 为空；`ss -lntp \| grep 26379` | 放行 26379；确认 `bind 0.0.0.0` |
| 哨兵判定主节点下线但不切换 | `quorum` 大于存活哨兵数 | `SENTINEL master` 的 `quorum` 字段 | quorum 调整为 ⌈n/2⌉+1；补足哨兵节点 |
| 切换后应用仍连旧主 | 客户端直连 IP 未走哨兵 | 应用连接串 | 应用侧改用哨兵地址；平台不负责客户端改造 |
| 重复部署 precheck 报端口占用 | 排除规则未覆盖进程名 | `ss -lntp` 输出的进程名 | 插件 `check-ports` 的 `grep -vi 'redis'` 已处理；自定义插件需同步 |
| 部署后 `nofile` 仍为 1024 | `limits.d` 对 systemd 服务无效 | `systemctl show redis -p LimitNOFILE` | baseline 的 `applyToSystemd: true` 已写 `DefaultLimitNOFILE`；需 `daemon-reexec` 并重启服务 |

---

## 3. MySQL InnoDB Cluster

### 3.1 拓扑与角色

```text
        ┌──────────────── MySQL Shell（管理，跑在平台侧命令通道）────────────────┐
        │                                                                        │
  10.0.0.21                 10.0.0.22                  10.0.0.23
  ┌──────────────┐          ┌──────────────┐           ┌──────────────┐
  │ mysqld:3306  │◀─ GR ───▶│ mysqld:3306  │◀── GR ───▶│ mysqld:3306  │
  │ GR:33061     │          │ GR:33061     │           │ GR:33061     │
  │ router:6446  │          │ router:6446  │           │ router:6446  │
  └──────────────┘          └──────────────┘           └──────────────┘
        ▲ 应用通过任一 Router 的 6446（读写）/ 6447（只读）访问
```

| 角色 | 数量 | 说明 |
| --- | --- | --- |
| `primary` | 1 | 引导节点，执行 `dba.createCluster` |
| `secondary` | 2–8 | 依次 `cluster.addInstance` |
| `router` | 与节点数相同 | `colocated`，`mysqlrouter --bootstrap` 生成配置 |

### 3.2 分阶段执行表

| 阶段 | 步骤 ID | 关键动作 | 幂等判定 |
| --- | --- | --- | --- |
| precheck | `check-os`/`check-resources`/`check-ports`/`check-deps`/`check-sudo` | OS、4G 内存、50G 磁盘、3306/33060/33061/6446/6447、`libaio`/`xz` | 始终执行 |
| baseline | `baseline-os` | hosts/SELinux/swap/ulimit/sysctl(mysql)/THP/chrony/端口 | 模块级幂等 |
| install | `ensure-user-dirs` | `mysql` 用户、`/opt/mysql`、`/var/opt/mysql/data`、`/etc/opt/mysql`、`/run/mysqld` | `id mysql` + 目录存在 |
| install | `upload-server` → `extract-server` | 上传 `.tar.xz` 并解压 | `mysqld --version` 匹配 |
| install | `link-binaries` | `mysql`/`mysqldump`/`mysqld` 等软链到 `/usr/local/bin` | 软链存在且可执行 |
| install | `init-datadir` | `mysqld --initialize-insecure` | `ibdata1` 存在 |
| install | `install-shell` | 解压 mysql-shell 并软链 | `mysqlsh --version` |
| install | `install-router` | 解压 mysql-router 并软链 | `mysqlrouter --version` |
| configure | `render-mycnf` | 渲染 `my.cnf`（GTID/GR/端口/binlog） | 标记行存在 |
| configure | `render-service` / `render-router-service` | 两个 systemd 单元 | 文件存在 |
| start | `start-mysqld` | 启动 + 等待 3306 | `is-active` |
| start | `init-root-password` | stdin 方式 `ALTER USER` + 创建 `root@'%'` | 新密码可登录 |
| cluster | `create-cluster` | `dba.createCluster(name, {gtidSetIsComplete:true})` | `cluster status` 含集群名 |
| cluster | `add-instances` | 逐个 `cluster.addInstance(..., {recoveryMethod:'clone'})` | 成员列表含该 IP |
| cluster | `prepare-router-user` | 创建 `mysqlrouter` 用户与目录 | `id mysqlrouter` |
| cluster | `bootstrap-router` | `mysqlrouter --bootstrap root@primary:3306 --user=mysqlrouter --directory=/opt/mysqlrouter` | `mysqlrouter.conf` 含 2 个 routing_strategy |
| cluster | `start-router` | 启动并等待 6446 | 端口可连 |
| verify | `verify-connect`/`verify-gtid`/`verify-group-replication`/`verify-router` | 版本、GTID、成员 ONLINE、经 Router 查询 | 全部通过 |

### 3.3 关键配置

`my.cnf`（集群拓扑差异部分）：

```ini
server_id=101                     # serverIdBase + node.index
report_host=mysql-01              # 必须可解析，依赖 baseline 的 hosts
gtid_mode=ON
enforce_gtid_consistency=ON
log_replica_updates=ON
binlog_format=ROW
plugin-load-add=group_replication.so
group_replication_local_address=10.0.0.21:33061
group_replication_group_seeds=10.0.0.21:33061,10.0.0.22:33061,10.0.0.23:33061
group_replication_start_on_boot=OFF
group_replication_bootstrap_group=OFF
group_replication_exit_state_action=READ_ONLY
```

> `group_replication_start_on_boot=OFF` 是有意为之：集群生命周期由 MySQL Shell 管理，避免节点重启后自行组网导致脑裂。平台重试时通过 `check` 判断集群已存在而跳过创建。

### 3.4 验证命令

```bash
# 集群视图
mysqlsh --uri root@10.0.0.21:3306 --js -- cluster status
# 期望：3 个成员 ONLINE，1 PRIMARY / 2 SECONDARY

# 成员视图
mysql -h10.0.0.21 -uroot -p -e \
  "SELECT MEMBER_HOST,MEMBER_STATE,MEMBER_ROLE FROM performance_schema.replication_group_members"

# Router
mysql -h10.0.0.21 -P6446 -uroot -p -e "SELECT @@port, @@read_only"
mysql -h10.0.0.21 -P6447 -uroot -p -e "SELECT @@port, @@read_only"   # 期望 read_only=1
```

### 3.5 故障场景

| 现象 | 根因 | 定位 | 处置 |
| --- | --- | --- | --- |
| `addInstance` 报 `The instance 'x' is not compatible with the cluster` | GTID 未开 / 版本不一致 / 已有数据 | `cluster.addInstance` 详细错误 | 确认 `gtid_mode=ON`；清空目标 `datadir` 重新初始化 |
| `Group Replication join failed` + 端口错误 | `grLocal` 端口被占 / 防火墙 | `ss -lntp \| grep 33061`；GR 错误日志 | 放行 33061；确认 `group_replication_local_address` |
| 节点 `MEMBER_STATE=ERROR` | 网络分区 / 时间不同步 | `performance_schema.replication_group_member_stats` | `cluster.rejoinInstance()`；校准 chrony |
| 全员重启后集群不存在 | `start_on_boot=OFF` 且未引导 | `cluster status` 报错 | `dba.rebootClusterFromCompleteOutage()`（人工） |
| Router 启动失败 | `mysqlrouter.conf` 端口占用 / 用户权限 | `journalctl -u mysqlrouter` | 检查 6446/6447；确认 `/opt/mysqlrouter` 属主 |
| `clone` 恢复超时 | 数据量大 / 磁盘不足 | addInstance 输出 `Clone donor` 进度 | 放宽 `timeout`；确保目标盘空间 ≥ 源库 |
| 应用写入失败 `READ_ONLY` | 主节点切换后 Router 未刷新 | Router 日志 `metadata refresh` | 等 5–10s；检查 Router 到集群连通性 |

### 3.6 人工回退（本期无自动回滚）

```bash
# 1. 停止服务
systemctl disable --now mysqlrouter mysqld

# 2. 解散集群（在存活节点执行）
mysqlsh --uri root@10.0.0.21:3306 --js -- dba.dropMetadataSchema({force: true})

# 3. 清理数据（确认无数据价值）
rm -rf /var/opt/mysql/data/* /etc/opt/mysql/mysqlrouter/*

# 4. 恢复配置备份
ls /etc/opt/mysql/my.cnf.bak.*    # 模板落盘前的备份
```

> 平台在任务失败时记录 `context_snapshot`（备份路径、已创建目录、已启动服务），UI 的"变更清单"直接读取该快照，按上述顺序人工处置即可。

---

## 4. 其余拓扑要点

### 4.1 Nginx 双机 + Keepalived

| 项 | 要点 |
| --- | --- |
| 拓扑 | 2 节点，`active`(MASTER, priority 150) + `standby`(BACKUP, priority 100) |
| VIP 校验 | `cluster-ha` 阶段在 active 上等待 `ip -o addr show` 出现 VIP，并确认 standby 未持有 |
| 防抖 | `nopreempt` + `weight -30`，主节点恢复后不自动抢回，避免 VIP 反复漂移 |
| 健康脚本 | `vrrp_script` 调 `/healthz`，`fall 3` / `rise 2`，避免瞬时抖动触发切换 |
| 常见问题 | `virtual_router_id` 冲突导致双主（同网段多套集群必须区分）；`auth_pass` 仅前 8 位有效 |
| 验证 | `curl http://<vip>/healthz` → 200；`systemctl stop nginx` 后 5–10s VIP 漂移 |

### 4.2 RabbitMQ 集群

| 项 | 要点 |
| --- | --- |
| 前置 | Erlang/OTP 26+；`hostname` 可解析（Erlang 分布式依赖） |
| Cookie | 全集群 `.erlang.cookie` 必须一致，示例由参数统一渲染 |
| 组建 | 从节点 `stop_app → reset → join_cluster rabbit@primary → start_app`，`order: serial` |
| 幂等 | `check` 用 `rabbit_nodes:all_running()` 数量，避免已入群节点被 `reset` |
| 分区 | `pause_minority`，并断言 `list_partitions() == 0` |
| 队列 | 生产用 quorum queue；classic mirrored queue 在 4.0 已移除 |
| 验证 | `rabbitmqctl cluster_status`；管理台 `http://<ip>:15672` |

### 4.3 Elasticsearch 集群

| 项 | 要点 |
| --- | --- |
| 前置 | `vm.max_map_count ≥ 262144`、`memlock unlimited`、`nofile 65535`、关闭 THP |
| 堆 | `-Xms = -Xmx`，≤ 物理内存 50%，≤ 31g |
| 选主 | `cluster.initial_master_nodes` 列全部主机名（仅首次生效） |
| 启动 | `order: rolling`，逐节点等待 HTTP 就绪，避免同时启动选主风暴 |
| 校验 | `_cluster/health` 非 red、`number_of_nodes == N`、无未分配主分片、数据盘使用率 <85% |
| 常见问题 | `bootstrap checks failed` 通常是 memlock 或 max_map_count；`node.roles` 配置错误导致无 master |

---

## 5. 失败定位方法论

### 5.1 从任务到根因

```text
1. 任务详情 → 失败阶段（红色时间线）
2. 阶段 → 失败步骤 + 失败主机（步骤表按 status 过滤）
3. 步骤 → 展开行看 stderr 尾部 / 错误信息 / 尝试次数
4. 仍不明确 → 下载诊断包（plan + facts 摘要 + 全部命令）
5. 复现 → 用「任务 → 命令清单」找到实际执行的命令，手工在目标机执行
```

### 5.2 常见错误码映射

| 错误码 | 含义 | 首查项 |
| --- | --- | --- |
| `host_unreachable` | SSH 连不上 | 网络、sshd、端口 |
| `host_auth_failed` | 认证失败 | 凭据、`authorized_keys` 权限、sudo 密码 |
| `timeout` | 命令超时 | 是否交互式命令、是否在等待锁、编译是否需要更长时间 |
| `commandFailed` | 退出码非 0 | stderr 尾部；`systemctl status`；`journalctl -u` |
| `assertFailed` | 断言不满足 | 断言表达式与 `message`；对照变量实际值 |
| `pluginError` | 变量缺失 / 模板渲染失败 | 插件 `validate` 结果；`params` 是否缺字段 |

### 5.3 重试策略选择

| 场景 | 建议 |
| --- | --- |
| 网络抖动、SSH 断开 | 直接重试（`transportError` 自动重试） |
| 端口尚未监听 | 用 `wait` 而非增加重试次数 |
| 集群组建（addInstance/join_cluster） | `times: 1~2`，间隔 30s；先确认前置节点健康 |
| 编译安装 | `times: 0`，失败通常需修环境而非重跑 |
| 断言失败 | 不重试，属逻辑/配置错误 |

---

## 6. 部署前检查清单

- [ ] 主机已登记且 `status=reachable`，facts 已采集
- [ ] 节点 SSH 互通、`sudo -n true` 可执行
- [ ] 时间同步正常（偏差 < 500ms）
- [ ] `hosts` 能解析所有节点主机名
- [ ] 目标端口未被占用（含 Router/GR/EPMD 等次要端口）
- [ ] 数据盘挂载正确且可用空间满足 `minDiskGB`
- [ ] 安装包 SHA256 已替换为官方值（示例为占位符）
- [ ] 已确认将修改的系统配置（SELinux/swap/ulimit/sysctl/防火墙）
- [ ] 已有回退方案（快照/备份/可重装）
