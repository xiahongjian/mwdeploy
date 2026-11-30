# 系统基线插件（os-baseline）

在部署中间件之前，对目标主机批量应用操作系统基线配置。它不是"装软件"的插件，而是把平台内置的 10 个基线模块组合成一个可独立部署、可审计的插件。

## 适用场景

- 新机器上线前统一初始化：SELinux、防火墙、swap、文件句柄、内核参数、透明大页、时间同步、时区、hosts。
- 为 Elasticsearch 准备运行环境：`vm.max_map_count=262144`、`memlock unlimited`、关闭 THP、关闭 swap。
- 为 Redis / MySQL / RabbitMQ / Nginx 切换对应的内核参数模板。

## 拓扑

| 拓扑 | 节点数 | 角色 | 说明 |
| --- | --- | --- | --- |
| `hosts` | 1–100 | `node` | 每台主机独立执行，无集群语义；`cluster` 阶段只做标记文件确认 |

## 参数

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `selinuxState` | `permissive` | `permissive` 立即生效；`disabled` 写入配置并标记需重启；`enforcing` 恢复强制模式 |
| `firewallState` | `stopped` | `stopped` 关闭 firewalld/ufw；`keep` 保持现状 |
| `swapEnabled` | `false` | 关闭时注释 `/etc/fstab` 的 swap 条目并执行 `swapoff -a` |
| `timeSync` | `true` | 启用 chrony/chronyd 并校验偏移 |
| `timezone` | `Asia/Shanghai` | 系统时区 |
| `manageHosts` | `true` | 把实例内其它节点的 hostname/IP 写入 `/etc/hosts` |
| `sysctlProfile` | `es` | 可选 `es`/`common`/`redis`/`mysql`/`rabbitmq`/`nginx` |
| `maxMapCount` | `262144` | 覆盖 `vm.max_map_count` |
| `swappiness` | `1` | 覆盖 `vm.swappiness` |
| `nofile` / `nproc` | `65535` / `4096` | 写入 `/etc/security/limits.conf` 与 systemd 默认限制 |
| `memlock` | `unlimited` | ES 的 `bootstrap.memory_lock` 依赖该值 |
| `packages` | `libaio,numactl,tar` | 额外安装的软件包，已安装自动跳过；留空则跳过 install 阶段 |

## 执行顺序建议

1. 先创建 `os-baseline` 实例并部署（可选多台主机批量执行）。
2. 再创建中间件实例（Redis / MySQL / ES 等）。

中间件插件自身也会执行 baseline 阶段（保证单独部署时可用），本插件用于**前置统一治理**与**基线审计**，两者不冲突，重复执行是幂等的。

## 审计

每台主机会写入标记文件：

```json
{
  "managedBy": "mwdeploy",
  "plugin": "os-baseline",
  "host": "node-1",
  "profile": "es",
  "selinux": "permissive",
  "firewall": "stopped",
  "swapEnabled": false,
  "nofile": 65535,
  "nproc": 4096,
  "memlock": "unlimited",
  "maxMapCount": 262144,
  "swappiness": 1
}
```

路径：`/etc/mwdeploy/baseline.json`，可用于巡检与配置漂移比对。

## 校验

```bash
mwdeploy plugin validate ./examples/plugins/os-baseline
```
