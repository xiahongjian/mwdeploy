# 02 插件包（部署包）规范

> 规范版本：`mwdeploy.io/v1`
> 校验命令：`mwdeploy plugin validate ./examples/plugins/redis`
> 本文是插件作者的唯一契约文档，所有字段给出类型、必填性、默认值与示例。

---

## 1. 设计原则

| 原则 | 含义 |
| --- | --- |
| **纯声明** | 插件只描述"做什么"，不包含可执行程序逻辑；平台解释执行 |
| **幂等优先** | 每个步骤必须提供 `check`（判断是否已完成），否则校验不通过 |
| **可审** | 全部为文本，运维可直接 review 部署行为 |
| **最小权限** | 动作白名单，无本地任意执行；`sudo` 必须显式声明 |
| **拓扑同源** | 单机与集群共用步骤文件，通过 `scope` 与 `when` 表达差异 |
| **可演进** | `apiVersion` 控制破坏性变更；未知字段默认拒绝（`strict` 模式） |

### 1.1 分发方式

插件有两类来源，加载时合并：

| 来源 | 位置 | 加载顺序 | 说明 |
| --- | --- | --- | --- |
| 随包 | `<可执行文件目录>/plugins` | 先 | 随发布包分发，解压即用 |
| 自定义 | `plugins.dir`（默认 `./data/plugins`） | 后 | 支持热加载；同名同版本覆盖随包版本 |

规则：

1. 同一 `name@version` 以**后加载者**为准，即自定义目录覆盖随包版本。
2. 以 `_` 或 `.` 开头的目录不会被当作插件（如 `_backup`），可用于存放备份。
3. 随包目录由发布包提供，升级时整体替换 `plugins/`；自定义目录不受升级影响。
4. 开发期 `go run` 时不存在 `<exeDir>/plugins`，需显式指定 `--plugins-dir ./examples/plugins`。
5. 内置目录每次启动按文件内容比对覆盖，保证与二进制版本一致；外部目录内容不受影响。
6. `plugins.builtin.enabled: false` 可关闭内置分发，仅使用外部目录。
7. 新增插件并希望**随二进制分发**时，必须把它加入 `examples/plugins/embed.go` 的 `//go:embed` 列表并重新构建；仅现场投放则只需复制到 `plugins.dir`，无需重新编译。

### 1.2 目录规范（FHS）

插件在目标机上下发的目录必须遵循 FHS，且全部由参数驱动：

| 用途 | 默认路径 | 参数 |
| --- | --- | --- |
| 程序 | `/opt/<pkg>` | `installDir` |
| 配置 | `/etc/opt/<pkg>` | `configDir` |
| 数据 | `/var/opt/<pkg>/data` | `dataDir`（nginx 为 `cacheDir`） |
| 日志 | `/var/opt/<pkg>/log` | `logDir` |
| 运行时（pid/socket） | `/run/<pkg>` | 固定 |

约束：

1. 禁止在模板或步骤中硬编码 `/data/<pkg>`、`/etc/<pkg>`、`/var/log/<pkg>` 等非标准路径，必须使用 `{{ .params.xxx }}`。
2. `/etc/systemd/system/*.service` 与 `/usr/local/bin` 软链属于系统标准位置，不受此约束。
3. 配置目录默认 `root:<service> 0750`；若服务运行时会写回配置（如 Redis Sentinel），属主改为服务用户。
4. `required` 且带 `default` 的参数在未传时使用默认值，不会被判定为缺失（校验器先填默认再校验必填）。

### 1.3 结构约束（JSON Schema）

平台级契约 Schema 位于仓库根目录 `schema/manifest.schema.json` 与 `schema/steps.schema.json`，
用 JSON Schema（2020-12）描述 YAML 的结构约束，并内嵌进平台二进制：

- 每个 YAML 首行声明 `# yaml-language-server: $schema=<相对路径>`（示例插件指向仓库根 `schema/`），编辑器可获得补全与实时校验；
- `mwdeploy plugin validate` 使用内嵌 Schema 自动执行结构校验，不依赖插件目录相对路径，在任意目录校验自定义插件同样生效；
- 仓库测试会校验全部示例插件满足 schema，并检查 schema 顶层字段与 Go 结构体不漂移。

职责边界：JSON Schema 只管**结构**（必填、类型、枚举、正则、范围）；文件引用、角色与 nodeRange 兼容性、`params.*` 引用、模板语法由 `plugin validate` 的业务规则负责。

---

## 2. 目录结构

```
redis/                              # 目录名 = metadata.name
├── manifest.yaml                   # 必填，唯一入口
├── schema/
│   └── params.json                 # 必填，参数 JSON Schema
├── steps/
│   ├── precheck.yaml               # 必填（可被多个拓扑复用）
│   ├── baseline.yaml               # 必填
│   ├── install.yaml                # 必填
│   ├── configure.yaml              # 必填
│   ├── start.yaml                  # 必填
│   ├── cluster-sentinel.yaml       # 集群拓扑必填（standalone 可复用 start）
│   └── verify.yaml                 # 必填
├── templates/
│   ├── redis.conf.tmpl
│   └── sentinel.conf.tmpl
├── scripts/
│   └── install-nginx.sh
├── files/
│   └── redis-6.2.6.tar.gz          # 可选，file 类型安装包（相对路径引用）
├── icons/
│   └── redis.svg
├── checksums.txt                   # 必填（发布时生成）
└── README.md                       # 可选
```

**路径规则**：所有引用路径必须为**相对插件根目录**的 POSIX 路径，禁止 `..`、绝对路径、反斜杠。平台加载时做 `filepath.Clean` 后校验前缀。

**安装包目录**：`type: file` 的安装包统一放 `files/`，`source.file` 与步骤内 `upload.src` 均写相对路径（如 `files/redis-6.2.6.tar.gz`）；含 `{{ }}` 的路径在加载期跳过存在性校验，由运行时读取报错。

**基础镜像依赖**：目标机 Bash 脚本引用的命令（如 `ss`、`curl`、`tar`、`xz`、`systemctl`、`getent`）需在基线或镜像中可用；`script` 动作以 `#!/usr/bin/env bash` 开头。跨平台差异（如 Erlang RPM 仅 RHEL7、deb 仅 Ubuntu 22.04）通过 `facts.os.family` 与动作级 `when` 在同一 `install.yaml` 中分支处理，参见 `examples/plugins/rabbitmq/steps/install.yaml`。

---

## 3. manifest.yaml 完整字段

### 3.1 顶层骨架

