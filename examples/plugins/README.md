# 示例插件包

本目录提供 13 个中间件/运行时 + 1 个系统基线插件的部署包示例，均遵循 `mwdeploy.io/v1` 规范（见 `docs/02-plugin-spec.md`）。

> **发布包分发**：插件不再编译进二进制，而是随发布包放在与可执行文件同级的 `plugins/` 目录，解压即用。
> 修改插件后重新打包即可；现场也可直接投放到 `plugins.dir`（默认 `./data/plugins`）覆盖同名同版本插件，平台热加载，无需重启。

| 插件 | 单机 | 高可用 | 完整度 | 参考价值 |
| --- | --- | --- | --- | --- |
| `redis` | ✅ | 主从 + 哨兵（3–9 节点，哨兵共置） | ★★★★★ | **首选参考**：覆盖全部 7 个阶段、共置角色、模板、脚本、健康检查 |
| `mysql` | ✅ | InnoDB Cluster（3–9 节点 + Router 共置） | ★★★★☆ | Group Replication、mysqlsh 编排、密码安全传递 |
| `nginx` | ✅ | Keepalived VIP 双机 | ★★★★☆ | VIP 校验、`order: rolling`、系统包安装分支 |
| `rabbitmq` | ✅ | 集群（3–5 节点） | ★★★★☆ | Erlang Cookie 分发、集群加入幂等、包装脚本 |
| `elasticsearch` | ✅ | 集群（3–9 节点） | ★★★★☆ | 内核参数强依赖、bootstrap checks、堆配置 |
| `logstash` | ✅ | – | ★★★☆☆ | TCP JSON 输入、Elasticsearch 地址参数化、配置语法校验 |
| `openjdk` | ✅ | –（可多机安装） | ★★★☆☆ | 解压安装 JDK、JAVA_HOME、全局命令软链 |
| `prometheus` | ✅ | – | ★★★☆☆ | TSDB、自监控、`promtool` 配置校验、可追加 scrape_configs |
| `node-exporter` | ✅ | –（1–100 台批量） | ★★★☆☆ | 主机指标 Agent、textfile collector、systemd 托管 |
| `grafana` | ✅ | – | ★★★☆☆ | SQLite 后端、管理员初始化、`/api/health` 校验 |
| `xxl-job` | ✅ | 多节点共享 MySQL（2–10 节点） | ★★★☆☆ | 外部 MySQL 连接参数化、SQL 单次幂等初始化、Java/Spring Boot 服务 |
| `minio` | ✅ | – | ★★★☆☆ | S3 对象存储、minio/mc 二进制安装与软链、凭据经 env 文件注入、健康端点校验 |
| `nacos` | ✅ | 集群（3–9 节点 + 外部 MySQL） | ★★★★☆ | 外部 MySQL 参数化建库建表、`cluster.conf` 渲染、nacos.home 软链到 FHS 配置/日志目录、Raft 端口校验 |
| `os-baseline` | ✅ | –（主机基线，1–100 台批量） | ★★★★☆ | 纯基线插件：SELinux/防火墙/swap/ulimit/sysctl/THP/chrony，中间件部署前的统一初始化 |

> 示例包均使用真实安装包摘要。替换安装包后必须同步更新 `manifest.yaml` 的 `software[].source.sha256` 和 `checksums.txt`，否则 `upload` 阶段校验失败。

## 结构约束与编辑器提示

平台级契约 Schema 位于仓库根目录 `schema/`（并内嵌进平台二进制，独立于示例插件目录）：

| 文件 | 约束对象 | 主要内容 |
| --- | --- | --- |
| `schema/manifest.schema.json` | `manifest.yaml` | 必填字段、枚举（category/os.family/arch）、`source.type=file` 必须有 `file`、端口范围、角色 assign 等 |
| `schema/steps.schema.json` | `steps/*.yaml` | 7 个阶段、步骤必填项、8 种动作类型、`check` 必须是 command、枚举与类型 |

每个 YAML 首行已声明（相对本仓库根目录 `schema/`）：

```yaml
# yaml-language-server: $schema=../../schema/manifest.schema.json
# yaml-language-server: $schema=../../../schema/steps.schema.json
```

- **VS Code**：安装 YAML 扩展后即可字段补全、未知字段标红、枚举下拉提示
- **IntelliJ IDEA**：`Settings → Languages & Frameworks → Schemas and DTDs → JSON Schema Mappings` 添加映射
- **CI**：
  ```bash
  check-jsonschema --schemafile schema/manifest.schema.json examples/plugins/*/manifest.yaml
  check-jsonschema --schemafile schema/steps.schema.json examples/plugins/*/steps/*.yaml
  ```

`mwdeploy plugin validate` 使用平台内嵌的 Schema 自动做结构校验，不依赖插件目录相对路径；在发布包或任意目录校验自定义插件同样生效。

> JSON Schema 只负责**结构**；文件引用是否存在、角色 min/max 与 nodeRange 是否兼容、`params.*` 引用是否有效、模板语法等仍由 `plugin validate` 校验。

## 目录规范（FHS）

插件在目标机上下发的目录遵循 FHS，均可通过参数覆盖，默认值如下：

