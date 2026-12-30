# mwdeploy 内置插件 Docker 实测报告

- 日期：2026-12-30
- 环境：Windows 11 + Docker Desktop 28.1.1（WSL2 后端，cgroup v2），平台与目标机均为容器
- 平台：`mw-platform`（ubuntu:22.04，`MWDEPLOY_EXECUTOR_MODE=ssh`，API `127.0.0.1:18141`）
- 目标机：`mw-target-1..4`（Ubuntu 22.04，172.31.0.11-14，root/`mwdeploy123`）
- 结论：**14/14 个插件在 Docker 中端到端部署成功并产出 passed 健康快照；M3 失败现场快照与 verify 刷新健康快照验证通过**

## 一、测试结果

| 用例 | 插件 | 拓扑/节点 | 结果 | 健康快照 | 步骤数 | 备注 |
| --- | --- | --- | --- | --- | --- | --- |
| openjdk | openjdk | standalone / 4 | ✅ succeeded | passed(4/4) | 48 | 为 Java 插件提供 JDK 11 |
| os-baseline | os-baseline | hosts / 3 | ✅ succeeded | -（无 manifest.health） | 45 | 容器内 selinux/firewalld/swap 为 not_applicable |
| redis-sentinel | redis | sentinel / 3 | ✅ succeeded | passed(8/8) | 91 | 修复哨兵命令误带 `-a` |
| nginx-ha | nginx | ha / 2 | ✅ succeeded | passed(3/3) | 52 | VIP 127.0.0.100，keepalived 预装 |
| mysql-innodbcluster | mysql | innodbcluster / 3 | ✅ succeeded | passed(6/6) | 97 | 8.0.42 + artifacts(shell 8.0.36 + router 8.0.42) |
| mysql-standalone | mysql | standalone / 1 | ✅ succeeded | passed(1/2) | 29 | target-4，作为 nacos/xxl-job 外部 MySQL |
| elasticsearch-cluster | elasticsearch | cluster / 3 | ✅ succeeded | passed(6/6) | 90 | 修复 Java 11 GC 参数 + 启动顺序 |
| rabbitmq-cluster | rabbitmq | cluster / 3 | ✅ succeeded | passed(6/6) | 91 | Ubuntu 22.04 + Erlang 27.3.4.11 deb；3 节点入群、管理接口与延迟消息插件均通过 |
| nacos-cluster | nacos | cluster / 3 | ✅ succeeded | passed(3/3) | 88 | 修复建表重复执行、rolling 前置步骤、成员接口 |
| xxl-job-cluster | xxl-job | cluster / 2 | ✅ succeeded | passed(2/2) | 53 | 外部 MySQL + JDK 11 |
| logstash | logstash | standalone / 1 | ✅ succeeded | passed(1/1) | 24 | JDK 11，指向 ES 节点 |
| grafana | grafana | standalone / 1 | ✅ succeeded | passed(1/1) | 19 | |
| prometheus | prometheus | standalone / 1 | ✅ succeeded | passed(1/1) | 21 | |
| node-exporter | node-exporter | standalone / 2 | ✅ succeeded | passed(2/2) | 38 | |
| minio | minio | standalone / 1 | ✅ succeeded | passed(1/1) | 22 | |
| minio-verify-refresh | minio | verify 任务 | ✅ succeeded | passed | - | 再次 verify 后 `health.taskId` 刷新 |
| 失败快照负向验证 | minio | force deploy | ✅ 符合预期 | - | - | 制造 configure 失败：`contextSnapshot` 含 backups=1 / renderedFiles=1 / createdDirs=5；恢复后重新强制部署成功且实例回到 running，health=passed |

## 二、验证过程中发现并修复的问题

### 插件侧（均已同步 `checksums.txt` 并通过 `plugin validate`）

