# 07 安装与运维手册

> 面向生产环境部署 MWDeploy 自身（不是被管理的中间件）。单二进制交付，无外部依赖。

---

## 1. 运行环境

| 项 | 要求 |
| --- | --- |
| 操作系统 | Linux x86_64 / arm64（RHEL 8+、Ubuntu 20.04+、Debian 11+）；Windows 可用于开发 |
| 内存 | ≥ 512MB（平台自身）；并发任务多时建议 2GB |
| 磁盘 | ≥ 1GB（元数据库 + 安装包缓存） |
| 网络 | 平台需可访问目标主机 22 端口；离线环境需准备安装包与插件包 |
| 依赖 | 无（`CGO_ENABLED=0` 静态编译，SQLite 为纯 Go 实现） |

---

## 2. 目录规划

```
/opt/mwdeploy/                   # 发布包解压根目录
├── mwdeploy                     # 可执行文件
└── plugins/                     # 随包插件（必须与可执行文件同级）
/usr/local/bin/mwdeploy          # 指向 /opt/mwdeploy/mwdeploy 的软链
/etc/mwdeploy/config.yaml        # 配置（只读，install.sh 已将数据路径指向 STATE_DIR）
/var/lib/mwdeploy/master.key     # 主密钥（0600，首次启动自动生成）
/var/lib/mwdeploy/mwdeploy.db    # SQLite 数据库
/var/lib/mwdeploy/plugins/       # 自定义插件目录（可覆盖随包版本）
/var/lib/mwdeploy/artifacts/     # 安装包缓存（可选）
/var/log/mwdeploy/               # 日志（若配置输出到文件）
```

```bash
# 解压发布包（内含 mwdeploy、plugins/、deploy/install.sh 与 deploy/mwdeploy.service）
sudo unzip mwdeploy-<version>-linux-amd64.zip -d /tmp
cd /tmp/mwdeploy-<version>-linux-amd64
sudo ./deploy/install.sh
```

安装脚本会完成：创建 `mwdeploy` 系统用户与目录、安装二进制与 `plugins/` 到 `/opt/mwdeploy`、
生成 `/etc/mwdeploy/config.yaml`（已存在则保留）、安装并启用 systemd 单元。
可用 `MWDEPLOY_PREFIX` / `MWDEPLOY_CONFIG_DIR` / `MWDEPLOY_STATE_DIR` 覆盖路径，`--skip-service` 跳过服务启动。
卸载：`sudo ./deploy/uninstall.sh`（默认保留配置与数据，`--purge` 一并删除）。

> 插件目录按**可执行文件所在目录**定位：软链启动时仍解析到 `/opt/mwdeploy/mwdeploy`，
> 因此 `plugins/` 必须与真实二进制同级，不能只复制二进制到 `/usr/local/bin`。

**离线安装包**：`./build.ps1 -Target linux-amd64 -PackageOffline` 生成 `mwdeploy-<version>-linux-amd64-offline.tar.gz`，
除上述内容外还包含 `docs/`、`download-packages.ps1`、所有插件的 `files/` 安装包缓存以及整包 `SHA256SUMS`，
适用于无外网环境。离线校验：

```bash
cd mwdeploy-<version>-linux-amd64-offline
sha256sum -c SHA256SUMS
sudo ./deploy/install.sh
```

---

## 3. 配置

```bash
sudo cp config.example.yaml /etc/mwdeploy/config.yaml
sudo vi /etc/mwdeploy/config.yaml
```

生产建议：

| 配置项 | 建议值 | 原因 |
| --- | --- | --- |
| `server.addr` | `:8080` 或反向代理后 `127.0.0.1:8080` | 仅内网暴露 |
| `database.driver` | `sqlite`（默认）| 单实例足够；多实例或多任务并发 >20 时切 MySQL |
| `auth.bootstrapAdmin.password` | 留空 | 首次启动生成随机密码并打印日志 |
| `plugins.dir` | `/var/lib/mwdeploy/plugins` | 自定义插件目录；同名同版本覆盖随包插件 |
| `plugins.watch` | `true` | 投放新插件后自动加载 |
| `plugins.trust.enabled` | 生产建议 `true` | 校验 `checksums.txt`，防止插件被篡改 |
| `plugins.trust.publicKeyFile` | 团队公钥路径 | 配合 `mwdeploy plugin sign` 使用 |
| `executor.mode` | `ssh` | `fake` 仅用于演示 |
| `executor.maxParallelHosts` | 20（默认）| 目标机 `sshd` 的 `MaxStartups` 通常为 10:30:100 |
| `security.masterKeyFile` | `/var/lib/mwdeploy/master.key` | 必须备份 |

