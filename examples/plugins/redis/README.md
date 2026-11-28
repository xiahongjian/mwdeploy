# Redis 部署插件（示例参考实现）

本插件是 `mwdeploy.io/v1alpha1` 规范最完整的参考实现，涵盖单机与主从哨兵两种拓扑。

## 拓扑

| 拓扑 | 节点数 | 角色 | 说明 |
| --- | --- | --- | --- |
| `standalone` | 1 | `server` | 单实例，含 RDB/AOF 配置 |
| `sentinel` | 3–9 | `master`(1) + `replica`(2–8) + `sentinel`(共置) | 每个节点同时运行 Redis 与 Sentinel，哨兵数 = 节点数（要求奇数） |

哨兵为 `assign: colocated` 角色：不额外占用主机，由 `master`/`replica` 的 `alsoRuns` 带入。3 节点即 1 主 2 从 3 哨兵，`sentinelQuorum` 建议为 2。

## 部署流程要点

| 阶段 | 关键动作 |
| --- | --- |
| precheck | OS/架构/内存/磁盘/端口/编译依赖/sudo |
| baseline | hosts、SELinux→permissive、关 swap、ulimit 65535、sysctl `redis` profile、关 THP、chrony、端口放行 |
| install | 创建 `redis` 用户与目录 → 分发源码包 → 编译安装 |
| configure | 渲染 `redis.conf`、systemd unit；哨兵拓扑额外渲染 `sentinel.conf` 与 unit |
| start | 启动服务并等待端口 |
| cluster | 等待从节点同步完成 → 等待哨兵互相发现 → 校验哨兵一致指向主节点 |
| verify | PING、角色、持久化目录、版本、哨兵监控 |

从节点通过配置文件中的 `replicaof` 建立复制，因此 `cluster` 阶段只做等待与断言，不执行 `REPLICAOF` 命令，重复执行安全。

## 参数

见 `schema/params.json`。敏感项：`password`（`secret: true`，日志脱敏、API 不回显）。

## 已知约束

- **示例中的 `software[0].source.sha256` 为占位符**，必须替换为官方 `redis-7.2.5.tar.gz` 的 SHA256，否则 `upload` 阶段校验失败。
- 需要目标机具备编译工具链（`gcc`、`make`）；离线环境建议改为 `files/` 内置二进制并跳过编译。
- `redis.conf` 与 sentinel 配置均带 `# managed-by: mwdeploy` 标记，用于幂等探测，人工修改该行会导致重复渲染。
- 哨兵配置写入 `{{ dataDir }}/sentinel/` 而非 `/etc`，因为 Sentinel 需要原地重写配置文件（`CONFIG REWRITE`），目录必须对 `redis` 用户可写。
- 关闭 SELinux 请按企业规范选择 `permissive` 或 `disabled`（本示例为 `permissive`，避免要求重启）。

## 本地校验

```bash
mwdeploy plugin validate ./examples/plugins/redis
```
