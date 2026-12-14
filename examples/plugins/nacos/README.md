# Nacos 插件

部署 Nacos 2.3.0 服务端，支持单机与多节点集群；配置与命名数据存储在外部 MySQL，`install` 后由 `configure` 阶段自动初始化数据库表。

## 前置条件

- 目标机已安装 Java 8 及以上，且 `javaBin` 指向可用的 `java`；可先部署 `openjdk` 插件
- 目标机已安装 `mysql` 客户端，或把 `mysqlBin` 设置为客户端绝对路径
- MySQL 5.7+ 已部署并可访问（可先使用 `mysql` 插件），账号具备 `CREATE DATABASE`（库不存在时）、`CREATE TABLE`、`INSERT` 权限
- 集群拓扑要求节点间 `8848`、`9848`、`9849`、`7848` 互通，且各节点使用相同的 `authTokenSecretKey`

## 拓扑

| 拓扑 | 节点数 | 说明 |
| --- | --- | --- |
| `standalone` | 1 | 单节点，`-Dnacos.standalone=true` |
| `cluster` | 3–9 | 通过 `conf/cluster.conf` 与 Raft 自动组网 |

## 参数

### 基础配置

- `serviceUser`：运行用户，默认 `nacos`
- `installDir`：安装目录，默认 `/opt/nacos`，仅存放 `bin/`、`target/` 与安装包默认配置
- `nacosHome`：Nacos home，默认 `/var/opt/nacos`；其下 `data/` 为数据目录，`conf`、`logs` 为指向 `configDir`、`logDir` 的软链
- `configDir`：配置目录，默认 `/etc/opt/nacos`
- `logDir`：日志目录，默认 `/var/opt/nacos/log`

### 运行时

- `javaBin`：Java 可执行文件路径，默认 `/opt/openjdk/bin/java`
- `jvmOpts`：JVM 参数，默认 `-Xms512m -Xmx512m -Xmn256m -Duser.timezone=Asia/Shanghai`；集群建议调大到 2g

### 数据库配置

- `mysqlBin`：`mysql` 客户端路径，默认 `mysql`
- `dbHost`：数据库主机，必填
- `dbPort`：数据库端口，默认 `3306`
- `dbName`：数据库名，默认 `nacos`
- `dbUser`：数据库用户，必填
- `dbPassword`：数据库密码，必填，标记为 secret
- `dbUrlParams`：JDBC URL 参数，默认沿用官方示例
- `dbPoolMax` / `dbPoolMinIdle`：HikariCP 最大/最小连接数，默认 `20` / `2`
- `initSchema`：是否自动初始化表，默认 `true`

### 鉴权配置

- `authEnabled`：是否开启鉴权，默认 `false`
- `authTokenSecretKey`：Base64 token 密钥，解码后至少 32 字节；开启鉴权时必填
- `authIdentityKey` / `authIdentityValue`：服务端 identity，开启鉴权时必填，集群各节点保持一致

## 端口

| 名称 | 端口 | 用途 |
| --- | --- | --- |
| `http` | 8848 | 控制台与 OpenAPI |
| `grpcClient` | 9848 | 客户端 gRPC（HTTP 端口 + 1000） |
| `grpcServer` | 9849 | 服务端 gRPC（HTTP 端口 + 1001） |
| `raft` | 7848 | 集群 Raft（HTTP 端口 - 1000） |

单机拓扑同样声明上述端口，仅 `8848`、`9848` 实际监听；Nacos 客户端按 `8848+1000` 推导 gRPC 端口，因此不要单独修改端口。

## 目录

- 安装：`/opt/nacos`（`bin/`、`target/nacos-server.jar`，以及安装包默认 `conf/`）
- 配置：`/etc/opt/nacos`（`application.properties`、`cluster.conf`、`mysql-schema.sql`、`nacos-logback.xml` 等）
- 数据：`/var/opt/nacos/data`（`nacos.home/data`）
- 日志：`/var/opt/nacos/log`（`nacos.home/logs` 软链到此；Tomcat 访问日志在 `log/tomcat`）
- Nacos home：`/var/opt/nacos`，其中 `conf -> /etc/opt/nacos`、`logs -> /var/opt/nacos/log`
- 启动命令：`/usr/local/bin/nacos`（前台运行，由 systemd 托管）
- systemd：`/etc/systemd/system/nacos.service`

> 从旧的 `<installDir>/conf|data|logs` 布局升级时，旧目录不会自动迁移；`nacosHome/data` 为空即可重新注册，如需保留命名数据请先停机迁移。

## 配置文件

`templates/application.properties.tmpl` 以 `files/application.properties` 为参考，保留官方的 context path、数据源、连接池、鉴权、访问日志等关键项：

- `server.port` 使用拓扑端口
- `db.url.0` / `db.user.0` / `db.password.0` 全部来自参数
- `nacos.core.auth.*` 来自鉴权参数
- `nacos.logs.path=<logDir>`：Nacos 2.3 内置 logback（`META-INF/logback/nacos.xml`）默认写 `${user.home}/nacos/logs`，必须显式指定，否则会落到错误目录
- 访问日志写入 `<logDir>/tomcat`

`templates/nacos-launch.tmpl` 替代官方 `bin/startup.sh`：以 `-Dnacos.home=<nacosHome>`、`-Dnacos.logs.path=<logDir>` 前台启动 JAR，配置从 `configDir` 加载，并由 systemd 负责重启与停止。单机拓扑追加 `-Dnacos.standalone=true`。

## 数据库初始化

`configure` 阶段的 `init-schema` 步骤：

1. 查询 `information_schema.tables`，若 `config_info` 已存在则跳过
2. 库不存在时创建 `utf8mb4` / `utf8mb4_bin` 数据库
3. 导入 `install` 阶段同步到 `configDir` 的 `mysql-schema.sql`

数据库密码通过 `MYSQL_PWD` 环境变量传给 `mysql` 客户端，不出现在命令行参数中。Nacos 默认控制台账号为 `nacos` / `nacos`，首次登录后请立即修改。

## 健康检查

```text
GET http://127.0.0.1:8848/nacos/v1/console/health/readiness
```

返回 HTTP 200 即视为就绪（响应体为 `OK`，不同版本大小写不一致，插件按状态码判断）；健康检查与 `start`、`verify` 阶段均使用该接口。

## 已知现象

全新空库启动后，`<logDir>/nacos.log` 每 10 秒出现一次：

```text
ERROR [db-error] master db 127.0.0.1 down.
```

这是 Nacos 2.3.0 的健康检查任务执行 `SELECT * FROM config_info_beta WHERE id = 1` 时，`config_info_beta` 为空表导致 `queryForMap` 抛 `EmptyResultDataAccessException` 造成的**误报**，数据库和 Nacos 实际正常（`readiness` 返回 200，配置读写可用）。官方 issue：alibaba/nacos#12327、#13903、#13193，PR #13603 修复了同类误报。不要通过插入假数据来消除该日志。

## 说明

- 安装包不入库：需通过 `examples/plugins/download-packages.ps1` 下载，或手工放到 `files/nacos-server-2.3.0.gz`
- 安装包官方地址：`https://github.com/alibaba/nacos/releases/download/2.3.0/nacos-server-2.3.0.tar.gz`
- Nacos 2.x 集群依赖 Raft，节点数建议为奇数；首次启动时各节点会自行选举 leader
- 升级或变更 `authTokenSecretKey` 后需滚动重启所有节点
