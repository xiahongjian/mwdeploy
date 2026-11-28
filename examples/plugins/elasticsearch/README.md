# Elasticsearch 部署插件（示例）

覆盖单机与 3–9 节点集群。

## 拓扑

| 拓扑 | 节点数 | 角色 | 说明 |
| --- | --- | --- | --- |
| `standalone` | 1 | `node` | 单节点，master + data + ingest |
| `cluster` | 3–9 | `node` | 通过 `nodeRoles` 参数调整各节点角色 |

## 关键实现说明

1. **bootstrap checks**：ES 启动前会校验 `vm.max_map_count ≥ 262144`、`memlock unlimited`（开启 `bootstrap.memory_lock` 时）、`nofile ≥ 65535`。这些全部由 `baseline` 阶段的 `sysctl(es)`、`ulimit`、`thp` 模块完成，任一缺失会导致节点直接退出。
2. **堆大小**：`jvm.options` 中 `-Xms`/`-Xmx` 固定为同一值，`start` 阶段用 `rolling` 顺序逐节点启动，避免同时启动造成选主风暴。
3. **选主**：`cluster.initial_master_nodes` 列出全部节点主机名（依赖 baseline 写入的 hosts）。该配置仅在集群首次形成时生效，后续重启不会重置集群状态。
4. **角色**：`node.roles: [{{ params.nodeRoles }}]`，默认 `master,data,ingest`。超过 5 节点建议将 master 与 data 分离，通过不同参数组合部署两批节点（当前插件版本一集群一角色，分离部署需要拆分两个集群实例，属于后续演进点）。
5. **磁盘保护**：`verify` 断言数据盘使用率 < 85%，避免触发 ES 默认低水位只读。
6. **端口**：9200（HTTP）、9300（transport）。

## 已知约束

- `sha256` 为占位符，需替换。
- 示例未开启 X-Pack 安全（`xpack.security.enabled: false`）。生产环境必须开启 TLS 与认证，并补充证书分发步骤（`upload` + `elasticsearch-certutil`）。
- 未配置 ILM、快照仓库与跨集群复制。
- 单节点 `standalone` 拓扑仍会写入 `cluster.initial_master_nodes`，重启后集群名一致即可正常恢复。
- ES 8.x 自带 JDK，不需要目标机安装 Java；`ES_JAVA_HOME` 未设置，使用发行版内置 JDK。
