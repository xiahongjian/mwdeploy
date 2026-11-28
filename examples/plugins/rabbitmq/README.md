# RabbitMQ 部署插件（示例）

覆盖单机与 3–5 节点集群。

## 拓扑

| 拓扑 | 节点数 | 角色 | 说明 |
| --- | --- | --- | --- |
| `standalone` | 1 | `broker` | 单节点，启用 management 与 prometheus |
| `cluster` | 3–5 | `broker` | Erlang 分布式集群，元数据全节点复制 |

## 关键实现说明

1. **Erlang 依赖**：RabbitMQ 3.13 需要 Erlang/OTP 26+。`install` 阶段通过系统包管理器安装 `erlang-nox`（Debian）或 `erlang`（RHEL，必要时启用 EPEL），并断言 OTP 主版本 ≥ 26。
2. **Cookie 一致**：`.erlang.cookie` 由参数 `erlangCookie` 统一渲染，`0400` 属主 `rabbitmq`。这是集群组建失败最常见的原因，参数说明中已强调不可随意变更。
3. **`rabbitmqctl` 包装脚本**：`/usr/local/bin/rabbitmqctl-mw` 以 `runuser -u rabbitmq` 执行并固定 `HOME`，避免 root 读取错误 cookie 路径导致 `unable to connect to node`。
4. **集群组建**：从节点按 `order: serial` 依次 `stop_app → reset → join_cluster → start_app`；`check` 依据 `rabbit_nodes:all_running()` 数量判断是否已入群，避免重复 `reset` 清空元数据。
5. **分区处理**：`cluster_partition_handling = pause_minority`，并在 `cluster` 阶段断言 `rabbit_nodes:list_partitions()` 为 0。
6. **端口**：5672（AMQP）、15672（管理）、15692（Prometheus）、4369（EPMD）、25672（Erlang 分发）。

## 队列类型建议

示例未创建队列（属于业务侧）。生产建议使用 **quorum queue** 而非 classic mirrored queue：

```bash
rabbitmqadmin declare queue name=orders durable=true arguments='{"x-queue-type":"quorum"}'
```

quorum queue 基于 Raft，3 节点可容忍 1 节点故障，且不再有镜像队列的同步阻塞问题。

## 已知约束

- `sha256` 为占位符，需替换。
- 目标机需可访问发行版仓库以安装 Erlang；离线环境需内置 Erlang RPM/DEB 或使用预置 Erlang 的镜像。
- `default_user` / `default_pass` 仅在节点数据目录为空时生效；若 `dataDir` 已有数据，修改参数不会重置密码，需用 `rabbitmqctl change_password` 处理。
- `reset` 会清除该节点的元数据（队列定义等由集群同步，数据目录中的消息会丢失），因此 `check` 必须准确。