| 用途 | 默认路径 | 参数 |
| --- | --- | --- |
| 程序 | `/opt/<pkg>` | `installDir` |
| 配置 | `/etc/opt/<pkg>` | `configDir` |
| 数据 | `/var/opt/<pkg>/data` | `dataDir`（nginx 使用 `cacheDir` = `/var/opt/nginx/cache`） |
| 日志 | `/var/opt/<pkg>/log` | `logDir` |
| 运行时（pid/socket） | `/run/<pkg>` | 固定，不提供参数 |

说明：

- Redis 的 `configDir`（`/etc/opt/redis`）属主为 `redis`，因为 Sentinel 运行时会重写自身配置文件；
  其余插件的配置目录为 `root:<service> 0750`，由 root 写入、服务只读。
- systemd 单元仍写入 `/etc/systemd/system`，可执行软链仍在 `/usr/local/bin`，二者属于系统标准位置，不受上述规范约束。

## 目录约定

```
<plugin-name>/
├── manifest.yaml        # 唯一入口
├── schema/params.json   # 参数 Schema（含 x-ui 渲染提示）
├── steps/*.yaml         # 按阶段拆分的步骤
├── templates/*.tmpl     # 配置模板（text/template + sprig）
├── scripts/*.sh         # 需要下发的脚本
├── files/*.tar.gz       # file 类型安装包（相对路径引用）
├── icons/               # 图标（可选）
├── checksums.txt        # 全部文件摘要
└── README.md
```

### 安装包目录（files/）

当 `software.source.type: file` 时，安装包统一放在插件根目录的 `files/` 下：

- `manifest.yaml` 的 `source.file` 写相对插件根目录的路径，如 `files/redis-5.0.14.tar.gz`；
- 步骤中 `upload.src` 使用同一路径；
- `source.sha256` 必须是该文件的实际摘要，替换文件后需同步更新；
- 改动后重新生成 `checksums.txt`，否则开启 trust 的环境会判定为 untrusted。

以真实示例（redis）为例：

```yaml
software:
  - version: "5.0.14"
    source:
      type: file
      file: "files/redis-5.0.14.tar.gz"
      sha256: "dbc7a3530c1ad7e20e6768e9db4974448b6de7bbd4ebfe1d06d28ef5060203c7"
    install:
      type: tarball
      stripComponents: 1
      build: {enabled: false}
```

## 新增一个中间件插件的步骤

1. **复制最接近的示例**（推荐 `redis`）：

   ```bash
   cp -r examples/plugins/redis examples/plugins/kafka
   ```

2. **改元信息**：`metadata.name`、`version`、`displayName`、`category`；`software` 换成目标版本与官方 URL/SHA256。

3. **定义拓扑**：明确节点数范围、角色（`dedicated` 与 `colocated`）、端口。高可用拓扑通常需要 `alsoRuns` 绑定共置角色（哨兵、Router、Keepalived）。

4. **补充参数**：`schema/params.json` 中每个字段必须有 `title`；密码类标 `x-ui.secret: true`；拓扑相关字段用 `x-ui.visibleWhen` 控制显隐。

5. **编写 7 个阶段**：
   - `precheck`：OS/架构/资源/端口/依赖/sudo，全部 `alwaysRun: true`
   - `baseline`：复用内置模块（hosts/selinux/swap/ulimit/sysctl/firewalld/chrony/thp/users）
   - `install`：分发 + 解包 + 用户目录
   - `configure`：模板渲染，**模板首行写 `# managed-by: mwdeploy`** 作为幂等标记
   - `start`：systemd 启动 + 端口等待
   - `cluster`：集群组建（仅多节点拓扑）
   - `verify`：端口/进程/命令/一致性校验

6. **写健康检查**：至少包含进程存活与业务级探活；集群拓扑补充成员数校验。

7. **本地校验并生成摘要**：

   ```bash
   mwdeploy plugin validate ./examples/plugins/kafka

   # 在插件根目录生成摘要
   cd examples/plugins/kafka
   find . -type f ! -name 'checksums.txt' ! -name 'checksums.txt.sig' -print0 \
     | sort -z | xargs -0 sha256sum > checksums.txt
   ```

8. **在干净主机验证**：首次部署成功 → 重复部署全部 `already_done` → 中断后续跑成功。

## 关于 checksums.txt

本目录下各插件的 `checksums.txt` 由仓库脚本生成，用于校验插件包完整性：

```bash
# 在插件根目录执行
find . -type f ! -name 'checksums.txt' ! -name 'checksums.txt.sig' -print0 \
  | sort -z | xargs -0 sha256sum > checksums.txt
```

修改任何插件文件后必须重新生成，否则平台在 `trust.enabled=true` 时会拒绝加载（开发模式可通过 `plugins.trust.enabled=false` 放宽）。

## 调试建议

- **不要直接在生产主机上首次试跑**：先用 1 台可重装的测试机跑 `standalone`，确认 `precheck` 与 `baseline` 无副作用。
- **观察 `check` 是否生效**：第二次部署时应大量出现 `skipped(already_done)`，若全部重新执行说明 `check` 写得不对。
- **模板先本地渲染**：`mwdeploy plugin render ./kafka --topology cluster --params params.yaml` 可离线预览产物，避免反复 SSH。
- **保留 `fail2ban` 类日志**：插件里所有 `command` 都会进审计，便于复盘"到底执行了什么"。
