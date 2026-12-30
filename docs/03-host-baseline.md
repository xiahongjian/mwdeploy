# 03 主机、凭据、SSH 执行与系统基线库

> 本文定义平台与目标主机之间的全部交互细节，以及插件可直接引用的系统基线模块。
> 基线模块是**跨插件复用的公共资产**，保证 SELinux、ulimit 等配置行为在所有中间件上一致。

---

## 1. 主机管理

### 1.1 主机模型

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `id` | uint | — | 主键 |
| `name` | string | 是 | 显示名，集群内唯一建议（如 `db-node-01`），长度 ≤ 64 |
| `hostname` | string | 否 | 目标机 `hostname`，部署后回填；用于 hosts 与配置渲染 |
| `ip` | string | 是 | IPv4，全局唯一（同一 IP 只允许一条记录） |
| `sshPort` | int | 是 | 默认 22 |
| `sshUser` | string | 是 | 登录用户，默认 `root`；非 root 需具备 sudo |
| `credentialId` | uint | 是 | 引用凭据（见 §2） |
| `sudoMode` | string | 是 | `nopasswd`（sudo -n）\| `password`（sudo -S，用凭据中的 sudo 密码）\| `root`（无需 sudo） |
| `knownHostsPolicy` | string | 否 | `tofu`（首次记录，默认）\| `strict`（必须已存在）\| `insecure`（不校验，仅测试环境） |
| `labels` | map[string]string | 否 | 如 `{"env":"prod","idc":"bj-a"}`，用于筛选/批量选择 |
| `status` | string | — | `unknown` \| `reachable` \| `unreachable`（最近一次探测结果） |
| `factsJson` | text | — | 最近一次 facts 快照（JSON） |
| `lastProbeAt` | time | — | 最近探测时间 |
| `note` | string | 否 | 备注 |
| `createdAt/updatedAt` | time | — | — |

**约束**：主机不可在存在运行中任务时删除；被 `cluster_node` 引用时只允许"逻辑下线"（`disabled=true`），保留历史。

### 1.2 主机生命周期

```mermaid
stateDiagram-v2
    [*] --> unknown: 登记
    unknown --> reachable: 连通性测试通过
    unknown --> unreachable: 连接失败/认证失败/sudo 不可用
    reachable --> unreachable: 部署时连接失败
    unreachable --> reachable: 重试探测成功
    reachable --> disabled: 下线（有历史集群）
    disabled --> reachable: 重新启用
```

### 1.3 批量操作

| 操作 | 语义 | 并发 |
| --- | --- | --- |
| 连通性测试 | SSH 建连 + `sudo -n true` + 读 `/etc/os-release` | 20 |
| facts 采集 | 执行 §3 的命令集，结果落 `facts_json` | 20 |
| 端口占用预检 | `ss -lntup` 解析占用端口与进程 | 20 |
| 批量导入 | CSV：`name,ip,sshPort,sshUser,credentialName,labels` | — |

---

## 2. 凭据管理

### 2.1 凭据模型

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | uint | — |
| `name` | string | 唯一，如 `prod-root-key` |
| `type` | string | `password` \| `ssh_key` |
| `username` | string | 登录用户名（可在主机上覆盖） |
| `secretEnc` | blob | AES-256-GCM 密文：`nonce(12B) || ciphertext || tag(16B)` |
| `sudoPasswordEnc` | blob | sudo 密码（`sudoMode=password` 时必填） |
| `passphraseEnc` | blob | 私钥口令（可选） |
| `keyId` | string | 主密钥版本标识，支持轮换 |
| `fingerprint` | string | 私钥公钥指纹（`ssh_key` 类型必填，展示用） |
| `createdBy/createdAt` | — | 审计 |

### 2.2 加密实现

```go
// 关键约束（实现时保持一致）
// 1. key = base64 decode(MWDEPLOY_MASTER_KEY)，长度必须 32B
// 2. AES-256-GCM，nonce 每次随机 12B，AAD = fmt.Sprintf("credential:%d", id)
// 3. 密文格式 nonce||ct||tag，base64 存储
// 4. 解密失败统一返回 ErrCredentialDecrypt，不暴露细节
```