```yaml
apiVersion: mwdeploy.io/v1
kind: MiddlewarePlugin

metadata: {}
platform: {}
software: []
topologies: []
params: {}
health: []
reserved: {}
```

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `apiVersion` | string | 是 | — | 固定 `mwdeploy.io/v1` |
| `kind` | string | 是 | — | 固定 `MiddlewarePlugin` |
| `metadata` | object | 是 | — | 见 §3.2 |
| `platform` | object | 是 | — | 见 §3.3 |
| `software` | array | 是 | — | 支持的软件版本，至少 1 项，见 §3.4 |
| `topologies` | array | 是 | — | 至少 1 项，见 §4 |
| `params` | object | 是 | — | 见 §5 |
| `health` | array | 否 | `[]` | 见 §8 |
| `reserved` | object | 否 | `{}` | 见 §9 |

### 3.2 metadata

```yaml
metadata:
  name: redis                      # 必填，^[a-z][a-z0-9-]{1,31}$
  version: 1.0.0                   # 必填，SemVer
  displayName: Redis               # 必填，UI 展示名
  category: cache                  # 必填，见下表
  description: Redis 缓存/存储中间件，支持单机与主从哨兵
  vendor: ACME
  homepage: https://redis.io
  icon: icons/redis.svg            # 可选，相对路径，SVG/PNG ≤ 128KB
  maintainers:
    - name: 张三
      email: zhang@example.com
  tags: [cache, kv]
```

`category` 枚举：`database` | `cache` | `message` | `web` | `search` | `storage` | `other`。

### 3.3 platform

```yaml
platform:
  compat: ">=0.1.0 <1.0.0"         # 必填，平台版本区间（SemVer 约束语法）
  os:                               # 必填，支持的 OS 家族与版本
    - family: rhel
      versions: ["8", "9"]
      idLike: [rocky, almalinux, centos]
    - family: debian
      versions: ["20.04", "22.04"]
      idLike: [ubuntu]
  arch: [amd64, arm64]              # 必填
  minMemoryMB: 2048                 # 可选，planner 静态校验
  minDiskGB: 20                     # 可选
  requiresPackages: []              # 可选，precheck 阶段检查（如 libaio, numactl）
```

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `compat` | string | 是 | 与平台版本比较，不满足则插件状态 `incompatible` |
| `os[].family` | string | 是 | `rhel` \| `debian` \| `suse` \| `generic` |
| `os[].versions` | []string | 是 | 主版本号字符串，匹配 `facts.os.versionId` 前缀 |
| `os[].idLike` | []string | 否 | 匹配 `/etc/os-release` 的 `ID_LIKE`（如 rocky 归入 rhel） |
| `arch` | []string | 是 | `amd64` \| `arm64` |
| `requiresPackages` | []string | 否 | 必须是平台 precheck 能检查的系统包 |

### 3.4 software

声明该插件支持的软件版本及获取方式。

```yaml
software:
  - version: "7.2.5"
    default: true                     # 同插件内唯一 true
    source:
      type: url                       # url | file | package
      url: "https://download.redis.io/releases/redis-7.2.5.tar.gz"
      sha256: "f0d0e3f2c9c4b6b8d3f0a2b9c1e4d5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2"
      proxies: ["https://mirror.example.com/redis/redis-7.2.5.tar.gz"]
    install:
      type: tarball                   # tarball | rpm | deb | binary
      stripComponents: 1
      build:                          # tarball 且需编译时
        enabled: true
        command: "make -j{{ .cluster.cpuCores }}"
        timeout: 1800s

  # 本地安装包：文件放在插件根目录的 files/ 下，路径相对插件根目录
  - version: "5.0.14"
    source:
      type: file
      file: "files/redis-5.0.14.tar.gz"
      sha256: "<该文件的真实 SHA256，64 位小写十六进制>"
    install:
      type: tarball
      stripComponents: 1
      build: {enabled: false}         # 包内已是编译产物，无需在目标机编译
```

> **`type: file` 的目录约定**：安装包统一放在插件根目录的 `files/` 子目录下，`source.file` 写相对插件根目录的路径（如 `files/redis-5.0.14.tar.gz`），
> `upload` 动作的 `src` 也使用同一路径。`sha256` 必须是该文件的实际摘要，否则上传校验会失败；
> 替换安装包后需要同步更新 `sha256` 与 `checksums.txt`。
>
> **文件格式**：`.tar.gz` 必须是真正的 gzip 压缩包（magic `1f 8b`），可用 `gzip -t <file>` 或 `file <file>` 验证。
> 如果只是 `tar -cf` 打的未压缩包，请改名成 `.tar` 并让解压步骤用 `tar -xf`，或让步骤同时兼容两种格式：
>
> ```bash
> if tar -tzf "$PKG" >/dev/null 2>&1; then tar -xzf "$PKG" -C <dir> --strip-components=1;
> else tar -xf "$PKG" -C <dir> --strip-components=1; fi
> ```
>
> 平台在分发 `*.tar.gz` 时会检查文件头，内容不是 gzip 时会在任务日志里给出警告。

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `version` | string | 是 | 展示给用户的软件版本 |
| `default` | bool | 否 | 默认版本，必有一个 |
| `source.type` | string | 是 | `url` 平台下载到 `artifacts/` 后分发；`file` 使用包内 `files/`；`package` 用系统包管理器 |
| `source.file` | string | 否 | `type=file` 时必填，相对插件根目录的路径，约定放在 `files/` 下 |
| `source.sha256` | string | 否 | `type=url`/`file` 时必填，64 位小写十六进制，分发到目标机后强校验 |
| `source.proxies` | []string | 否 | 内网镜像，按顺序尝试（仅 `type=url`） |
| `install.type` | string | 是 | 解包方式 |
| `install.build.enabled` | bool | 否 | 是否需要在目标机编译 |

> 平台只会下载一次并缓存（`artifacts/<name>/<version>/`），后续部署复用。

---

## 4. 拓扑（topologies）

### 4.1 结构

