# Grafana 插件

安装 Grafana 12.4.17，使用本地 SQLite 数据库，默认监听 3000。

## 参数

- `installDir`：安装目录，默认 `/opt/grafana`
- `dataDir`：数据目录，默认 `/var/opt/grafana`
- `configDir`：配置目录，默认 `/etc/opt/grafana`
- `logDir`：日志目录，默认 `/var/opt/grafana/log`
- `pluginDir`：插件目录，默认 `/var/opt/grafana/plugins`
- `provisioningDir`：provisioning 目录，默认 `/etc/opt/grafana/provisioning`
- `domain`：访问域名/IP，用于生成 `root_url`
- `adminUser` / `adminPassword`：初始管理员账号
- `anonymousEnabled`：是否允许匿名访问，默认 false

## 端口

| 名称 | 端口 | 用途 |
| --- | --- | --- |
| `web` | 3000 | Grafana Web UI 与 API |

## 目录

- 安装：`/opt/grafana`
- 配置：`/etc/opt/grafana/grafana.ini`
- 数据：`/var/opt/grafana`
- 插件：`/var/opt/grafana/plugins`
- Provisioning：`/etc/opt/grafana/provisioning`
- systemd：`/etc/systemd/system/grafana-server.service`

## 说明

- 默认使用 SQLite，数据库文件为 `{{ dataDir }}/grafana.db`。
- 管理员密码仅在首次初始化数据库时生效；已有数据库时修改参数不会重置密码。
- 如果需要通过 Prometheus 监控 Grafana，可在 Prometheus 中抓取 `:3000/metrics`。
- 如果目标机已存在非 mwdeploy 管理的 `grafana-server.service`，precheck 会失败并要求先处理。
