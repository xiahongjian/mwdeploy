# Elasticsearch 部署插件（示例）

覆盖单机与 3–9 节点集群，当前仅支持 Elasticsearch 6.8.12（需目标机预装 Java 8/11），并在安装时自动安装 IK 分词器与 ingest-attachment 插件。

## 拓扑

| 拓扑 | 节点数 | 角色 | 说明 |
| --- | --- | --- | --- |
| `standalone` | 1 | `node` | 单节点，master + data + ingest |
| `cluster` | 3–9 | `node` | 通过 `nodeRoles` 参数调整各节点角色 |

## 关键实现说明

1. **bootstrap checks**：ES 启动前会校验 `vm.max_map_count ≥ 262144`、`memlock unlimited`（开启 `bootstrap.memory_lock` 时）、`nofile ≥ 65535`。这些全部由 `baseline` 阶段的 `sysctl(es)`、`ulimit`、`thp` 模块完成，任一缺失会导致节点直接退出。
2. **堆大小**：`jvm.options` 中 `-Xms`/`-Xmx` 固定为同一值，`start` 阶段用 `rolling` 顺序逐节点启动，避免同时启动造成选主风暴。
3. **选主**：6.8.12 使用 `discovery.zen.ping.unicast.hosts` 与 `discovery.zen.minimum_master_nodes`。
4. **角色**：将 `nodeRoles` 展开为 `node.master` / `node.data` / `node.ingest`，默认 `master,data,ingest`。
5. **插件**：`install` 阶段上传并以 `elasticsearch` 用户安装 `analysis-ik` 与 `ingest-attachment`，安装后用 `elasticsearch-plugin list` 校验。
6. **磁盘保护**：`verify` 断言数据盘使用率 < 85%，避免触发 ES 默认低水位只读。
7. **端口**：9200（HTTP）、9300（transport）。

## 已知约束

- 示例未开启 X-Pack 安全（`xpack.security.enabled: false`）。生产环境必须开启 TLS 与认证，并补充证书分发步骤（`upload` + `elasticsearch-certutil`）。
- 未配置 ILM、快照仓库与跨集群复制。
- ES 6.8.12 包未内置 JDK，`precheck` 会检查 `java -version`，需先在目标机安装 Java 8 或 11。
- 内核要求：6.8.12 支持 3.x（如 CentOS 7）。
- `files/` 中仍保留 8.13.4 安装包，但 manifest 已不再声明该版本，当前不会部署。