| 场景 | 行为 |
| --- | --- |
| 首次启动无主密钥 | 生成 32B 随机密钥写入 `security.masterKeyFile`（安装后为 `/var/lib/mwdeploy/master.key`，0600），日志告警提示自行备份 |
| 主密钥丢失 | 所有凭据不可用，需重新录入；文档不提供绕过方案 |
| 轮换 | 新密钥写入 `key_id`，后台任务解密旧密文并重加密，全部完成后切换默认 key |
| API 返回 | 永不返回 secret；仅 `hasSecret: true`、`fingerprint` |

### 2.3 凭据校验

创建/更新时可选"立即验证"：用该凭据对指定 IP 建连并执行 `id -u`，返回用户名、uid、是否 root、sudo 是否可用。

---

## 3. Facts 采集

部署前（`precheck` 之前）自动采集一次，作为变量 `facts.*` 与静态校验依据。

| 键 | 采集命令 | 解析 |
| --- | --- | --- |
| `os.family` | `cat /etc/os-release` | `ID_LIKE` 含 rhel/debian 决定家族 |
| `os.id` / `os.versionId` | 同上 | `ID` / `VERSION_ID` |
| `os.prettyName` | 同上 | `PRETTY_NAME` |
| `kernel` | `uname -r` | 原样 |
| `arch` | `uname -m` | `x86_64→amd64`，`aarch64→arm64` |
| `hostname` | `hostname -f 2>/dev/null \|\| hostname` | 原样 |
| `cpuCores` | `nproc` | int |
| `memTotalMB` | `awk '/MemTotal/{print int($2/1024)}' /proc/meminfo` | int |
| `diskAvailGB` | `df -Pk <dir> \| awk 'NR==2{print int($4/1024/1024)}'` | 按目录分别采集 `/`、`/var`、`/data` |
| `selinux` | `getenforce 2>/dev/null \|\| echo Disabled` | 小写 |
| `ulimits.nofile` | `ulimit -n` | int |
| `ulimits.nproc` | `ulimit -u` | int |
| `swapEnabled` | `swapon --show=NAME --noheadings \|\| true` | 非空即 true |
| `timezone` | `timedatectl show -p Timezone --value 2>/dev/null \|\| cat /etc/timezone` | 原样 |
| `timeSynced` | `timedatectl show -p NTPSynchronized --value 2>/dev/null \|\| chronyc tracking` | bool |
| `initSystem` | `ps -p 1 -o comm=` | `systemd` / `init` |
| `pkgManager` | 探测 `dnf`/`yum`/`apt-get`/`zypper` | 名称 |
| `usedPorts` | `ss -lntup`（无 ss 回退 `netstat -lntup`） | `[]{port,proto,process}` |
| `virtualization` | `systemd-detect-virt \|\| true` | 用于磁盘/内存阈值判断 |

**采集失败策略**：任一命令失败记 `facts.partial=true` 并附 `errors[]`；`precheck` 步骤若依赖缺失字段则失败并明确指出缺哪个字段。

**性能**：facts 采集合并为**一次** SSH 会话执行复合脚本，输出以 `###SECTION:name` 分隔，避免数十次往返。

---

## 4. SSH 执行细节

### 4.1 建连

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `connectTimeout` | 10s | TCP + 握手 |
| `keepalive` | 30s | `SendRequest("keepalive@openssh.com")`，连续 3 次失败判死 |
| `maxConnPerHost` | 3 | 命令 2 + 传输 1 |
| `idleTimeout` | 5m | 空闲连接回收 |
| `handshakeRetries` | 1 | 建连失败重试一次（应对瞬时抖动） |

**主机密钥校验**：
- `tofu`：首次建连记录 `SHA256` 指纹到 `known_hosts` 表，后续必须匹配，变更则**拒绝连接**并告警（防中间人）。
- `strict`：必须已存在记录。
- `insecure`：跳过校验，日志告警，禁止在生产标签主机上使用。