主密钥可用环境变量替代：

```bash
export MWDEPLOY_MASTER_KEY=$(head -c 32 /dev/urandom | base64)
```

> 主密钥丢失后，已保存的凭据无法解密，必须重新录入。

---

## 4. systemd 托管

发布包的 `deploy/mwdeploy.service`（与仓库 `deploy/mwdeploy.service` 一致）已由 `install.sh` 安装到
`/etc/systemd/system/mwdeploy.service`：

```ini
[Unit]
Description=MWDeploy Middleware Deployment Platform
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=mwdeploy
Group=mwdeploy
WorkingDirectory=/var/lib/mwdeploy
ExecStart=/opt/mwdeploy/mwdeploy --config /etc/mwdeploy/config.yaml
Restart=on-failure
RestartSec=5
LimitNOFILE=65535
# 若使用环境变量提供主密钥，取消注释并填入（也可用 EnvironmentFile）：
# Environment=MWDEPLOY_MASTER_KEY=xxxxxxxx
# EnvironmentFile=-/etc/mwdeploy/mwdeploy.env
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/mwdeploy
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now mwdeploy
sudo journalctl -u mwdeploy -f
# 首次启动从日志中获取 admin 初始密码
```

---

## 5. 反向代理（可选）

Nginx 示例（负责 TLS 与 WebSocket 升级）：

```nginx
server {
    listen 443 ssl;
    server_name deploy.example.com;

    ssl_certificate     /etc/nginx/ssl/deploy.crt;
    ssl_certificate_key /etc/nginx/ssl/deploy.key;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    # WebSocket 任务日志流
    location /api/v1/tasks/ {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 3600s;
    }
}
```

---

## 6. 初始配置流程

1. 登录 → 「系统设置 → 凭据管理」创建 SSH 凭据（密码或私钥，支持 sudo 密码）。
2. 「主机」添加目标主机，选择凭据，点击「探测」确认可达并采集系统信息。
3. 「中间件目录」选择中间件与拓扑 → 选主机 → 填参数 → 确认变更 → 创建实例。
4. 实例详情页「开始部署」，在任务详情页观察七个阶段与逐主机日志。
5. 失败时：定位到具体步骤 → 修复环境 → 「续跑失败节点」。

> 平台就绪后，内置插件在一台生产服务器上的单机部署方法、配图和生产注意事项见 [08 生产环境单机中间件部署指南](08-single-node-production-guide.md)。

---

## 7. 插件运维

```bash
# 校验（发布前必做）
mwdeploy plugin validate /var/lib/mwdeploy/plugins/redis

# 生成摘要（在插件目录内）
find . -type f ! -name 'checksums.txt' ! -name 'checksums.txt.sig' -print0 \
  | sort -z | xargs -0 sha256sum > checksums.txt

# 签名（Ed25519，需与平台配置的公钥配对）
mwdeploy plugin sign ./redis --key ~/.mwdeploy/plugin.key
```

随包插件位于 `<可执行文件目录>/plugins`（默认 `/opt/mwdeploy/plugins`），升级时整体替换该目录即可，无需重新编译。
投放自定义插件只需把目录复制到 `plugins.dir`，平台在 500ms 去抖后自动重载；重载失败会保留上一可用版本并在插件页展示错误。
自定义目录中同名同版本的插件会覆盖随包版本，删除后自动回落到随包版本。

---

## 8. 备份与恢复

| 对象 | 方法 |
| --- | --- |
| 元数据库 | `sqlite3 /var/lib/mwdeploy/mwdeploy.db ".backup '/backup/mwdeploy-$(date +%F).db'"`（运行中也可安全备份） |
| 主密钥 | 单独离线保存 `/var/lib/mwdeploy/master.key`，与数据库分开存放 |
| 插件目录 | 直接打包 `plugins/`（纯文本，体积极小） |
| 配置 | 纳入配置管理（Ansible/Git） |

恢复顺序：停服务 → 还原 DB → 还原 master.key → 还原插件目录 → 启动。

> 数据库与 master.key 必须配对恢复，否则凭据不可用。

