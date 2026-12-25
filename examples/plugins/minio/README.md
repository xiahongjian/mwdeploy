# MinIO 插件

安装 MinIO 对象存储（S3 兼容）与 `mc` 管理客户端，单机部署，由 systemd 托管。

- 服务端：`RELEASE.2025-05-24T17-08-30Z`（`files/minio`）
- 客户端：`RELEASE.2025-05-21T01-59-54Z`（`files/mc`）

## 前置条件

- 目标机为 x86_64，内存 ≥ 1GB、根分区可用空间 ≥ 5GB
- 运行用户由 `serviceUser` 指定（默认 `minio`），不存在时自动创建
- 需要放行 S3 API 端口（默认 9000）与控制台端口（默认 9001）

## 参数

### 基础配置

- `serviceUser`：运行服务的用户，默认 `minio`
- `installDir`：安装目录，默认 `/opt/minio`，存放 `minio` 与 `mc`，并在 `/usr/local/bin` 建立软链
- `dataDir`：对象数据目录，默认 `/var/opt/minio/data`
- `configDir`：配置目录，默认 `/etc/opt/minio`，存放 `minio.env` 与 `certs/`
- `rootUser`：管理员账号（`MINIO_ROOT_USER`），默认 `minioadmin`
- `rootPassword`：管理员密码（`MINIO_ROOT_PASSWORD`），必填，至少 8 位

### 网络与端口

- `apiPort`：S3 API 端口，默认 `9000`（`--address`）
- `consolePort`：Web 控制台端口，默认 `9001`（`--console-address`）

## 拓扑

| 拓扑 | 节点数 | 说明 |
| --- | --- | --- |
| `standalone` | 1 | 单节点 MinIO，同时提供 S3 API 与控制台 |

## 端口

| 名称 | 端口 | 用途 |
| --- | --- | --- |
| `api` | 9000 | S3 API 与健康检查端点（`/minio/health/live`、`/minio/health/ready`） |
| `console` | 9001 | Web 控制台 |

## 目录

- 安装：`/opt/minio/minio`、`/opt/minio/mc`
- 命令软链：`/usr/local/bin/minio`、`/usr/local/bin/mc`
- 配置：`/etc/opt/minio/minio.env`（`0640 root:minio`）、`/etc/opt/minio/certs/`
- 数据：`/var/opt/minio/data`
- systemd：`/etc/systemd/system/minio.service`

## 说明

- 参数按原启停脚本对齐（数据目录、账号密码、9000/9001 端口），
  服务由 `minio.service` 以 `minio` 用户在前台运行，日志进入 journald。
- 凭据通过 `minio.env` 注入（systemd `EnvironmentFile`），不写入命令行，避免出现在进程列表。
- 首次部署后可在控制台或 `mc alias set` 修改管理员凭据；平台不保留明文密码。
- 健康检查调用 `http://127.0.0.1:9000/minio/health/ready`，返回 200 视为就绪。