**算法白名单**：默认禁用 `ssh-rsa`（SHA-1）、`diffie-hellman-group1/14-sha1`；老系统需要时在 `config.yaml` 的 `executor.ssh.legacyAlgorithms: true` 显式开启。

### 4.2 命令执行

```bash
# 平台实际下发形式（非交互、无 TTY）
LC_ALL=C LANG=C <sudo 前缀> /bin/sh -c '<rendered command>'
```

| 规则 | 说明 |
| --- | --- |
| 非登录 shell | 不加载 `.bash_profile`，环境干净；需要环境变量时由 `command.env` 显式提供 |
| 无 TTY | 禁止交互式命令；`sudo` 用 `-n` 或 `-S` |
| locale | 强制 `LC_ALL=C`，避免中文/英文输出差异导致 `expect` 匹配失败 |
| 工作目录 | `command.dir` 不存在时失败（不静默创建），避免模板渲染到错误位置 |
| 输出上限 | 默认 1MB，超出截断并置 `truncated=true`（防止 `cat` 大文件打爆内存） |
| 超时 | 到点发送 `SIGINT`，10s 后 `SIGKILL` 并关闭 channel |
| 退出码 | 以远端退出码为准；`ssh` 自身错误映射为 `-1` 并标记 `transportError` |

**sudo 三种模式**：

| 模式 | 命令前缀 | 前置条件 |
| --- | --- | --- |
| `root` | 无 | 登录用户 uid=0 |
| `nopasswd` | `sudo -n` | 目标机配置 `NOPASSWD` |
| `password` | `sudo -S -p ''`，密码走 stdin 首行 | 凭据中存 sudo 密码；命令的 `stdin` 内容追加在密码之后 |

> `password` 模式下若用户同时需要 stdin 业务数据，平台将以 `sudo -S` 读首行、剩余内容作为命令 stdin 传递，避免冲突。

### 4.3 文件传输（SFTP）

| 场景 | 行为 |
| --- | --- |
| 上传 | 写 `<dst>.tmp.<rand>` → `chmod/chown` → `sha256` 校验（如声明）→ `mv` 原子替换 |
| 大文件 | 分块 32KB，进度按 5% 上报到步骤日志（`upload 45% (12.3MB/27.4MB)`） |
| 断点 | 单次任务内重试从头开始（不做块级续传），但已校验通过的跳过 |
| 下载 | 仅用于校验（读配置、取日志），上限 10MB |
| 权限 | `mode` 默认 0644；含密码的配置文件必须 `0640` 且属主为服务用户 |
| 目录 | `createDirs: true` 时 `mkdir -p` 并按 `mode`/`owner` 设置 |

### 4.4 并发与限速

- 主机维度信号量：`maxParallelHosts`（默认 20）。
- 单主机同时最多 2 个命令通道，避免把 `sshd` 打满（`MaxStartups` 默认 10:30:100）。
- 单任务全局带宽限制（可选）：`executor.sftpRateLimitMBps`，默认不限；跨机房建议 20。
- 大批量主机（>50）时自动降为 `maxParallelHosts=10` 并提示，防止误伤生产网络。

### 4.5 错误分类

| 类别 | 判定 | 是否重试 |
| --- | --- | --- |
| `transportError` | 建连失败、连接断开、channel 错误 | 是（默认重试） |
| `authError` | 认证失败、sudo 密码错误 | 否（需人工修凭据） |
| `timeout` | 命令超时 | 视 `retry.on` |
| `commandFailed` | 退出码非 0 | 视 `retry.on` |
| `assertFailed` | `expect`/`assert` 不满足 | 否（逻辑错误） |
| `pluginError` | 变量缺失、模板渲染失败 | 否 |

---

## 5. 内置基线库（baseline modules）

### 5.1 通用语义

