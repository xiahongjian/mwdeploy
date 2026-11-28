# MySQL 部署插件（示例）

覆盖单机与 InnoDB Cluster（Group Replication + MySQL Router）两种拓扑。

## 拓扑

| 拓扑 | 节点数 | 角色 | 说明 |
| --- | --- | --- | --- |
| `standalone` | 1 | `server` | 单实例 |
| `innodbcluster` | 3–9 | `primary`(1) + `secondary`(2–8) + `router`(共置) | 单主模式，每个 MySQL 节点共置一个 Router |

Router 为 `assign: colocated` 角色，由 `primary`/`secondary` 的 `alsoRuns` 带入，不额外占用主机。

## 关键实现说明

1. **初始化方式**：`mysqld --initialize-insecure` 初始化空密码实例，`start` 阶段通过 stdin 执行 `ALTER USER` 设置 root 密码并创建 `root@'%'`，密码不出现在命令行（`redactStdin: true`）。
2. **幂等**：`init-root-password` 的 `check` 用新密码执行 `SELECT 1`，成功即跳过，因此重复执行安全。
3. **GTID**：`my.cnf` 在 `innodbcluster` 拓扑下开启 `gtid_mode=ON` 与 `enforce_gtid_consistency=ON`，单机拓扑关闭，避免不必要的 binlog 体积。
4. **Group Replication**：`report_host` 使用主机名（依赖 baseline 写入的 hosts），`group_replication_local_address` 使用节点 IP + `grLocal` 端口；`start_on_boot=OFF` 由 MySQL Shell 接管集群生命周期。
5. **Router**：`--bootstrap` 从集群读取元数据生成 `mysqlrouter.conf`，随后由独立 systemd 单元托管；`start-router` 使用 `rolling` 顺序，逐个节点确认读写端口可用。
6. **端口**：3306（MySQL）、33060（X Protocol）、33061（GR 本地地址）、6446/6447（Router 读写/只读）。

## 依赖的 artifacts

平台需要预先缓存以下文件（`upload` 的 `src` 使用 `artifacts://` 协议）：

```
mysql/<version>/mysql-8.0.36-linux-glibc2.28-x86_64.tar.xz
mysql-shell/<version>/mysql-shell-8.0.36-linux-glibc2.28-x86_64.tar.gz
mysql-router/<version>/mysql-router-8.0.36-linux-glibc2.28-x86_64.tar.xz
```

也可将 `upload.src` 改为 `files/` 内置路径实现完全离线。

## 已知约束与风险

- `software[0].source.sha256` 为占位符，必须替换为官方值。
- 示例为单主模式（`multiPrimary: false`）。多主需额外评估冲突检测与应用改造。
- `clone` 恢复方式要求目标节点磁盘空间不小于源库；大库场景应评估网络与时间窗口。
- Group Replication 对时间同步敏感，`baseline` 已强制 `chrony` 校验。
- Router 与 MySQL 共置会争抢 CPU，生产建议独立部署 Router 节点。
- 示例未配置 TLS（`--ssl-mode`），生产需补充证书分发与 `require_secure_transport`。