```yaml
topologies:
  - name: sentinel
    displayName: 主从 + 哨兵
    description: 1 主 n 从，3 个哨兵节点组成高可用仲裁
    nodeRange: {min: 3, max: 9}
    inherit: null                    # 可选，继承另一拓扑的 steps 映射
    roles:
      master:
        displayName: 主节点
        min: 1
        max: 1
        primary: true                # 同拓扑内唯一，代表集群入口
        alsoRuns: [sentinel]         # 该角色节点同时承担其他角色
      replica:
        displayName: 从节点
        min: 2
        max: 8
        alsoRuns: [sentinel]         # 从节点同样运行哨兵
      sentinel:
        displayName: 哨兵
        assign: colocated            # 不占用额外主机，由 master/replica 共置
        min: 3
        max: 9
        requireOdd: true             # 共置实例总数必须为奇数
    ports:
      - name: client
        port: 6379
        protocol: tcp
        scope: perNode
      - name: sentinel
        port: 26379
        protocol: tcp
        scope: perNode
    steps:
      precheck: steps/precheck.yaml
      baseline: steps/baseline.yaml
      install: steps/install.yaml
      configure: steps/configure.yaml
      start: steps/start.yaml
      cluster: steps/cluster-sentinel.yaml
      verify: steps/verify.yaml
```

### 4.2 字段定义

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `name` | string | 是 | — | `^[a-z][a-z0-9-]{1,31}$`，集群实例创建时选择 |
| `displayName` | string | 是 | — | UI 展示 |
| `description` | string | 否 | — | 拓扑说明，UI 帮助文案 |
| `nodeRange.min/max` | int | 是 | — | 参与部署的主机总数范围（含全部角色） |
| `inherit` | string | 否 | — | 继承已有拓扑的 `steps`，仅覆盖声明的阶段 |
| `roles` | map[string]Role | 是 | — | 至少 1 个角色 |
| `ports` | []PortClaim | 是 | — | 端口声明，用于冲突校验与防火墙放行 |
| `steps` | map[phase]string | 是 | — | 7 个阶段中除 `cluster` 外均必填 |

**Role**：

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `displayName` | string | 是 | — | UI 展示 |
| `assign` | string | 否 | `dedicated` | `dedicated`（占用独立主机）\| `colocated`（与引用它的角色共置，不额外占用主机） |
| `min` / `max` | int | 是 | — | 该角色最少/最多节点数；`colocated` 角色表示"共置实例数" |
| `primary` | bool | 否 | false | 集群入口角色，同拓扑唯一；被 `cluster.primaryIp` 引用；必须为 `dedicated` |
| `alsoRuns` | []string | 否 | — | 该角色节点同时承担的角色，被引用角色必须为 `colocated`（如 master 兼 sentinel、mysql 节点兼 router） |
| `requireOdd` | bool | 否 | false | 节点数必须为奇数 |

**PortClaim**：

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `name` | string | 是 | — | 变量引用名，`cluster.ports.client` |
| `port` | int | 是 | — | 默认端口，可被参数 `ports.*` 覆盖（需 schema 声明） |
| `protocol` | string | 否 | `tcp` | `tcp` \| `udp` |
| `scope` | string | 否 | `perNode` | `perNode`（每节点）\| `vip`（VIP 上，如 nginx 80） |

### 4.3 节点与角色分配算法

平台创建集群时，用户在 UI 选择 N 台主机，系统按以下顺序自动分配角色（用户可手工覆盖）：

```
1. 校验 N ∈ [nodeRange.min, nodeRange.max]
2. 过滤 assign=colocated 的角色，仅对 dedicated 角色分配主机
   （按 YAML 声明顺序，解析时使用 yaml.Node 保序）
3. 依次为每个 dedicated 角色分配 min 个节点；剩余节点按剩余角色的 max 容量轮询填充
4. 校验 dedicated 角色的 min/max、requireOdd、primary 唯一性
5. 展开 alsoRuns：被引用角色（colocated）的实例数 = 引用它的节点数，
   校验 colocated 角色的 min/max/requireOdd
6. 生成 nodes[]：{index, ip, hostname, role, roles:[...]}
   roles 为该节点实际承担的完整角色列表（如 ["replica","sentinel"]）
```

**说明**：`primary` 节点在 `nodes[]` 中的下标固定为 0（平台保证），因此 `cluster.primaryIp` 可稳定取 `nodes[0].ip`。

### 4.4 端口冲突规则

- 同一拓扑内 `(host, port, protocol)` 不得重复。
- `scope: vip` 的端口只与 VIP 绑定，不参与同主机端口比较。
- 集群部署时与主机 `facts.usedPorts` 比较，冲突则 precheck 失败并给出占用进程。

---

## 5. 参数（params）

### 5.1 引用方式

```yaml
params:
  schema: schema/params.json
  groups:                          # 可选，UI 分组顺序（未声明则用 schema 内 x-ui.group）
    - {key: basic, title: 基础配置}
    - {key: network, title: 网络}
    - {key: advanced, title: 高级选项, collapsed: true}
  presets:                         # 可选，常用组合，一键填充
    - name: 生产推荐
      values: {maxmemoryPolicy: allkeys-lru, appendonly: "yes"}
```

### 5.2 params.json（JSON Schema 2020-12 子集 + `x-ui`）

平台支持的校验关键字：`type`、`properties`、`required`、`default`、`enum`、`minimum`、`maximum`、`minLength`、`maxLength`、`pattern`、`items`、`minItems`、`maxItems`、`description`、`title`、`oneOf`（仅用于枚举对象）。

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "required": ["installDir", "dataDir", "password"],
  "properties": {
    "installDir": {
      "type": "string",
      "title": "安装目录",
      "default": "/opt/redis",
      "pattern": "^/[a-zA-Z0-9._/-]+$",
      "x-ui": {"group": "basic", "order": 10, "placeholder": "/opt/redis"}
    },
    "dataDir": {
      "type": "string",
      "title": "数据目录",
      "default": "/data/redis",
      "pattern": "^/[a-zA-Z0-9._/-]+$",
      "x-ui": {"group": "basic", "order": 20}
    },
    "password": {
      "type": "string",
      "title": "访问密码",
      "minLength": 8,
      "x-ui": {"group": "basic", "order": 30, "widget": "password", "secret": true}
    },
    "maxmemory": {
      "type": "string",
      "title": "maxmemory",
      "default": "0",
      "pattern": "^\\d+([kmg]b)?$",
      "x-ui": {"group": "advanced", "order": 10}
    },
    "sentinelQuorum": {
      "type": "integer",
      "title": "哨兵法定票数",
      "default": 2,
      "minimum": 1,
      "maximum": 5,
      "x-ui": {"group": "advanced", "order": 20, "visibleWhen": "cluster.topology == 'sentinel'"}
    }
  }
}
```

**`x-ui` 字段**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `group` | string | 所属分组，对应 `params.groups[].key` |
| `order` | int | 组内排序，升序 |
| `widget` | string | 强制控件：`text`\|`password`\|`number`\|`switch`\|`select`\|`textarea`\|`path`\|`port`\|`ip`\|`kv` |
| `placeholder` | string | 占位提示 |
| `help` | string | 字段下方帮助文案（Markdown 简版） |
| `secret` | bool | 敏感值：日志脱敏；列表/详情接口以 `******` 掩码返回，仅编辑页通过 `/clusters/{id}/params/reveal` 解密回显 |
| `advanced` | bool | 折叠到高级区 |
| `visibleWhen` | string | 条件表达式，用于字段联动显隐（语法见 §7.4） |
| `unit` | string | 单位后缀（MB、秒） |

**控件推导规则**（未显式 `widget` 时）：`type=boolean` → `switch`；`type=integer/number` → `number`；有 `enum` → `select`；`format=ipv4` → `ip`；其余 → `text`。

### 5.3 敏感参数

`x-ui.secret: true` 的参数在：任务详情 API 中返回 `"******"`；日志脱敏；计划快照中加密存储（复用凭据加密逻辑）。

---

## 6. 步骤（steps）

### 6.1 文件结构

```yaml
# steps/configure.yaml
phase: configure          # 必填，必须与 manifest.topologies[].steps 的 key 一致
defaults:                 # 可被单个步骤覆盖
  timeout: 300s
  retry: {times: 2, interval: 5s}
  scope: {targets: all, order: parallel}
