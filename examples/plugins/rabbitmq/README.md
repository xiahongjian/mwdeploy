# RabbitMQ 部署插件（示例）

覆盖单机与 3–5 节点集群，当前版本为 RabbitMQ 4.2.9，使用 Erlang/OTP 27.3.4.11；支持 RHEL/CentOS 7（RPM）与 Ubuntu 22.04（deb）。

## 拓扑

| 拓扑 | 节点数 | 角色 | 说明 |
| --- | --- | --- | --- |
| `standalone` | 1 | `broker` | 单节点，启用 management 与 prometheus |
| `cluster` | 3–5 | `broker` | Erlang 分布式集群，元数据全节点复制 |

## 关键实现说明

1. **Erlang 依赖**：RabbitMQ 4.2.9 需要 Erlang/OTP 27+。`install` 阶段按目标系统选择本地 Erlang 包并安装，随后断言 OTP 主版本 ≥ 27：
   - RHEL/CentOS 7：`files/erlang-27.3.4.11-1.el7.x86_64.rpm`（yum/dnf localinstall）；
   - Ubuntu 22.04：`files/erlang-27.3.4.11-1.ubuntu22.04-debs.tar.gz`（官方 Erlang 仓库的 17 个 OTP 27.3.4.11 deb 包，解压后 `dpkg -i` 安装；依赖 `libssl3`/`libtinfo6`/`procps`/`adduser` 等 Ubuntu 22.04 基础包）。
2. **Cookie 一致**：`.erlang.cookie` 由参数 `erlangCookie` 统一渲染，`0400` 属主 `rabbitmq`。这是集群组建失败最常见的原因，参数说明中已强调不可随意变更。
3. **`rabbitmqctl` 包装脚本**：`<installDir>/bin/rabbitmqctl-mw`（`/usr/local/bin/rabbitmqctl-mw` 为软链接）以 `runuser -u rabbitmq` 执行并固定 `HOME`，避免 root 读取错误 cookie 路径导致 `unable to connect to node`。同时设置 `ELIXIR_ERL_OPTIONS=+fnu`，避免 RabbitMQ 4.x 的 Elixir CLI 在 latin1 locale 下输出编码警告。所有 `runuser` 调用前都会 `cd` 到 rabbitmq 可访问的数据目录，否则 Erlang 会因当前目录不可读报 `no_dot_erlang.boot eacces`。
4. **集群组建**：从节点按 `order: serial` 依次 `stop_app → reset → join_cluster → start_app`；`check` 依据 `rabbit_nodes:all_running()` 数量判断是否已入群，避免重复 `reset` 清空元数据。
5. **分区处理**：`cluster_partition_handling = pause_minority`，并在 `cluster` 阶段断言 `rabbit_nodes:list_partitions()` 为 0。
6. **端口**：5672（AMQP）、61613（STOMP）、15672（管理）、15692（Prometheus）、4369（EPMD）、25672（Erlang 分发）。
7. **插件**：默认启用 `rabbitmq_management`、`rabbitmq_prometheus`、`rabbitmq_stomp`、`rabbitmq_consistent_hash_exchange` 和 `rabbitmq_delayed_message_exchange`。其中延迟消息插件来自 `files/rabbitmq_delayed_message_exchange-4.2.0.ez`，安装阶段复制到 `plugins/` 目录，启动阶段通过 `rabbitmq-plugins enable` 启用，并在启用后重启 RabbitMQ 以确保 management/STOMP listener 生效。

## 队列类型建议

示例未创建队列（属于业务侧）。生产建议使用 **quorum queue** 而非 classic mirrored queue：

```bash
rabbitmqadmin declare queue name=orders durable=true arguments='{"x-queue-type":"quorum"}'
```

quorum queue 基于 Raft，3 节点可容忍 1 节点故障，且不再有镜像队列的同步阻塞问题。

## 已知约束

- 操作系统支持：RHEL/CentOS 7（Erlang RPM 为 el7）与 Ubuntu 22.04（Erlang deb，依赖 libssl3）；Ubuntu 20.04（libssl1.1）与 24.04 暂未适配。
- 安装包使用本地 `files/` 下的 RabbitMQ 4.2.9、Erlang 27.3.4.11 RPM 与 Ubuntu 22.04 deb 归档；替换版本时需同步更新 `manifest.yaml` 与 `checksums.txt`。
- `default_user` / `default_pass` 仅在节点数据目录为空时生效；若 `dataDir` 已有数据，修改参数不会重置密码，需用 `rabbitmqctl change_password` 处理。
- `reset` 会清除该节点的元数据（队列定义等由集群同步，数据目录中的消息会丢失），因此 `check` 必须准确。
- RabbitMQ 4.x 已移除 classic mirrored queue，生产队列建议使用 quorum queue。
