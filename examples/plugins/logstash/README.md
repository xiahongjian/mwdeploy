# Logstash 插件

安装 Logstash 6.8.12，按提供的 `logstash.conf` 启动日志管道，将 MCS/OCS TCP JSON 日志写入 Elasticsearch。

## 参数

- `esHosts`：Elasticsearch 地址，必填；多个地址用英文逗号分隔，例如：
  `http://10.3.4.170:9200,http://10.3.4.171:9200`
- `javaHome`：可选；Logstash 6.8 需要 Java 8 或 11。留空时使用系统 `PATH` 中的 `java`。
- `heapSize`：JVM 堆大小，默认 `1g`。
- `queueType`：`persisted` 或 `memory`，默认 `persisted`。

## 端口

| 名称 | 端口 | 用途 |
| --- | --- | --- |
| `mcs` | 5602 | MCS JSON Lines 输入 |
| `ocs` | 5603 | OCS JSON Lines 输入 |
| `api` | 9600 | Logstash 监控 API，仅监听 127.0.0.1 |

## 多节点部署

拓扑支持选择 1–64 台主机，每台主机安装并启动一个独立 Logstash 实例：

- 每个节点的 `node.name` 使用自身主机名，数据/日志/队列目录相互独立。
- 所有节点使用相同的 `logstash.conf` 和 `esHosts` 参数。
- Logstash 本身没有集群选主或成员协调；多节点之间不会自动组成集群。上游日志发送端需要通过负载均衡、DNS 轮询或应用侧分发，把流量分配到多个 5602/5603 端口。
- `cluster` 阶段是无操作占位，不会做节点间编排。

## 目录

- 安装：`/opt/logstash`
- 配置：`/etc/opt/logstash`
- 数据：`/var/opt/logstash/data`
- 日志：`/var/opt/logstash/log`
- systemd：`/etc/systemd/system/logstash.service`

## 说明

- 安装包 `files/logstash-6.8.12.tar.gz` 实际是未压缩 tar 包，安装步骤会自动识别 gzip/tar 两种格式。
- 配置模板位于 `templates/logstash.conf.tmpl`，渲染到 `/etc/opt/logstash/logstash.conf`；`hosts` 已改为读取 `esHosts` 参数，其余 input/filter/output 逻辑保持原样。
- `configure` 阶段会生成明确的 `pipelines.yml`（`pipeline.id: main`），避免使用 Logstash 默认的空 `pipelines.yml` 导致没有 pipeline 被加载。
- `configure` 阶段会执行 `logstash --config.test_and_exit` 校验配置。
- 如果目标机已存在非 mwdeploy 管理的 `logstash.service`，precheck 会失败并要求先处理。