| 项 | 约定 |
| --- | --- |
| 幂等 | 每个模块执行前先"查当前状态"，已满足则返回 `changed=false` 并跳过写操作 |
| 变更记录 | 每次实际修改写入步骤日志：`[baseline:selinux] /etc/selinux/config: SELINUX=enforcing -> SELINUX=disabled` |
| 备份 | 修改的系统文件统一备份到 `/var/lib/mwdeploy/backup/<module>/<ts>/`（保留 5 份） |
| 完成标记 | 全部基线成功后写 `/etc/mwdeploy/baseline.done`（追加 `clusterId`），供 `check` 快速判断 |
| 需重启 | 模块返回 `rebootRequired: true` 时，任务不停机，但在结果中标记，UI 显著提示；`rebootIfNeeded: true` 时由插件决定是否在 `verify` 中阻断 |
| 危险操作 | `selinux(disabled)`、`firewalld(stopped)` 标记 `dangerous: true`，UI 二次确认 |

调用方式（步骤动作）：

```yaml
- type: baseline
  module: ulimit
  params: {nofile: 65535, nproc: 65535, applyToSystemd: true}
```

---

### 5.2 `hosts` —— 主机名解析

**参数**

| 参数 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `entries` | []string | 否 | — | `"<ip> <hostname> [alias...]"` 行数组；**留空时自动使用 `cluster.hostsEntries`**（本实例全部节点） |
| `extra` | []string | 否 | — | 在自动记录之后追加的自定义记录（逗号或多行分隔） |
| `file` | string | 否 | `/etc/hosts` | 目标文件 |

> 插件里不要写 `entries: "{{ .cluster.hostsEntries }}"`——模板会把数组渲染成
> `[10.0.0.11 node-1 ...]` 单个字符串，导致只写入一条错误记录；需要集群节点时留空即可。

**实现**：维护标记块，块内内容每次全量重写，块外内容不动。

```
127.0.0.1   localhost localhost.localdomain

# BEGIN MWDEPLOY MANAGED (cluster: prod-redis)
10.0.0.11   redis-01
10.0.0.12   redis-02
10.0.0.13   redis-03
# END MWDEPLOY MANAGED
```

**命令**：块内重写用 `awk` 过滤标记区间后拼接新块，再原子 `mv`。

**校验**：`getent hosts <hostname>` 解析到期望 IP；`hostname -f` 返回 FQDN 或主机名。

---

### 5.3 `selinux` —— SELinux 状态

**参数**

| 参数 | 类型 | 必填 | 默认 | 取值 |
| --- | --- | --- | --- | --- |
| `state` | string | 是 | — | `permissive` \| `disabled` \| `enforcing` |
| `rebootIfNeeded` | bool | 否 | false | `disabled` 需重启才彻底生效；false 时立即 `permissive` 并标记待重启 |

**命令**

```bash
# permissive（立即生效）
setenforce 0 && sed -i 's/^SELINUX=.*/SELINUX=permissive/' /etc/selinux/config

# disabled（需重启）
sed -i 's/^SELINUX=.*/SELINUX=disabled/' /etc/selinux/config
# 同时确保 /etc/selinux/config 中存在该行（无则追加）

# enforcing
sed -i 's/^SELINUX=.*/SELINUX=enforcing/' /etc/selinux/config && setenforce 1
```

**校验**：`getenforce` 返回期望值（`disabled` 重启后为 `Disabled`）。

**注意**：Debian 系默认无 SELinux，模块直接返回 `skipped(not_applicable)`。

---

### 5.4 `swap` —— 关闭交换分区

**参数**

| 参数 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `enabled` | bool | 是 | — | 目标状态 |
| `persist` | bool | 否 | true | 是否修改 `/etc/fstab` |

**命令**

```bash
# 关闭（立即）
swapoff -a
# 持久化：注释 fstab 中非注释的 swap 行
sed -ri '/^[^#].*\sswap\s/s/^/#/' /etc/fstab

# 开启
swapon -a
# 持久化需恢复注释（依赖备份恢复，见下）
```