steps:
  - id: render-redis-conf
    name: 渲染 redis.conf
    ...
```

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `phase` | string | 是 | — | `precheck`\|`baseline`\|`install`\|`configure`\|`start`\|`cluster`\|`verify` |
| `defaults` | object | 否 | — | 步骤默认值（`timeout`、`retry`、`scope`、`onFailure`） |
| `steps` | []Step | 是 | — | 至少 1 个 |

### 6.2 Step 字段

```yaml
- id: configure-sentinel
  name: 配置哨兵
  description: 生成 sentinel.conf 并校验语法
  scope:
    targets: role:sentinel         # 见 §6.3
    order: parallel                # parallel | serial | rolling
    concurrency: 5                 # 覆盖全局并发
  when: "cluster.topology == 'sentinel'"
  timeout: 120s
  retry:
    times: 2
    interval: 5s
    maxInterval: 60s
    on: 'result.exitCode != 0 && !(result.stdout contains "already configured")'
  onFailure: abort                 # abort | continue
  sensitive: false
  check:
    type: command
    run: "grep -q '^sentinel monitor' /etc/redis/sentinel.conf"
  actions:
    - type: template
      src: templates/sentinel.conf.tmpl
      dst: "/etc/redis/sentinel.conf"
      mode: "0640"
      owner: redis:redis
  verify:
    - type: assert
      expr: 'result.exitCode == 0'
      message: "sentinel.conf 校验失败"
```

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | string | 是 | — | 同阶段内唯一，`^[a-z][a-z0-9-]{2,63}$`；续跑与日志定位依赖它 |
| `name` | string | 是 | — | UI 展示（中文） |
| `description` | string | 否 | — | 展开后显示的说明 |
| `scope` | object | 否 | `{targets: all, order: parallel}` | 见 §6.3 |
| `when` | string | 否 | `true` | 条件表达式，false 则 `skipped(condition_false)` |
| `timeout` | duration | 否 | `300s` | 单次执行超时（含重试中的每次） |
| `retry` | object | 否 | `{times: 2, interval: 5s}` | 见 §6.4 |
| `onFailure` | string | 否 | `abort` | `abort` 中止任务；`continue` 记录失败后继续执行后续步骤（任务最终仍标记为失败） |
| `sensitive` | bool | 否 | false | 该步骤输出整体脱敏（用于含密钥的命令） |
| `alwaysRun` | bool | 否 | false | 为 true 时**跳过 `check` 幂等探测**、每次都执行（用于 `precheck`、`verify`）。**它不改变失败处理**：想让断言失败后继续，需配合 `onFailure: continue` |
| `check` | Action | 否 | — | 幂等探测：`run` 成功即视为已完成并标记 `skipped(already_done)`；除 `alwaysRun: true` 外**必填** |
| `actions` | []Action | 是 | — | 顺序执行的动作列表 |
| `verify` | []Action | 否 | — | 动作完成后的断言（`assert` 类型） |

### 6.3 scope（执行范围）

| `targets` 取值 | 含义 |
| --- | --- |
| `all` | 全部节点 |
| `role:<role>` | 指定角色的节点，如 `role:replica`（角色需在当前拓扑中声明） |
| `[0, 1]` | 整数数组，按下标指定（0 基，非空且不重复）；YAML 写作 `targets: [0, 1]` |
| `primary` | `primary: true` 的节点 |
| `all-except-primary` | 除主节点外全部 |
| `first` | `nodes[0]` |

> `scope.targets` 在 `schema/{steps,manifest}.schema.json` 中约束为 `oneOf`：固定关键字枚举 `all/first/primary/all-except-primary`、模式 `^role:[A-Za-z0-9_.-]+$` 或非负整数数组（`minItems: 1`、`uniqueItems: true`）。`role:<role>` 是否已声明仍由 `plugin validate` 在加载期按 `manifest.topologies[].roles` 校验。

| `order` 取值 | 语义 | 典型用途 |
| --- | --- | --- |
| `parallel` | 全部目标并发（受 `concurrency` 与全局 `maxParallelHosts` 双重限制） | 安装、渲染、启动 |
| `serial` | 严格按下标顺序逐个执行，前一个失败即中止 | Erlang Cookie 分发、证书签发 |
| `rolling` | 逐个执行，每个节点完成后执行该节点的健康探测（取 `health` 中 `rolling: true` 的检查） | ES 节点逐个加入、RabbitMQ 集群扩展 |

**变量可见性差异**：`targets` 为多节点时，`node.*` 指当前正在执行的主机；`nodes[i].*` 指全量节点。

### 6.4 重试

```yaml
retry:
  times: 2                 # 额外重试次数，0 表示不重试
  interval: 5s             # 首次间隔，指数退避 ×2
  maxInterval: 60s
  on: 'result.exitCode != 0'   # 默认；命中才重试
```

重试计数在 `step_execution.attempt` 中累计并展示；每次重试写一条 `retry` 级别日志。

---

## 7. 动作（Action）

动作是步骤内唯一可执行的单元，共 8 种。所有动作都支持通用字段 `when`（条件表达式）与 `name`（展示名）。

### 7.1 `command` —— 远端命令

```yaml
- type: command
  name: 启动 Redis
  run: "systemctl daemon-reload && systemctl enable --now redis"
  sudo: true
  dir: /tmp
  env:
    REDIS_PORT: "{{ .cluster.ports.client }}"
  stdin: "{{ .params.password }}"          # 敏感数据用 stdin，不进命令行
  timeout: 60s
  ignoreExitCode: false
  expect:
    exitCode: 0
    stdoutContains: "Active: active"
    stderrNotMatches: "error|fatal"
  redactStdin: true
