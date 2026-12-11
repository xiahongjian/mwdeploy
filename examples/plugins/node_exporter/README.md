# Node Exporter 插件

安装 Node Exporter 1.13.1，为 Prometheus 提供主机级 CPU、内存、磁盘、网络等指标。

## 参数

- `installDir`：安装目录，默认 `/opt/node_exporter`
- `metricsPort`：指标端口，默认 `9100`
- `textfileDir`：textfile collector 目录，默认 `/var/lib/node_exporter/textfile_collector`
- `enableTextfileCollector`：是否启用 textfile collector，默认 true
- `logLevel`：日志级别，默认 info
- `extraArgs`：额外启动参数，原样追加到 systemd `ExecStart`

## 端口

| 名称 | 端口 | 用途 |
| --- | --- | --- |
| `metrics` | 9100（可由 `metricsPort` 覆盖） | Prometheus 抓取 `/metrics` |

## 目录

- 安装：`/opt/node_exporter`
- textfile：`/var/lib/node_exporter/textfile_collector`
- systemd：`/etc/systemd/system/node_exporter.service`

## 说明

- 支持一次选择 1–100 台主机批量安装，每台主机独立运行一个 Agent。
- 默认启用 textfile collector；如需自定义指标，将 `.prom` 文件写入 `textfileDir`。
- 如果目标机已存在非 mwdeploy 管理的 `node_exporter.service`，precheck 会失败并要求先处理。
- 在 Prometheus 中添加抓取目标时，job 可参考：

```yaml
- job_name: node
  static_configs:
    - targets: ["10.0.0.10:9100", "10.0.0.11:9100"]
```