**校验**：`swapon --show=NAME --noheadings | wc -l` 为 0（关闭）或 >0（开启）。

> `enabled: true` 的恢复通过模块自身的 fstab 备份实现（备份文件位于 `/var/lib/mwdeploy/backup/swap/`），不猜测原内容。

---

### 5.5 `ulimit` —— 文件句柄与进程数

**参数**

| 参数 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `nofile` | int | 否 | 65535 | 打开文件数 |
| `nproc` | int | 否 | 65535 | 进程数 |
| `memlock` | string | 否 | `unlimited` | 仅特定中间件需要（如 ES bootstrap） |
| `applyToSystemd` | bool | 否 | true | 同步写入 systemd 默认限制 |
| `source` | string | 否 | `<plugin>-<clusterId>` | 贡献来源标识，写入状态目录 |
| `priority` | int | 否 | os-baseline 100 / 其他 10 | 冲突优先级 |

**落盘**

```ini
# /etc/security/limits.d/99-mwdeploy.conf
*    soft    nofile    65535
*    hard    nofile    65535
*    soft    nproc     65535
*    hard    nproc     65535
*    soft    memlock   unlimited
*    hard    memlock   unlimited
```

```ini
# /etc/systemd/system.conf.d/99-mwdeploy.conf（applyToSystemd 时）
[Manager]
DefaultLimitNOFILE=65535:65535
DefaultLimitNPROC=65535:65535
```

**生效**：`systemctl daemon-reexec` 使 systemd 默认值生效；对新登录会话，`limits.d` 在下次登录生效；对**已运行的 systemd 服务**需 `systemctl restart <svc>`。

**校验**：`ulimit -n`（当前会话）；`systemctl show -p DefaultLimitNOFILE`；`systemctl show <svc> -p LimitNOFILE`（服务级）。

**坑位说明**：RHEL 7/8 中 `limits.d` 对 `systemd` 启动的服务无效，必须走 `DefaultLimitNOFILE` 或服务 unit 的 `LimitNOFILE=`——这是 MySQL/RabbitMQ 部署失败的常见原因，模块会同时写两处。

---

### 5.6 `sysctl` —— 内核参数

**参数**

| 参数 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `profile` | string | 否 | `common` | `common` \| `redis` \| `mysql` \| `es` \| `rabbitmq` \| `nginx` |
| `overrides` | map[string]string | 否 | — | 覆盖/追加 `key: value` |
| `file` | string | 否 | `/etc/sysctl.d/99-mwdeploy.conf` | — |
| `source` | string | 否 | `<plugin>-<clusterId>` | 贡献来源标识，写入状态目录 |
| `priority` | int | 否 | os-baseline 100 / 其他 10 | 冲突优先级 |

**内置 profile**

`common`

| 键 | 值 | 作用 |
| --- | --- | --- |
| `fs.file-max` | 2097152 | 系统级文件句柄上限 |
| `net.core.somaxconn` | 65535 | accept 队列长度上限 |
| `net.ipv4.tcp_max_syn_backlog` | 65535 | SYN 半连接队列长度 |
| `net.ipv4.tcp_tw_reuse` | 1 | 复用 TIME_WAIT 连接 |
| `net.ipv4.ip_local_port_range` | 10000 65000 | 本地端口范围 |
| `vm.swappiness` | 1 | 尽量不使用 swap |

`es`（Elasticsearch）

| 键 | 值 | 作用 |
| --- | --- | --- |
| `vm.max_map_count` | 262144 | mmap 区域上限；低于该值 ES 启动失败 |
| `vm.swappiness` | 1 | 减少换出，避免 GC 抖动 |
| `net.ipv4.tcp_retries2` | 5 | 缩短重传窗口，加快故障探测 |
| `fs.file-max` | 2097152 | segment 文件较多，需要足够句柄 |

`redis`

