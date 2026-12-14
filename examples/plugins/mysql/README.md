# MySQL 部署插件（示例）

覆盖单机与 InnoDB Cluster（Group Replication + MySQL Router）两种拓扑，支持选择 8.0.36（默认）与 8.0.42（glibc 2.17，兼容 CentOS 7）两个服务端版本。

## 拓扑

| 拓扑 | 节点数 | 角色 | 说明 |
| --- | --- | --- | --- |
| `standalone` | 1 | `server` | 单实例 |
| `innodbcluster` | 3–9 | `primary`(1) + `secondary`(2–8) + `router`(共置) | 单主模式，每个 MySQL 节点共置一个 Router |

Router 为 `assign: colocated` 角色，由 `primary`/`secondary` 的 `alsoRuns` 带入，不额外占用主机。

## 关键实现说明

1. **初始化方式**：`mysqld --initialize-insecure` 初始化空密码实例，`start` 阶段通过 stdin 执行 `ALTER USER` 设置 root 密码，并创建/更新 `root@'%'`、`GRANT ALL PRIVILEGES ... WITH GRANT OPTION`，密码不出现在命令行（`redactStdin: true`）。`my.cnf` 显式设置 `bind-address=0.0.0.0`。
2. **密码策略**：插件不校验 root 密码强度，仅要求非空；服务端若另行启用 `validate_password` 组件，仍可能拒绝弱密码。
3. **幂等**：`init-root-password` 的 `check` 同时验证本地 root 密码与 `root@'%'` 是否存在，成功即跳过；`root@'%'` 密码始终会被更新为当前参数值。
4. **GTID**：所有拓扑统一开启 `gtid_mode=ON` 与 `enforce_gtid_consistency=ON`，单机实例也具备复制/恢复能力；`verify` 阶段会校验该值。
5. **binlog**：统一使用 ROW 格式，`binlog_expire_logs_seconds=2592000` 保留 30 天；`sync_binlog=1`，`max_binlog_size=512M`。
6. **单机精简**：`report_host`、`report_port`、`log_replica_updates`、`binlog_checksum=NONE`、`group_replication_*` 仅在 `innodbcluster` 拓扑写入；单机拓扑不保留这些集群专属参数。
7. **Group Replication**：集群模式下 `report_host` 使用主机名（依赖 baseline 写入的 hosts），`group_replication_local_address` 使用节点 IP + `grLocal` 端口；`start_on_boot=OFF` 由 MySQL Shell 接管集群生命周期。
8. **Router**：`--bootstrap` 从集群读取元数据生成 `mysqlrouter.conf`，随后由独立 systemd 单元托管；`start-router` 使用 `rolling` 顺序，逐个节点确认读写端口可用。
9. **端口**：3306（MySQL）、33060（X Protocol）、33061（GR 本地地址）、6446/6447（Router 读写/只读）。
10. **命令软链**：`install` 阶段把 `mysql`、`mysqladmin`、`mysqldump`、`mysqlbinlog`、`mysqlcheck`、`mysqlimport`、`mysqlpump`、`mysqlshow`、`mysqlslap`、`mysql_upgrade`、`mysql_tzinfo_to_sql`、`mysql_secure_installation`、`mysqld`、`mysqld_safe`、`mysqld_multi`、`myisamchk`、`perror` 软链到 `/usr/local/bin`，部署后可直接调用，无需输入完整安装路径。

## 依赖的 artifacts

平台需要预先缓存以下文件（`upload` 的 `src` 使用 `artifacts://` 协议）：

```
mysql/<version>/mysql-8.0.36-linux-glibc2.28-x86_64.tar.xz
mysql/<version>/mysql-8.0.42-linux-glibc2.17-x86_64.tar.xz
mysql-shell/<version>/mysql-shell-8.0.36-linux-glibc2.28-x86_64.tar.gz
mysql-router/<version>/mysql-router-8.0.36-linux-glibc2.28-x86_64.tar.xz
```

也可将 `upload.src` 改为 `files/` 内置路径实现完全离线。

## 已知约束与风险

- `mysql-shell` / `mysql-router` 仍使用 8.0.36 包；8.0.42 目前只提供服务端 tarball，集群拓扑如需完全同版本需补充对应 Router/Shell 包。
- 示例为单主模式（`multiPrimary: false`）。多主需额外评估冲突检测与应用改造。
- `clone` 恢复方式要求目标节点磁盘空间不小于源库；大库场景应评估网络与时间窗口。
- Group Replication 对时间同步敏感，`baseline` 已强制 `chrony` 校验。
- Router 与 MySQL 共置会争抢 CPU，生产建议独立部署 Router 节点。
- 示例未配置 TLS（`--ssl-mode`），生产需补充证书分发与 `require_secure_transport`。
