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

## hosts 配置

`hosts` 模块只维护 `/etc/hosts` 中的托管区块（`# BEGIN MWDEPLOY MANAGED` … `# END MWDEPLOY MANAGED`），区块外内容保持不动，重复执行幂等。

| 参数 | 说明 |
| --- | --- |
| `entries` | 显式指定记录；**留空时自动使用 `cluster.hostsEntries`**（本实例全部节点的 `IP 主机名`） |
| `extra` | 在自动记录之后追加的自定义记录，每行一条 |
| `file` | 目标文件，默认 `/etc/hosts` |

本插件的写法：

```yaml
- type: baseline
  name: 配置 hosts
  when: "params.manageHosts"
  module: hosts
  params: {extra: "{{ .params.hostsEntries }}"}
```

效果：先写入集群内所有节点，再追加参数「额外 hosts 记录」中的内容，例如：

```text
10.0.0.11 node-1
10.0.0.12 node-2
10.0.0.13 node-3
10.0.0.10 vip.internal        # 来自 hostsEntries
10.0.0.20 monitor.internal    # 来自 hostsEntries
```

若想完全自己控制、不写集群节点，显式传 `entries`：

```yaml
params:
  entries: "10.0.0.11 node-1,10.0.0.12 node-2"
```

> `entries` / `extra` 均支持逗号分隔或多行文本。

## 内核参数模板（sysctl profile）

`sysctlProfile` 决定本插件贡献的基础键值；`maxMapCount`、`swappiness` 两个参数会覆盖本插件贡献中的同名键。最终 `/etc/sysctl.d/99-mwdeploy.conf` 由平台合并各插件贡献生成，os-baseline 默认优先级最高（100），不会被普通中间件插件的 profile 覆盖。

### common（通用）

| 键 | 值 | 作用 |
| --- | --- | --- |
| `fs.file-max` | 2097152 | 系统级文件句柄上限 |
| `net.core.somaxconn` | 65535 | accept 队列长度上限 |
| `net.ipv4.tcp_max_syn_backlog` | 65535 | SYN 半连接队列长度 |
| `net.ipv4.tcp_tw_reuse` | 1 | 复用 TIME_WAIT 连接，加快重连 |
| `net.ipv4.ip_local_port_range` | 10000 65000 | 可用本地端口范围 |
| `vm.swappiness` | 1 | 尽量不使用 swap |

### es（Elasticsearch）

| 键 | 值 | 作用 |
| --- | --- | --- |
| `vm.max_map_count` | 262144 | 单进程 mmap 区域上限；ES 低于该值会直接启动失败 |
| `vm.swappiness` | 1 | 尽量不使用 swap，避免 GC 抖动 |
| `net.ipv4.tcp_retries2` | 5 | 缩短 TCP 重传窗口，加快节点故障探测 |
| `fs.file-max` | 2097152 | 大量 segment 文件需要足够句柄 |

### redis

| 键 | 值 | 作用 |
| --- | --- | --- |
| `vm.overcommit_memory` | 1 | 允许内存超额分配，避免 BGSAVE fork 失败 |
| `net.core.somaxconn` | 1024 | 与 Redis `tcp-backlog` 默认值对齐 |
| `vm.swappiness` | 0 | 禁止换出，保证延迟稳定 |
| `fs.file-max` | 2097152 | 句柄上限 |

### mysql

| 键 | 值 | 作用 |
| --- | --- | --- |
| `vm.swappiness` | 1 | 尽量不使用 swap |
| `fs.aio-max-nr` | 1048576 | InnoDB 异步 IO 请求上限 |
| `net.ipv4.tcp_keepalive_time` | 600 | 长连接保活探测间隔 |
| `net.core.somaxconn` | 65535 | accept 队列长度 |

### rabbitmq

| 键 | 值 | 作用 |
| --- | --- | --- |
| `fs.file-max` | 1048576 | 每个连接都会占用句柄 |
| `net.ipv4.tcp_keepalive_time` | 300 | 更快发现失效连接 |
| `net.core.somaxconn` | 32768 | accept 队列长度 |

### nginx

| 键 | 值 | 作用 |
| --- | --- | --- |
| `net.ipv4.tcp_max_tw_buckets` | 262144 | TIME_WAIT 连接上限 |
| `net.ipv4.tcp_fin_timeout` | 15 | 缩短 FIN_WAIT 状态 |
| `net.core.somaxconn` | 65535 | 与 `listen backlog` 配合 |
| `fs.file-max` | 2097152 | 高并发连接需要足够句柄 |

> 需要额外参数时，可在插件中增加 `overrides`（覆盖同名键）或新增键（按字典序追加），实现见 `internal/baseline/modules_system.go`。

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
