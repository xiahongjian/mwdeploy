# Docker 端到端测试

用容器模拟真实目标机，逐个部署内置插件，验证「上传 → 解压 → 配置 → 启动 → 校验」全链路。

## 前置条件

1. Docker Desktop 已启动（`docker version` 能返回 Server 版本）
2. 允许本目录脚本访问 Docker（沙箱环境下会被拒绝，需在「设置 → 安全中心」关闭沙箱）

## 步骤

最省事的方式（一条命令跑完并把结果写到文件）：

```powershell
./test/docker/run-all.ps1
# 结果：test/docker/last-result.txt（末尾有 === 汇总 === 表格）
```

分步执行：

```powershell
# 1. 构建目标机镜像并启动 3 台容器（127.0.0.1:2201-2203，root/mwdeploy123）
./test/docker/up.ps1 -Nodes 3

# 2. 准备安装包摘要（首次或替换安装包后执行）
./test/docker/prepare-artifacts.ps1

# 3. 启动平台并逐个插件部署，输出结果表
./test/docker/run.ps1 -Nodes 3

# 4. 清理容器
./test/docker/down.ps1 -Nodes 3
```

## 覆盖范围

| 插件 | 拓扑 | 安装包 | 备注 |
| --- | --- | --- | --- |
| redis | sentinel (3 节点) | `files/redis-5.0.14.tar.gz`（未压缩 tar，解压步骤已兼容） | 无需外网 |
| os-baseline | hosts (3 节点) | 无（纯配置） | `packages` 默认留空，避免依赖外网 |
| nginx | ha (2 节点) | `files/nginx-1.24.0.tar.gz` | 源码编译，镜像需 gcc/pcre/zlib/openssl 开发包 |
| mysql | innodbcluster (3 节点) | `files/mysql-8.0.36-*.tar.xz` + shell + router | shell 需从归档页手动获取 |
| rabbitmq | cluster (3 节点) | `files/rabbitmq-server-generic-unix-3.13.3.tar.xz` | 需 Erlang/OTP 26+（镜像已配 RabbitMQ 官方源） |
| elasticsearch | cluster (3 节点) | `files/elasticsearch-8.13.4-linux-x86_64.tar.gz` | 需 JDK 21（镜像已装） |

## 已知限制

- 镜像基于 Ubuntu 22.04：`selinux`、`firewalld`、`swap` 模块在容器内多为 `not_applicable`，只能验证「不报错」，无法验证真实生效。
- `systemd` 依赖容器以 `--privileged` 运行；`up.ps1` 已带该参数。
- MySQL Shell 8.0.36 官方归档地址已失效，`innodbcluster` 拓扑若失败可先改用 `standalone` 验证插件本身。