```

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `run` | string | 是 | — | Shell 单行命令（通过 `sh -c` 执行），模板渲染后执行 |
| `sudo` | bool | 否 | false | 以 root 执行 |
| `dir` | string | 否 | 登录目录 | 工作目录 |
| `env` | map | 否 | — | 追加环境变量（渲染） |
| `stdin` | string | 否 | — | 标准输入，用于避免密码出现在命令行 |
| `timeout` | duration | 否 | 步骤 timeout | 覆盖 |
| `ignoreExitCode` | bool | 否 | false | 非 0 也不视为失败（需配合 `expect`） |
| `expect` | object | 否 | — | 结果断言，见下表 |
| `redactStdin` | bool | 否 | true | stdin 不出现在日志 |

`expect` 字段：`exitCode`（int）、`stdoutContains`（string）、`stdoutMatches`（正则）、`stderrContains`（string）、`stderrNotMatches`（正则）。

> 所有动作都支持通用字段 `when`（条件表达式，为 false 时跳过该动作），用于同一插件内按角色差异化执行，例如仅在主节点通过 VIP 发起探测。

> **命令书写约束**：① 不使用交互式命令（`vi`、`top`）；② 所有变量插值必须用 `quote` 函数包裹字符串参数，如 `mkdir -p {{ .params.dataDir | quote }}`；③ 依赖 `&&` 串联以保证失败短路；④ 禁止 `sudo sh -c 'curl ... | bash'`（校验器会告警）。

### 7.2 `script` —— 上传并执行脚本

```yaml
- type: script
  name: 编译安装 Redis
  src: scripts/install-redis.sh
  interpreter: /bin/bash
  args: ["{{ .software.version }}", "{{ .params.installDir }}"]
  sudo: true
  env:
    MYSQL_PWD: "{{ .params.dbPassword }}"   # 避免密码出现在命令行/进程列表
  timeout: 1800s
  cleanup: true
  remoteDir: /tmp/mwdeploy
  checksum: "sha256:9f2c..."       # 可选，校验包内脚本完整性
```

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `src` | string | 是 | — | 插件包内相对路径 |
| `interpreter` | string | 否 | 按 shebang / `/bin/bash` | 解释器 |
| `args` | []string | 否 | — | 参数，逐个 `shellQuote` |
| `sudo` | bool | 否 | false | root 执行 |
| `env` | map | 否 | — | 追加环境变量（渲染），可配合 `sudo` 使用 |
| `timeout` | duration | 否 | `600s` | — |
| `cleanup` | bool | 否 | true | 执行后删除远端临时脚本 |
| `remoteDir` | string | 否 | `/tmp/mwdeploy` | 落地目录 |

**脚本编写契约**（写入规范，供插件作者遵守）：

```bash
#!/usr/bin/env bash
set -euo pipefail
# 参数顺序与 args 一致
VERSION="$1"
INSTALL_DIR="$2"
# 输出约定：关键进度用 "[mwdeploy] step=..." 前缀，便于日志高亮
echo "[mwdeploy] downloading redis ${VERSION}"
# 幂等：脚本内部也要可重入
[[ -x "${INSTALL_DIR}/bin/redis-server" ]] && { echo "[mwdeploy] already installed"; exit 0; }
```

### 7.3 `upload` —— 文件分发

```yaml
- type: upload
  name: 分发安装包
  src: "files/redis-{{ .software.version }}.tar.gz"
  dst: "/tmp/mwdeploy/redis-{{ .software.version }}.tar.gz"
  mode: "0644"
  owner: root:root
  backup: false
  checksum: "{{ .software.sha256 }}"
  createDirs: true
```

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `src` | string | 是 | — | 包内路径或 `artifacts://<name>/<version>/<file>` |
| `dst` | string | 是 | — | 远端绝对路径 |
| `mode` | string | 否 | `0644` | 八进制字符串 |
| `owner` | string | 否 | 当前用户 | `user:group` |
| `backup` | bool | 否 | false | 覆盖前备份 |
| `checksum` | string | 否 | — | `sha256:xxx`，远端计算比对，不一致则失败 |
| `createDirs` | bool | 否 | true | 自动 `mkdir -p` 父目录 |
| `sudo` | bool | 否 | false | 目标路径需要 root 权限时置 true（登录用户非 root 时必须） |

实现要求：先上传到 `<dst>.tmp.<rand>`，校验摘要后 `chown/chmod` 再 `mv` 原子替换。

### 7.4 `template` —— 模板渲染落盘

```yaml
- type: template
  name: 渲染 redis.conf
  src: templates/redis.conf.tmpl
  dst: "/etc/redis/redis.conf"
  mode: "0640"
  owner: redis:redis
  backup: true
  keepBackups: 5
  validate: "redis-server {{ .params.installDir }}/etc/redis.conf --test-memory 1 >/dev/null 2>&1 || true"
  skipIfUnchanged: true
```

| 字段 | 类型 | 必填 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `src` | string | 是 | — | 模板路径 |
| `dst` | string | 是 | — | 远端绝对路径（支持变量） |
| `mode` / `owner` | string | 否 | `0644` / 当前用户 | — |
| `sudo` | bool | 否 | false | 目标目录需要 root 权限时置 true |
| `backup` | bool | 否 | true | 已存在则备份 |
| `keepBackups` | int | 否 | 5 | 保留份数，超出删除最旧 |
| `validate` | string | 否 | — | 落盘前语法校验命令（用临时文件），失败不替换 |
| `skipIfUnchanged` | bool | 否 | true | 与目标文件摘要相同则跳过 |

**模板上下文**：完整变量命名空间（§8）+ sprig 函数 + 自定义函数：

| 函数 | 说明 |
| --- | --- |
| `quote` | 加单引号并转义，用于 shell / 配置值 |
| `dquote` | 加双引号并转义 |
| `ipAt n` | `nodes[n].ip`，越界报错 |
| `roleOf n` | `nodes[n].role` |
| `cidr "10.0.0.0/24"` | 由节点 IP 推导网段（需同网段） |
| `seq 1 3` | 生成整数序列，用于枚举渲染 |
| `toJson` / `toYaml` | 结构体序列化 |
| `b64enc` | base64（sprig 内置） |