| 键 | 值 | 作用 |
| --- | --- | --- |
| `vm.overcommit_memory` | 1 | 允许超额分配，避免 BGSAVE fork 失败 |
| `net.core.somaxconn` | 1024 | 与 `tcp-backlog` 默认值对齐 |
| `vm.swappiness` | 0 | 禁止换出 |
| `fs.file-max` | 2097152 | 句柄上限 |

`mysql`

| 键 | 值 | 作用 |
| --- | --- | --- |
| `vm.swappiness` | 1 | 尽量不使用 swap |
| `fs.aio-max-nr` | 1048576 | InnoDB 异步 IO 上限 |
| `net.ipv4.tcp_keepalive_time` | 600 | 长连接保活 |
| `net.core.somaxconn` | 65535 | accept 队列长度 |

`rabbitmq`

| 键 | 值 | 作用 |
| --- | --- | --- |
| `fs.file-max` | 1048576 | 每连接占用句柄 |
| `net.ipv4.tcp_keepalive_time` | 300 | 更快发现失效连接 |
| `net.core.somaxconn` | 32768 | accept 队列长度 |

`nginx`

| 键 | 值 | 作用 |
| --- | --- | --- |
| `net.ipv4.tcp_max_tw_buckets` | 262144 | TIME_WAIT 上限 |
| `net.ipv4.tcp_fin_timeout` | 15 | 缩短 FIN_WAIT |
| `net.core.somaxconn` | 65535 | 与 `listen backlog` 配合 |
| `fs.file-max` | 2097152 | 高并发需要足够句柄 |

> `overrides` 在**本插件贡献内部**覆盖同名键；跨插件的最终取值由 5.6.1 的合并规则决定，不再由最后部署的插件直接覆盖整个文件。

**生效**：`sysctl --system`（RHEL 7+/Ubuntu 16+）；失败回退 `sysctl -p <file>`。

**校验**：逐个 `sysctl -n <key>` 比对期望值，不一致则失败并列出差异。

**注意**：`vm.max_map_count` 在部分内核/容器环境不可写，模块返回明确错误而非静默跳过。

### 5.6.1 多插件基线合并

`ulimit` 与 `sysctl` 不再由每个插件直接覆盖最终文件，而是按来源保存贡献，再统一合并：

```text
/var/lib/mwdeploy/baseline/
├── sysctl/<source>.conf
└── ulimit/<source>.conf
```

`source` 默认是 `<plugin>-<clusterId>`，例如 `redis-12`、`os-baseline-3`。也可以通过模块参数 `source` 显式指定，通过 `priority` 调整优先级。

**优先级**

| 来源 | 默认优先级 |
| --- | --- |
| `os-baseline` | 100 |
| 旧配置迁移 `legacy` | 50 |
| 普通中间件插件 | 10 |

**sysctl 合并规则**

- 高优先级来源覆盖低优先级来源。
- 同优先级下，容量类数值键取最大值：`fs.file-max`、`fs.aio-max-nr`、`net.core.somaxconn`、`net.ipv4.tcp_max_syn_backlog`、`net.ipv4.tcp_max_tw_buckets`、`vm.max_map_count`。
- 同优先级下，其他键取值不同时**直接报错**，错误信息包含键名、双方来源、优先级与取值，不再静默覆盖。
- 最终结果按 key 字典序原子写入 `99-mwdeploy.conf`，只有内容变化才执行 `sysctl --system`。

**ulimit 合并规则**

- `nofile`、`nproc` 取所有来源的最大值。
- `memlock` 出现 `unlimited` 时优先使用 `unlimited`，否则取数值最大者。
- `applyToSystemd` 只要任一来源为 true 就写入 systemd 默认限制。

**旧配置迁移**

升级后首次执行时，如果 `/var/lib/mwdeploy/baseline` 下还没有贡献文件，模块会把现有 `99-mwdeploy.conf` 导入为 `legacy.conf`（优先级 50），避免已有主机配置丢失。确认旧值不再需要后，可以删除对应的 `legacy.conf`，再重新部署相关插件。

**并发与幂等**