---

## 9. 监控与告警

| 指标 | 说明 |
| --- | --- |
| `GET /healthz` | 进程存活 |
| `GET /readyz` | 数据库可用 |
| `GET /metrics` | Prometheus 文本格式 |
| `mwdeploy_tasks_finished_total{status="failed"}` | 失败任务计数，建议配置告警 |
| `mwdeploy_events_dropped_total` | 事件丢弃（慢消费者），持续增长说明前端连接异常或负载过高 |
| `mwdeploy_ssh_active_connections` | SSH 连接数，接近 `maxParallelHosts × 2` 时需扩容 |

建议告警规则：

```yaml
- alert: MWDeployTaskFailures
  expr: increase(mwdeploy_tasks_finished_total{status="failed"}[15m]) > 0
  annotations:
    summary: "MWDeploy 有任务失败，请到任务中心查看"
```

---

## 10. 升级

```bash
# 1. 备份
sqlite3 /var/lib/mwdeploy/mwdeploy.db ".backup '/backup/mwdeploy-pre-upgrade.db'"
cp /var/lib/mwdeploy/master.key /backup/

# 2. 替换二进制与插件（插件不随二进制更新，必须同步替换 plugins/；install.sh 可直接用于升级）
sudo unzip mwdeploy-<version>-linux-amd64.zip -d /tmp
cd /tmp/mwdeploy-<version>-linux-amd64
sudo ./deploy/install.sh

# 3. 验证
curl -fsS http://127.0.0.1:8080/readyz
```

数据库迁移在启动时自动执行（仅新增表/列/索引）。**升级前请确认插件 `platform.compat` 覆盖新版本**，不满足的插件会被标记为 `incompatible`，已有实例仍可查看与续跑。

> 若曾基于已下线的软件版本创建实例（例如 Redis 7.2.5），升级后重建计划会提示「软件版本不存在」，需删除重建或手工修正 `clusters.software_version`。

---

## 11. 常见问题

| 现象 | 排查 |
| --- | --- |
| 启动报「主密钥加载失败」 | 检查 `master.key` 是否为 32 字节 base64；或环境变量是否合法 |
| 登录后立即 401 | JWT 密钥由主密钥派生，主密钥变更会使旧 token 失效，重新登录即可 |
| 插件显示 `invalid` | 到插件页展开错误列表，按字段路径修复后重新扫描 |
| 插件显示 `untrusted` | `checksums.txt` 与文件不一致，重新生成摘要；或签名公钥不匹配 |
| 任务卡在 `pending` | 检查服务日志；进程重启会把运行中任务标记为 `failed(interrupted)`，可续跑 |
| 部署报 `host_unreachable` | 确认平台到目标机 22 端口、凭据、`sudo -n` 可用 |
| 日志不刷新 | 反向代理未开启 WebSocket 升级；或前端检测到断线（顶部黄条） |
| 目标机 `too many authentication failures` | 凭据配置了多把密钥/密码，目标机 `MaxAuthTries` 过小；精简凭据 |

---

## 12. 故障演练

上线前建议在独立的测试环境执行故障演练，验证「前置校验拦截 → 失败现场快照 → 环境恢复后续跑」闭环。
`test/drill/run-drill.ps1` 基于 Docker 目标容器注入四类故障：

| 场景 | 故障注入 | 预期阶段 | 恢复后 |
| --- | --- | --- | --- |
| `port-conflict` | 目标机占用 6379 | `precheck` 失败 | 续跑成功 |
| `network` | 目标机 `systemctl stop ssh` | `precheck` 失败（`host_unreachable`） | 续跑成功 |
| `disk-full` | `/opt/redis` 挂载 1MB tmpfs | `install` 失败（`No space left on device`） | 续跑成功 |
| `interrupted` | 平台进程重启 | 任务标记 `failed(interrupted)` | 续跑成功 |

```powershell
./test/drill/run-drill.ps1           # 一键起停容器并跑全部场景
./test/drill/run-drill.ps1 -Reuse    # 复用已启动的 test/docker 环境
```

结果写入 `test/drill/last-drill-result.txt`。失败现场快照（配置阶段失败后的备份、渲染文件与目录）
可用 `test/docker/verify-snapshot.ps1` 专项验证。演练仅操作 `test/docker` 临时容器，详见 `test/drill/README.md`。