### 7.5 `wait` —— 等待条件成立

```yaml
- type: wait
  name: 等待端口监听
  until: port            # port | process | file | command | cluster
  params:
    host: "{{ .node.ip }}"
    port: "{{ .cluster.ports.client }}"
  interval: 2s
  timeout: 120s
```

| `until` | 参数 | 成功条件 |
| --- | --- | --- |
| `port` | `host`(默认 node.ip), `port` | TCP 可连接 |
| `process` | `name`（支持模式匹配）| `pgrep -f` 有结果 |
| `file` | `path`, `contains`(可选) | 文件存在且内容包含 |
| `command` | `run`, `expect.exitCode` | 命令返回预期码 |
| `cluster` | `check`（健康检查 id） | 该检查通过 |

等待期间不产生重试记录，超时视为步骤失败（是否重试由 `retry` 决定）。

### 7.6 `assert` —— 断言

```yaml
- type: assert
  name: 校验集群节点数
  expr: 'clusterResult.nodes >= 3 && result.exitCode == 0'
  message: "InnoDB Cluster 节点数不足 3，实际 {{ clusterResult.nodes }}"
```

`expr` 为布尔表达式（语法见 §8.4），支持对 `result`（上一个动作的结果：`exitCode`、`stdout`、`stderr`）与变量求值。失败时 `message` 渲染后作为错误信息。

### 7.7 `sleep` —— 固定等待

```yaml
- type: sleep
  duration: 5s
```

仅用于确有固定延迟的场景（如 systemd 启动后短暂等待），超过 30s 校验器告警，建议改用 `wait`。

### 7.8 `baseline` —— 引用内置系统基线

```yaml
- type: baseline
  name: 关闭 SELinux
  module: selinux
  params:
    state: disabled           # enforcing | permissive | disabled
  rebootIfNeeded: true        # 需要时提示人工重启（不自动重启）
```

`module` 取值与参数由 03 文档 §4 定义，共 10 个：`hosts`、`selinux`、`swap`、`ulimit`、`sysctl`、`firewalld`、`chrony`、`timezone`、`thp`、`users`。

推荐用法（`steps/baseline.yaml`）：

```yaml
phase: baseline
steps:
  - id: baseline-os
    name: 系统基线初始化
    scope: {targets: all, order: parallel, concurrency: 20}
    check:
      type: command
      run: "test -f /etc/mwdeploy/baseline.done && grep -q '{{ .cluster.id }}' /etc/mwdeploy/baseline.done"
    actions:
      - {type: baseline, module: hosts,     params: {entries: "{{ .cluster.hostsEntries }}"}}
      - {type: baseline, module: selinux,   params: {state: disabled}}
      - {type: baseline, module: swap,      params: {enabled: false}}
      - {type: baseline, module: ulimit,    params: {nofile: 65535, nproc: 65535}}
      - {type: baseline, module: sysctl,    params: {profile: "{{ .params.sysctlProfile }}"}}
      - {type: baseline, module: thp,       params: {state: never}}
      - {type: baseline, module: firewalld, params: {state: stopped_or_open, ports: "{{ .cluster.openPorts }}"}}
      - {type: baseline, module: chrony,    params: {ensureSynced: true}}
    verify:
      - type: assert
        expr: 'facts.selinux != "enforcing" || params.selinuxMode == "keep"'
        message: "SELinux 未关闭，请检查 {{ .node.ip }}"
```

---

## 8. 变量命名空间

### 8.0 模板语法（必读）

插件中的命令、配置模板、`message` 等文本均按 Go `text/template` 语法渲染，**访问变量必须带 `.` 前缀**：

```gotemplate
port {{ .cluster.ports.client }}
requirepass {{ .params.password | quote }}

{{- range .params.upstreamServers }}
server {{ . }} max_fails=3;
{{- end }}

{{- if eq .node.role "replica" }}
replicaof {{ .cluster.primaryIp }} {{ .cluster.ports.client }}
{{- end }}
```

| 规则 | 说明 |
| --- | --- |
| `.` 前缀 | `{{ params.password }}` 会被解析为函数调用并报 `function "params" not defined`，必须写 `{{ .params.password }}` |
| 关键字后同样需要 | `{{ if eq .node.role "replica" }}`、`{{ range .params.backends }}` |
| 缺失即失败 | 渲染开启 `missingkey=error`，未定义变量直接失败，不会静默输出空值 |
| 残留检测 | 渲染结果中若仍含 `{{`，整步失败，避免半渲染产物落盘 |
| 引号 | 字符串进入 shell 必须用 `quote`（单引号转义），如 `mkdir -p {{ .params.dataDir | quote }}` |

### 8.1 全局变量表

| 命名空间 | 字段 | 示例 | 说明 |
| --- | --- | --- | --- |
| `params.*` | 用户输入 + schema 默认值 | `params.dataDir` | 已校验、已填默认 |
| `cluster.*` | `id`、`name`、`topology`、`nodeCount`、`primaryIp`、`allIps`、`vip`、`ports.<name>`、`openPorts`、`hostsEntries`、`agentsStr`、`cpuCores`(最小核数) | `cluster.primaryIp` | 平台派生 |
| `nodes[i].*` | `index`、`ip`、`hostname`、`hostId`、`role`、`roles`、`labels` | `nodes[0].ip` | 全量节点，下标 0 为主 |
| `node.*` | 当前执行主机（多目标时） | `node.ip` | 单目标时等于 `nodes[0]` |
| `facts.*` | `os.family`、`os.versionId`、`os.prettyName`、`kernel`、`arch`、`cpuCores`、`memTotalMB`、`diskAvailGB`（各挂载点 map）、`selinux`、`ulimits.nofile`、`swapEnabled`、`timezone`、`usedPorts` | `facts.os.family` | precheck 前采集 |
| `software.*` | `version`、`sha256`、`artifactPath` | `software.version` | 用户所选版本 |
| `plugin.*` | `name`、`version`、`installRoot` | `plugin.version` | 插件元信息 |
| `env.*` | `taskId`、`timestamp`、`randomSuffix` | `env.randomSuffix` | 平台运行期值 |
| `secrets.*` | 由 `secretRef` 声明的敏感变量 | — | 日志恒为 `******` |
| `result.*` | 上一个动作结果：`exitCode`、`stdout`、`stderr`、`durationMs` | `result.exitCode` | 仅 `verify`/`assert` 可见 |

> 变量在渲染前后各做一次**未知变量检测**：任何渲染后仍含 `{{ ... }}` 的产物直接失败，避免 `maxmemory {{ .params.maxmemory }}` 这类静默错误落盘。