贡献文件和最终文件都使用临时文件 + `cmp` + 原子替换；同一主机上的并行任务不会写出半截文件。相同输入重复执行不会产生变更。

---

### 5.7 `firewalld` —— 防火墙

**参数**

| 参数 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `state` | string | 是 | — | `stopped`（关闭）\| `open-ports`（放行端口）\| `keep`（不动） |
| `ports` | string 或 []string | 否 | — | `"6379/tcp,26379/tcp"` 或 `{{ .cluster.openPorts }}` |
| `zone` | string | 否 | 默认 zone | 如 `public` |
| `richRules` | []string | 否 | — | 预留 |

**实现分支**

| 环境 | 检测 | 操作 |
| --- | --- | --- |
| firewalld | `systemctl is-active firewalld` | `firewall-cmd --permanent --add-port=...` + `--reload` |
| ufw | `command -v ufw && ufw status` | `ufw allow <port>/tcp` |
| iptables | 仅 `iptables` | 仅告警，不自动改规则（避免破坏既有策略），要求手工放行 |
| 无防火墙 | — | `skipped` |

**校验**：`firewall-cmd --list-ports`（或 `ufw status`）包含全部声明端口。

**安全**：`state: stopped` 属高危，必须 `confirm: true` 且日志记录操作者。

---

### 5.8 `chrony` —— 时间同步

**参数**

| 参数 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `ensureSynced` | bool | 否 | true | 校验已同步 |
| `servers` | []string | 否 | — | 指定 NTP 服务器（内网时钟源） |
| `maxOffsetMs` | int | 否 | 1000 | 允许偏差 |

**命令**

```bash
systemctl enable --now chronyd 2>/dev/null || systemctl enable --now chrony
chronyc waitsync 30 0.5   # 最多等 30s
chronyc tracking          # 读取 System time / Last offset
```

**校验**：`timedatectl show -p NTPSynchronized --value` 为 `yes`，且 `chronyc tracking` 的 offset 在阈值内。

**失败处理**：集群类中间件（InnoDB Cluster、ES、RabbitMQ）时间偏差会导致选举/副本异常，`verify` 阶段应引用 `facts.timeSynced` 断言。

---

### 5.9 `timezone` —— 时区

**参数**

| 参数 | 类型 | 必填 | 默认 |
| --- | --- | --- | --- |
| `name` | string | 是 | `Asia/Shanghai` |

**命令**：`timedatectl set-timezone <name>`；无 systemd 时 `ln -sf /usr/share/zoneinfo/<name> /etc/localtime`。

**校验**：`timedatectl show -p Timezone --value` 或 `date +%Z`。

---

### 5.10 `thp` —— 透明大页

**参数**

| 参数 | 类型 | 必填 | 默认 | 取值 |
| --- | --- | --- | --- | --- |
| `state` | string | 是 | — | `never` \| `madvise` \| `always` |
| `persist` | bool | 否 | true | 是否写 systemd unit 持久化 |

**命令**

```bash
# 立即
echo never > /sys/kernel/mm/transparent_hugepage/enabled
echo never > /sys/kernel/mm/transparent_hugepage/defrag
```

**持久化**（推荐 unit 方式，避免 rc.local 在新系统失效）：

```ini
# /etc/systemd/system/disable-thp.service
[Unit]
Description=Disable Transparent Huge Pages
After=sysinit.target local-fs.target

[Service]
Type=oneshot
ExecStart=/bin/sh -c "echo never > /sys/kernel/mm/transparent_hugepage/enabled; echo never > /sys/kernel/mm/transparent_hugepage/defrag"

[Install]
WantedBy=basic.target
```

`systemctl daemon-reload && systemctl enable --now disable-thp`。

**校验**：`grep -o '\[never\]' /sys/kernel/mm/transparent_hugepage/enabled` 有输出。

**适用**：Redis、MySQL、ES 官方建议关闭；Nginx 一般不需要。

---

### 5.11 `users` —— 服务用户与目录

**参数**

