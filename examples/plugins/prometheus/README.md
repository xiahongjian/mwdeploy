# Prometheus 插件

安装 Prometheus 3.13.5，提供单机指标采集与时序数据库。

## 参数

- `installDir`：安装目录，默认 `/opt/prometheus`
- `dataDir`：TSDB 数据目录，默认 `/var/opt/prometheus/data`
- `configDir`：配置目录，默认 `/etc/opt/prometheus`
- `scrapeInterval`：默认采集间隔，默认 `15s`
- `retentionTime`：数据保留时间，默认 `15d`
- `retentionSize`：数据保留大小，默认 `0`（不限制）
- `extraScrapeConfigs`：可选，直接追加到 `scrape_configs` 下的 YAML
- `webEnableLifecycle`：是否启用 `POST /-/reload`，默认 true
- `webEnableAdminAPI`：是否启用管理 API，默认 false

## 端口

| 名称 | 端口 | 用途 |
| --- | --- | --- |
| `web` | 9090 | Prometheus Web UI、API 与 `/metrics` |

## 目录

- 安装：`/opt/prometheus`
- 配置：`/etc/opt/prometheus/prometheus.yml`
- 数据：`/var/opt/prometheus/data`
- systemd：`/etc/systemd/system/prometheus.service`

## 说明

- `configure` 阶段会执行 `promtool check config` 校验配置。
- 默认只采集 Prometheus 自身；需要采集其他目标时，在 `extraScrapeConfigs` 中追加 `scrape_configs` 列表项。
- 如果目标机已存在非 mwdeploy 管理的 `prometheus.service`，precheck 会失败并要求先处理。