| 插件 | 问题 | 修复 |
| --- | --- | --- |
| redis | 哨兵未配置 `requirepass`，但 cluster/verify/health 中哨兵命令带 `-a password`，Redis 6.2 报 `AUTH failed ... called without any password configured`，哨兵仲裁步骤永久等待 | 移除 sentinel 端口命令的 `-a`/`--no-auth-warning`（`manifest.yaml`、`steps/cluster-sentinel.yaml`、`steps/verify.yaml`） |
| elasticsearch | `jvm.options` 对 ES 6.8 固定写 Java 8 GC 参数（`PrintGCDateStamps` 等），JDK 11 下 JVM 直接退出 | 6.8.12 按 Java 版本加前缀：`8:` 使用旧 GC 日志参数、`11:` 使用 `-Xlog:gc*` |
| elasticsearch | 3 节点集群 `minimum_master_nodes=2` 但 `start` 阶段 `order: rolling` 且单节点 verify 等 `_cluster/health`=green/yellow，首节点无法选主导致滚动死锁 | `start` 默认改为并行启动，verify 仅校验进程存活；集群状态交由 cluster/verify 阶段校验 |
| nacos | cluster 拓扑所有节点均为 primary 角色，`init-schema` 使用 `targets: primary` 导致 3 节点并发建库，报 `ERROR 1007 database exists` | 改为 `targets: first`，由首节点执行一次 |
| nacos | `start` 阶段默认 `order: rolling`，`reload-systemd` 步骤被健康闸门提前执行，Nacos 尚未启动即判定就绪失败 | `reload-systemd` 单独声明 `order: parallel`，仅 `start-nacos` 走滚动与健康闸门 |
| nacos | cluster 成员检查调用已移除的 `/nacos/v1/ns/operator/servers`（Nacos 2.3 返回 501） | 改用 `/nacos/v1/core/cluster/nodes` 统计 `"state":"UP"` 数量 |
| rabbitmq | 仅支持 RHEL/CentOS 7（el7 Erlang RPM），EL7 systemd 219 在 WSL2 cgroup v2 下无法初始化 | `manifest.yaml` 增加 debian/22.04；`install.yaml` 按 `facts.os.family` 分支，Ubuntu 安装官方仓库 17 个 Erlang 27.3.4.11 deb（`files/erlang-27.3.4.11-1.ubuntu22.04-debs.tar.gz`，`dpkg -i`）；RHEL7 保留 RPM 路径 |
| rabbitmq | `baseline-os` 中 `chown rabbitmq:rabbitmq` 早于服务用户创建，全新主机报 `invalid user` | 在 baseline 先执行 `users` 模块创建 rabbitmq 用户与目录 |
| rabbitmq | `join-cluster` 使用 `targets: primary` 命中全部 broker（3 节点并发互相 join），且对已停止节点执行 `reset` 导致 `schema_integrity_check_failed` | 改为 `targets: first`，由首节点远程操作；移除 `reset`，按 `cluster_status` 判断是否已入群，直接 `stop_app → join_cluster → start_app` |

### 平台侧

| 问题 | 修复 |
| --- | --- |
| `artifacts://<name>/<version>/<file>` 解析只查扁平路径 `artifacts/<name>/<file>`，与文档/Planner 约定的版本化缓存布局不一致 | `internal/engine/actions.go` `readSource` 优先查版本化路径并保留扁平路径兼容；新增 `internal/engine/artifacts_test.go` |

### 测试环境/脚本侧

- 目标镜像切换中科大源（Ubuntu `http://mirrors.ustc.edu.cn/ubuntu/`、EL7 `centos-vault`），补齐 `mysql-client`、`keepalived`、`openjdk-11-jre-headless`、`libncurses5`/`libtinfo5`；`up.ps1`/`down.ps1`/`run.ps1` 重写为「平台容器 + 目标容器同网络、固定 IP、按矩阵部署并断言健康快照」。
- 本地 `mysql-8.0.36` 安装包为截断文件（34MB，xz 校验失败），验证改用摘要匹配且完整的 `8.0.42`；下载 MySQL Shell 8.0.36 与 MySQL Router 8.0.36/8.0.42 到 `test/docker/work/artifacts/`（不入库）。
- RabbitMQ 的 Ubuntu 22.04 Erlang deb 来自 RabbitMQ 官方 apt 源（17 个 OTP 27.3.4.11 包，约 21MB），打包为 `examples/plugins/rabbitmq/files/erlang-27.3.4.11-1.ubuntu22.04-debs.tar.gz`（不入库，摘要登记在 `checksums.txt`）；Windows 下载时需 `curl --ssl-no-revoke` 并逐个校验 sha256。
- Docker Desktop WSL2 VM 内存约 11GB：ES/Nacos/Logstash/MySQL 集群同时运行会触发内存压力导致 API 60s 超时；建议按批次 `-Only` 验证，批次间停止重型服务释放内存。

## 三、已知限制

1. **EL7 容器（可选，非默认）**：`test/docker/Dockerfile.target.el7` 保留用于 RHEL7 兼容参考，但 CentOS 7 的 systemd 219 仅支持 cgroup v1，在当前 WSL2 cgroup v2 内核下无法初始化（无 D-Bus/sshd）。RabbitMQ 现已在 Ubuntu 22.04（Erlang deb）下完成端到端验证；RHEL7 的 RPM 路径保留在插件中但未在 Docker 中验证。
2. 容器内 `selinux`、`firewalld`、`swap` 等主机级基线模块无法真实生效（预期 `not_applicable`）。
3. MySQL InnoDB Cluster 全部节点停止后再次部署需要人工 `dba.rebootClusterFromCompleteOutage()`，插件未覆盖该恢复路径；负向操作（手工停全部节点）后重跑需清空数据目录重新部署。
4. `test/docker/verify-snapshot.ps1` 的失败注入依赖把 `/etc/systemd/system/minio.service` 替换为非空目录；上传动作的 rename 兼容逻辑会尝试删除目标，只有非空目录才能稳定触发失败。