| 参数 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `user` | string | 是 | — | 用户名 |
| `group` | string | 否 | 同 user | 组名 |
| `system` | bool | 否 | true | 系统用户（无过期） |
| `shell` | string | 否 | `/sbin/nologin` | — |
| `home` | string | 否 | `/var/lib/<user>` | — |
| `dirs` | []DirSpec | 否 | — | `{path, owner, mode}` 列表，创建并授权 |

**命令**

```bash
getent group redis >/dev/null || groupadd -r redis
id -u redis >/dev/null 2>&1 || useradd -r -g redis -s /sbin/nologin -d /var/lib/redis redis
install -d -o redis -g redis -m 0750 /data/redis /var/log/redis
```

**校验**：`id redis` 成功；目录属主与权限符合声明。

> 中间件二进制安装目录建议 `root:root 0755`，数据目录 `service:service 0750`，日志目录 `service:service 0755`。

---

### 5.12 基线模块速查

| module | 关键参数 | 是否需重启 | 危险 |
| --- | --- | --- | --- |
| `hosts` | `entries` | 否 | 否 |
| `selinux` | `state` | `disabled` 需要 | 是 |
| `swap` | `enabled` | 否 | 否 |
| `ulimit` | `nofile`/`nproc` | 否（服务需重启） | 否 |
| `sysctl` | `profile`/`overrides` | 否 | 否 |
| `firewalld` | `state`/`ports` | 否 | `stopped` 是 |
| `chrony` | `ensureSynced` | 否 | 否 |
| `timezone` | `name` | 否 | 否 |
| `thp` | `state` | 否 | 否 |
| `users` | `user`/`dirs` | 否 | 否 |

---

## 6. 前置条件与最小权限

### 6.1 目标机要求

| 项 | 要求 |
| --- | --- |
| OS | RHEL/Rocky/Alma 8+、Ubuntu 20.04+、Debian 11+（以插件 `platform.os` 为准） |
| SSH | OpenSSH 7.4+，允许 `exec` 与 `sftp` 子系统 |
| sudo | `nopasswd` 或提供 sudo 密码 |
| 网络 | 平台可访问目标机 22 端口；目标机可访问安装包源（离线场景用 `files/` 内置包） |
| 磁盘 | 由插件 `platform.minDiskGB` 声明，precheck 校验 |
| 端口 | 目标端口未被占用（precheck 校验） |

### 6.2 权限最小化建议

生产环境不建议直接用 root 登录，推荐：

```sudoers
# /etc/sudoers.d/mwdeploy
mwdeploy ALL=(root) NOPASSWD: /usr/bin/systemctl, /usr/bin/install, /usr/bin/tar, \
  /usr/sbin/sysctl, /usr/sbin/useradd, /usr/sbin/groupadd, /usr/sbin/firewall-cmd, \
  /usr/sbin/getenforce, /usr/sbin/setenforce, /sbin/swapoff, /sbin/swapon
```

> 平台支持 `executor.ssh.strictCommandPolicy: true`，开启后 `command` 的**首段可执行文件**必须命中上述白名单，未命中则拒绝执行并提示。默认关闭（便于插件开发），生产建议开启。

### 6.3 常见连通性故障排查

| 现象 | 排查 |
| --- | --- |
| `connection refused` | sshd 未启动/端口非 22；`telnet <ip> 22` |
| `no supported methods` | 认证方式不匹配；检查用户名/密钥 |
| `permission denied (publickey)` | 公钥未写入 `authorized_keys`；权限需 `700/.ssh`、`600/authorized_keys` |
| `sudo: a password is required` | `sudoMode` 应为 `password` 或配置 `NOPASSWD` |
| `Host key verification failed` | 目标机重装导致指纹变化；在主机详情中"重置指纹"并确认 |
| 命令卡住不返回 | 交互式命令；检查是否触发 `sudo` 密码提示或分页器（`| cat`） |
| SFTP `permission denied` | 目标目录不可写；检查 `sshd_config` 的 `Subsystem sftp` 与目录权限 |