### 8.2 内置派生变量（`cluster.*` 计算规则）

| 变量 | 计算 |
| --- | --- |
| `cluster.id` | 集群实例 ID（数字） |
| `cluster.name` | 用户填写的集群名 |
| `cluster.topology` | 拓扑名 |
| `cluster.nodeCount` | 节点数 |
| `cluster.primaryIp` | `nodes[0].ip` |
| `cluster.allIps` | 全部 IP 数组 |
| `cluster.openPorts` | `topologies[].ports` 展开的端口列表（去重，含 VIP 场景处理） |
| `cluster.hostsEntries` | `<ip> <hostname>` 行数组，用于 baseline `hosts` |
| `cluster.cpuCores` | 全部节点 `cpuCores` 的最小值（避免按主编译参数溢出） |
| `cluster.vip` | 仅当 parameters 中存在 `vip` 字段时可用 |

### 8.3 值类型与转换

- 所有变量在模板中为**字符串安全**类型；整数参与比较可直接使用。
- `null` 与空字符串：渲染为空串，但 `assert` 中 `null != ""`，插件应显式给默认值。
- 数组渲染需用 `range` 或 `toJson`/`join`。

### 8.4 表达式语法（`when`、`retry.on`、`assert.expr`、`x-ui.visibleWhen`）

基于 `expr-lang/expr`，支持：

```text
==  !=  >  >=  <  <=         比较
&&  ||  !                     逻辑
in  not in                    集合包含：'sentinel' in cluster.topologies
=~                            正则匹配：result.stderr =~ '(?i)timeout'
contains / startsWith / endsWith
? :                           三元
```

示例：

```yaml
when: "cluster.topology == 'sentinel' && params.requireTLS == true"
when: "node.index > 0"
when: "facts.os.family in ['rhel'] && facts.os.versionId in ['8','9']"
retry.on: 'result.exitCode != 0 && !(result.stdout contains "already")'
```

**限制**：禁止函数定义、赋值、循环；只读变量访问；求值超时 100ms；未定义变量直接报错（不静默为 false）。

---

## 9. 健康检查（health）

```yaml
health:
  - id: redis-ping
    name: Redis PING 探活
    scope: {targets: all}
    rolling: true                 # 供 rolling 顺序与后续监控复用
    timeout: 10s
    check:
      type: command
      run: "redis-cli -h {{ .node.ip }} -p {{ .cluster.ports.client }} -a {{ .params.password | quote }} --no-auth-warning PING"
      expect: {stdoutContains: PONG}
    severity: critical            # critical | warning

  - id: sentinel-master
    name: 哨兵识别到主节点
    scope: {targets: role:sentinel}
    check:
      type: command
      run: "redis-cli -p {{ .cluster.ports.sentinel }} SENTINEL get-master-addr-by-name {{ .cluster.name }}"
      expect: {stdoutContains: "{{ .cluster.primaryIp }}"}
    severity: critical
```

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `id` | string | 是 | 集群内唯一 |
| `name` | string | 是 | 展示名 |
| `scope` | object | 是 | 复用 §6.3 |
| `when` | string | 否 | 条件表达式，为 false 时该检查不参与 `verify` 与后续监控（如仅集群拓扑需要的 Group Replication 检查） |
| `rolling` | bool | 否 | 是否用于 `rolling` 顺序的健康闸门 |
| `timeout` | duration | 否 | 默认 30s |
| `check` | Action | 是 | 一般为 `command` |
| `severity` | string | 否 | `critical` 失败即校验失败；`warning` 仅告警 |

`verify` 阶段默认执行**全部** `health` 检查并汇总：Planner 把每个检查展开为 `verify` 阶段末尾的步骤（`stepId = health-<id>`，`alwaysRun: true`，按 `scope.targets` 扇出、按 `when` 逐节点求值），执行结果写入实例的最近一次健康快照（`cluster.health`，按检查项与主机列出）。

- `severity: critical`：检查失败会使 `verify` 阶段与任务失败；
- `severity: warning`：检查失败仅告警（步骤记为失败并标记 `errorCode=health_warning`，不影响任务成功与实例状态）；
- `rolling: true` 的检查同时作为 `order: rolling` 步骤的推进闸门：每个节点步骤成功后立即执行该节点上的 rolling 检查，critical 失败会阻断后续节点滚动。

---

## 10. 打包与校验

### 10.1 生成摘要

```bash
# 在插件根目录执行，排除 checksums.txt 自身
find . -type f ! -name 'checksums.txt' ! -name 'checksums.txt.sig' -print0 \
  | sort -z | xargs -0 sha256sum > checksums.txt
```

`checksums.txt` 格式：`<64位hex>  <相对路径>`（两空格）。

### 10.2 签名（可选）

```bash
# Ed25519，平台信任列表中的公钥对应私钥
mwdeploy plugin sign ./redis --key ~/.mwdeploy/plugin.key
# 产出 checksums.txt.sig（base64 的 detached 签名，签名内容为 checksums.txt 原始字节）
```

### 10.3 validate 校验项清单

`mwdeploy plugin validate` 必须检查（失败即 `invalid`，错误精确到字段路径）：

| 类别 | 检查项 |
| --- | --- |
| 结构 | YAML 可解析；未知字段（strict）；`apiVersion`/`kind` 正确 |
| 引用 | `params.schema`、`steps.*`、`templates/*`、`scripts/*`、`files/*` 存在且路径合法 |
| 语义 | 7 阶段齐全（`cluster` 仅多节点拓扑必需）；`steps[].phase` 与文件 `phase` 一致 |
| 幂等 | 非 `baseline` 阶段每步有 `check` 或 `alwaysRun: true`；`check` 为单动作 |
| 拓扑 | `nodeRange` 合法；`roles` 的 min/max 可满足 `nodeRange`；`primary` 唯一；`requireOdd` 合理 |
| 端口 | 端口在 1–65535；同拓扑无重复 |
| 变量 | 所有 `{{ }}` 引用的根命名空间在允许列表内；`params.*` 引用的字段存在于 schema |
| schema | JSON Schema 合法；每字段有 `title`；`required` 字段无 `default` 时必须在 UI 必填 |
| 安全 | 命令中未出现 `curl ... \| bash`、`chmod 777`；`sudo: true` 的动作有说明 |
| 兼容 | `platform.compat` 与当前平台版本匹配 |
| 摘要 | `checksums.txt` 覆盖全部文件且摘要一致（发布版强制） |

