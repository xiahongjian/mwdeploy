# Nginx 部署插件（示例）

覆盖单机与 Keepalived VIP 双机高可用。

## 拓扑

| 拓扑 | 节点数 | 角色 | 说明 |
| --- | --- | --- | --- |
| `standalone` | 1 | `server` | 单实例，静态站点 + 可选反向代理 |
| `ha` | 2 | `active`(MASTER) + `standby`(BACKUP) + `keepalived`(共置) | VRRP 漂移 VIP，健康检查失败自动降权切换 |

## 实现要点

1. **源码编译**：`--with-http_ssl_module --with-http_v2_module --with-http_stub_status_module --with-stream`，依赖 `pcre2-devel`、`zlib-devel`、`openssl-devel`。安装后会通过 `nginx -V` 校验 `--with-stream` 已启用，并创建 `/usr/local/bin/nginx` 软链，使 `nginx` 命令可直接调用。
2. **默认配置路径**：`/opt/nginx/conf/nginx.conf` 会软链到 `/etc/opt/nginx/nginx.conf`，因此 `nginx -s reload`、`nginx -t` 与 systemd 使用同一份配置，PID 文件统一为 `/run/nginx/nginx.pid`。
3. **健康检查**：`/healthz` 返回 200，供 Keepalived `vrrp_script` 与本平台 `health` 共同使用。
4. **VIP 校验**：`cluster-ha` 阶段等待主节点持有 VIP（`ip -o addr show`），并确认备节点未持有，随后通过 VIP 发起真实请求。
5. **防脑裂**：`nopreempt` + `weight -30`，主节点回切需人工介入，避免抖动。
6. **`virtual_router_id` 必须同网段唯一**，多套集群共用二层网络时必须显式区分。

## 已知约束

- `sha256` 为占位符，需替换为官方值。
- 示例未配置 TLS 证书；`443` 端口已声明但未启用 `ssl`，生产需补充证书分发与 `ssl_certificate` 配置。
- Keepalived 通过系统包管理器安装，要求目标机可访问发行版仓库；离线环境需改为内置 RPM/DEB。
- 备节点不承载流量，容量规划按单节点全量考虑。
