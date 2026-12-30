# Docker 端到端测试

用 Docker 容器模拟真实目标机，对内置插件执行真实 SSH 部署，验证「前置校验 → 基线 → 上传/解压 → 配置 → 启动 → 集群组建 → 健康校验」全链路。

## 架构

```
Windows 宿主机 ──HTTP 127.0.0.1:18141──► mw-platform 容器（Ubuntu 22.04 + mwdeploy Linux 二进制）
                                              │  Docker 网络 mwdeploy-test（172.31.0.0/16）
                    mw-target-1..4（Ubuntu 22.04）
                    172.31.0.11..14  systemd+sshd
```

- 平台与目标容器在同一用户自定义网络：平台用容器 IP 直连 SSH，目标节点之间也能用容器 IP 互访（多节点集群必需）。
- 平台容器只读挂载 `examples/plugins` → `/opt/mwdeploy/plugins`、`test/docker/work/artifacts` → `/opt/mwdeploy/artifacts`；平台二进制通过 `docker cp` 复制进容器并 `chmod +x`（规避 Windows 挂载无执行位），SQLite 放容器内 `/tmp/app.db`（规避 bind mount 文件锁）。
- 目标机镜像使用**中科大镜像源** `http://mirrors.ustc.edu.cn/ubuntu/`；另有可选 `Dockerfile.target.el7`（`centos-vault`，EL7 systemd 219 与 WSL2 cgroup v2 不兼容，仅作 RHEL7 参考）。

## 前置条件

1. Docker Desktop 已启动（`docker version` 能返回 Server 版本）。
2. 允许终端/脚本访问 Docker（沙箱环境下需在「设置 → 安全中心」关闭沙箱）。
3. 插件安装包已放入 `examples/plugins/*/files/`；MySQL 集群所需的 `mysql-shell`/`mysql-router` 由 `prepare-artifacts.ps1` 下载到 `test/docker/work/artifacts/`（不入库）。

## 步骤

```powershell
# 1) 校验安装包并准备 MySQL Shell / Router artifacts
./test/docker/prepare-artifacts.ps1

# 2) 构建 Linux 平台二进制、目标镜像，启动 1 平台 + 4 Ubuntu 目标机 + 3 EL7 目标机
./test/docker/up.ps1 -Nodes 4

# 3) 快速冒烟（openjdk 提供 Java，minio 验证模板/健康快照）
./test/docker/run.ps1 -Only openjdk,minio

# 4) 全量验证（16 个用例覆盖 14 个插件，按依赖顺序执行）
./test/docker/run.ps1

# 5) 失败现场快照负向验证（依赖已部署的 test-minio）
./test/docker/verify-snapshot.ps1

# 6) 清理容器与网络（-Images 同时清理目标镜像）
./test/docker/down.ps1 -Nodes 4
```

说明：

- `run.ps1` 在用例之间清理共享目标容器的 `/var/lib/mwdeploy/baseline/{sysctl,ulimit}` profile 状态，避免不同插件在相同优先级下对同一内核参数给出不同值而触发基线冲突；真实部署中不同中间件应使用不同主机或由 `os-baseline` 显式统一参数。
- `run.ps1` 会为每个用例创建实例并等待部署结束，随后断言：任务 `succeeded`、全部步骤 `succeeded/skipped`、实例详情 `health` 快照非空且 `status=passed`、`summary.failed=0`、`checks>0`（`os-baseline` 无 `manifest.health` 跳过），并检查 verify 阶段确实执行了 `health-*` 步骤。失败时打印末尾日志与失败步骤。
- `minio` 用例通过后还会触发一次 `verify` 任务，断言健康快照的 `taskId` 被刷新。
- 内存提示：Docker Desktop 虚拟机内存有限（本机 11GB）时，多个 JVM 插件（Elasticsearch、Nacos、Logstash、MySQL Cluster）同时运行可能拖慢/阻塞平台。按批次用 `-Only` 分段验证，批次间可 `docker exec mw-target-X systemctl stop <svc>` 释放内存。

## 覆盖矩阵

| 用例 | 插件 | 拓扑/节点 | 版本 | 备注 |
| --- | --- | --- | --- | --- |
| openjdk | openjdk | standalone 4 台 | 11.0.33.1 | 为 Java 插件提供 `/opt/openjdk/bin/java` |
| os-baseline | os-baseline | hosts 3 台 | — | 容器内 selinux/firewalld/swap 为 `not_applicable` |
| redis-sentinel | redis | sentinel 3 台 | 6.2.6 | 源码编译；哨兵命令不带 `-a`（哨兵未设密码） |
| nginx-ha | nginx | ha 2 台（VIP 127.0.0.100） | 1.24.0 | 源码编译；keepalived 已预装进镜像 |
| mysql-innodbcluster | mysql | innodbcluster 3 台 | 8.0.42 | 本地 8.0.36 包已截断；artifacts: shell 8.0.36 + router 8.0.42 |
| mysql-standalone | mysql | standalone 1 台（target-4） | 8.0.42 | 作为 nacos/xxl-job 的外部 MySQL |
| elasticsearch-cluster | elasticsearch | cluster 3 台 | 6.8.12 | 系统 JDK 11；heap 512m；各节点并行启动 |
| rabbitmq-cluster | rabbitmq | cluster 3 台 | 4.2.9 | Erlang 27.3.4.11 deb 归档（Ubuntu 22.04 源） |
| nacos-cluster | nacos | cluster 3 台 | 2.3.0 | 外部 MySQL（standalone 节点）；JDK 11 |
| xxl-job-cluster | xxl-job | cluster 2 台 | 2.4.0 | 外部 MySQL；首个节点初始化库表 |
| logstash | logstash | standalone 1 台 | 6.8.12 | 系统 JDK 11，指向 ES 节点 |
| grafana | grafana | standalone 1 台 | 12.4.17 | |
| prometheus | prometheus | standalone 1 台 | 3.13.5 | |
| node-exporter | node-exporter | standalone 2 台 | 1.13.1 | |
| minio | minio | standalone 1 台 | RELEASE.2025-05-24T17-08-30Z | 含 verify 刷新健康快照验证 |

## 已知限制

- 镜像基于 Ubuntu 22.04：`selinux`、`firewalld`、`swap` 模块在容器内多为 `not_applicable`，只能验证「不报错」，无法验证真实生效。
- `systemd` 依赖容器以 `--privileged` 运行（Ubuntu 镜像镜像内已启用 sshd）。
- **EL7 / RabbitMQ**：RabbitMQ 插件 precheck 强制 RHEL/CentOS 7 且使用 el7 Erlang RPM。EL7 的 systemd 219 不支持 cgroup v2，在当前 Docker Desktop（WSL2，cgroup v2 统一层级）中容器 PID 1 无法初始化（无 D-Bus、sshd 不会启动），即使 `--privileged --cgroupns=host --security-opt seccomp=unconfined` 也不行。若需在 Docker 验证 RabbitMQ，需要扩展插件支持 RHEL 8/9 并替换 el8/el9 Erlang RPM 后使用 Rocky/Alma 8/9 目标镜像。
- 本地 `mysql-8.0.36` 安装包为 34MB 截断文件（manifest 仍记录原 sha256），验证使用完整且摘要匹配的 `8.0.42` 版本。
- MySQL 集群完整停止后再部署需要人工 `dba.rebootClusterFromCompleteOutage()`（插件未覆盖该恢复路径），验证脚本在全新数据目录上部署。