### 10.4 加载状态

| 状态 | 含义 | 可用性 |
| --- | --- | --- |
| `loaded` | 校验通过 | 可创建集群 |
| `invalid` | 校验失败 | 不可用，UI 展示错误列表 |
| `incompatible` | 平台版本不匹配 | 不可新建，存量集群可查看 |
| `untrusted` | 签名校验失败 | 不可用 |
| `removed` | 目录被删除 | 仅历史记录可查 |

**热加载行为**：文件变更后 500ms 去抖重载；重载失败保留上一可用版本并告警；已运行任务使用计划快照（不受影响）。

---

## 11. 兼容与演进

| 变更 | 是否需要升 `apiVersion` | 处理方式 |
| --- | --- | --- |
| 新增可选字段 | 否 | 旧平台忽略（但 `strict` 模式会拒绝 → 需同时提升 `platform.compat` 下限） |
| 新增动作类型 | **是** | 平台需实现解释器 |
| 新增阶段 | **是** | 破坏固定流水线 |
| 修改字段语义 | **是** | — |
| 修改模板或步骤内容 | 否 | 提升 `metadata.version` |

**版本共存**：同一 `metadata.name` 可安装多个 `metadata.version`，集群实例记录创建时使用的版本，重试沿用该版本（除非用户显式选择新版本重建计划）。

---

## 12. 插件作者检查清单

- [ ] 7 个阶段齐全，`cluster` 阶段仅在多节点拓扑声明
- [ ] 每个非 `baseline` 步骤都有可执行的 `check`，确需每次执行的步骤显式 `alwaysRun: true`
- [ ] 区分 `alwaysRun`（跳过 check）与 `onFailure: continue`（失败继续），按意图选择，不要用前者期望后者
- [ ] 模板字段（`run`/`message`/`src`/`dst`/`env`）语法可由 `mwdeploy plugin validate` 静态检查，`message` 只在失败时渲染，务必提前校验
- [ ] 所有字符串参数经 `quote` 插值，密码类走 `stdin` + `secret`
- [ ] `baseline` 使用内置模块，不自造 SELinux/ulimit 命令
- [ ] 端口在 `topologies[].ports` 声明，且写入防火墙放行列表
- [ ] 健康检查能真实反映"可用"，而非仅"进程存在"
- [ ] `params.json` 每个字段有 `title`，敏感字段标 `secret`
- [ ] 在 3 台干净主机上验证：首次部署成功；重复部署全部 `already_done`
- [ ] 中途 kill 任务后重试可续跑成功
- [ ] `checksums.txt` 已生成，`validate` 无错误

---

## 13. 最小完整示例（骨架）

```yaml
# manifest.yaml
apiVersion: mwdeploy.io/v1
kind: MiddlewarePlugin
metadata:
  name: demo
  version: 0.1.0
  displayName: Demo 中间件
  category: other
  description: 用于学习规范的最小插件
platform:
  compat: ">=0.1.0 <1.0.0"
  os:
    - {family: rhel, versions: ["8", "9"]}
  arch: [amd64]
software:
  - version: "1.0.0"
    default: true
    source: {type: url, url: "https://example.com/demo-1.0.0.tar.gz", sha256: "<64hex>"}
    install: {type: tarball, stripComponents: 1}
topologies:
  - name: standalone
    displayName: 单机
    nodeRange: {min: 1, max: 1}
    roles:
      server: {displayName: 服务节点, min: 1, max: 1, primary: true}
    ports:
      - {name: http, port: 18080, protocol: tcp, scope: perNode}
    steps:
      precheck: steps/precheck.yaml
      baseline: steps/baseline.yaml
      install: steps/install.yaml
      configure: steps/configure.yaml
      start: steps/start.yaml
      verify: steps/verify.yaml
params:
  schema: schema/params.json
  groups:
    - {key: basic, title: 基础配置}
health:
  - id: http-ok
    name: HTTP 探测
    scope: {targets: all}
    rolling: true
    check:
      type: command
      run: "curl -fsS -o /dev/null -w '%{http_code}' http://{{ .node.ip }}:{{ .cluster.ports.http }}/healthz"
      expect: {stdoutMatches: "^200$"}
    severity: critical
reserved: {}
```

完整可运行示例见 `examples/plugins/`（redis 为最完整参考实现）。

---

## 14. 开发与验证工作流（定稿）

按以下步骤开发一个可交付插件：

```bash
# 1. 复制骨架并填写 manifest.yaml / schema/params.json / steps/*.yaml / templates/*
cp -r examples/plugins/redis ./data/plugins/my-plugin

# 2. 静态校验（YAML 结构、字段引用、变量命名空间、安全红线、compat）
./bin/mwdeploy plugin validate ./data/plugins/my-plugin

# 3. 生成 checksums.txt（发布/随包分发必做）
cd ./data/plugins/my-plugin
find . -type f ! -name 'checksums.txt' ! -name 'checksums.txt.sig' -print0 \
  | sort -z | xargs -0 sha256sum > checksums.txt
cd -

# 4. 配置 plugins.dir 指向开发目录，启动平台（watch: true 自动热加载）
MWDEPLOY_PLUGINS_DIR=./data/plugins ./bin/mwdeploy --config config.yaml
```

**验证清单**（与上表 §12 配合）：

| 阶段 | 验证方式 |
| --- | --- |
| 静态 | `plugin validate` 无错误；`checksums.txt` 一致；开启信任时 `plugin sign` 签名通过 |
| 单机 | 假执行器 `go test ./internal/api -run TestDeployAllPlugins` 通过；真实 Docker 环境 `./test/docker/run.ps1 -Only <plugin>` 通过 |
| 幂等 | 同一实例二次部署全部 `already_done`，不重复执行破坏性动作 |
| 续跑 | 注入一次步骤失败 → 检查 `contextSnapshot` → 排除故障 → `POST /tasks/:id/retry` 续跑成功 |
| 故障演练 | 断网、端口占用、磁盘满与平台重启四类场景见 `test/drill/run-drill.ps1` 与 `docs/07-install-guide.md` §12 |

> 契约版本已正式转正为 `mwdeploy.io/v1`（M5 生产就绪，原 `v1alpha1` 插件需升级 `apiVersion` 并重新生成 `checksums.txt`）。
> 按 §11 的演进规则，仅新增动作类型、新增阶段或修改字段语义时才升 `apiVersion`（下一个破坏性契约使用 `v1alpha2`），
> 新增可选字段、模板或步骤内容只需提升 `metadata.version` 并更新 `checksums.txt`。
