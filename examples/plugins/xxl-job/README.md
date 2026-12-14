# XXL-JOB Admin 插件

安装 XXL-JOB Admin 2.4.0，支持单机与多节点集群，连接外部 MySQL 存储调度元数据，默认监听 18080。

## 前置条件

- 目标机已安装 Java，且 `javaBin` 指向正确的 `java` 可执行文件；可先部署 `openjdk` 插件
- 目标机已安装 `mysql` 客户端，或设置 `mysqlBin` 为客户端绝对路径
- 数据库账号可从目标机访问 `dbHost:dbPort`
- 开启 `initSchema` 时，数据库账号需要 `CREATE DATABASE`、`CREATE TABLE`、`INSERT` 权限；已有表时自动跳过初始化

## 参数

### 基础配置

- `serviceUser`：运行用户，默认 `xxl-job`
- `installDir`：安装目录，默认 `/opt/xxl-job`
- `configDir`：配置目录，默认 `/etc/opt/xxl-job`
- `dataDir`：数据目录，默认 `/var/opt/xxl-job`
- `logDir`：日志目录，默认 `/var/opt/xxl-job/logs`

### 网络配置

- `webPort`：Web 端口，默认 `18080`
- `contextPath`：应用 Context Path，默认 `/xxl-job-admin`

### 数据库配置

- `mysqlBin`：`mysql` 客户端路径，默认 `mysql`
- `dbHost`：数据库主机，必填
- `dbPort`：数据库端口，默认 `3306`
- `dbName`：数据库名，默认 `xxl_job`
- `dbUser`：数据库用户，必填
- `dbPassword`：数据库密码，必填，标记为 secret
- `dbUrlParams`：JDBC URL 参数，默认 `useUnicode=true&characterEncoding=UTF-8&autoReconnect=true&serverTimezone=Asia/Shanghai`
- `initSchema`：是否自动导入 `tables_xxl_job.sql`，默认 `true`

### 运行时

- `javaBin`：Java 可执行文件路径，默认 `/opt/openjdk/bin/java`
- `jvmOpts`：JVM 参数，默认 `-Xms256m -Xmx512m -Duser.timezone=Asia/Shanghai`
- `accessToken`：调度中心 token，执行器需配置相同值；留空表示不启用
- `logRetentionDays`：日志保留天数，默认 `30`
- `i18n`：语言，支持 `zh_CN`、`zh_TC`、`en`
- `mailHost` / `mailPort` / `mailFrom`：告警邮件 SMTP 与发件人，默认 `127.0.0.1:25`；
  `XxlJobAdminConfig` 强依赖 `JavaMailSender` Bean，必须存在 `spring.mail.host` 才能启动
- `mailUsername` / `mailPassword` / `mailStartTLS`：SMTP 认证信息与 STARTTLS，用户名留空表示不认证

## 拓扑

| 拓扑 | 节点数 | 说明 |
| --- | --- | --- |
| `standalone` | 1 | 单个调度中心 |
| `cluster` | 2–10 | 多个调度中心共享同一 MySQL，无应用层选主；首个节点初始化数据库表 |

多节点模式下所有节点配置相同，可在前置负载均衡后提供统一入口。执行器需要配置为同一个 `accessToken`，任务注册信息通过共享数据库同步。

## 端口

| 名称 | 端口 | 用途 |
| --- | --- | --- |
| `web` | 18080 | 管理界面与 API（每节点） |

## 目录

- 安装：`/opt/xxl-job/xxl-job-admin.jar`
- 配置：`/etc/opt/xxl-job/application.properties`
- 数据：`/var/opt/xxl-job`
- 日志：`/var/opt/xxl-job/logs/xxl-job-admin.log`
- 命令：`/opt/xxl-job/bin/xxl-job-admin`（`/usr/local/bin/xxl-job-admin` 是指向它的软链接）
- systemd：`/etc/systemd/system/xxl-job-admin.service`

## 数据库初始化

`configure` 阶段在**首个节点**查询 `information_schema.tables`：

- 若 `xxl_job_info` 已存在，跳过初始化
- 若不存在，使用 `files/tables_xxl_job.sql` 初始化，并将脚本中的数据库名替换为 `dbName`
- 多节点部署时只初始化一次，其他节点等待初始化完成后再启动

数据库密码通过 `MYSQL_PWD` 环境变量传给 `mysql` 客户端，不出现在命令行参数中。

初始化脚本中的默认管理员为 `admin` / `123456`（来自官方 SQL），首次登录后请立即修改。

## 健康检查

健康检查访问：

```text
http://127.0.0.1:18080/xxl-job-admin/
```

返回 200 即视为健康。

## 说明

- 安装包不入库：JAR 文件需通过 `examples/plugins/download-packages.ps1` 下载，或手工放到 `files/` 目录。
- `application.properties` 由 `templates/application.properties.tmpl` 渲染，所有数据库连接信息均来自参数。
- 日志路径由 `templates/logback.xml.tmpl` 渲染到 `configDir/logback.xml`，启动命令带 `--logging.config` 覆盖：
  jar 内置的 `logback.xml` 写死 `/var/log/xxl-job/xxl-job-admin.log`，非 root 服务用户无法创建该目录，
  不覆盖会导致启动时报 `Logback configuration error` 并卡在等待端口。日志实际写入 `logDir/xxl-job-admin.log`。
  `baseline` 同时会创建并 chown `/var/log/xxl-job` 作为兜底，即使启动参数未生效也能正常启动。
