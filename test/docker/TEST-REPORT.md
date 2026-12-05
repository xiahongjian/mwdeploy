# mwdeploy 内置插件 Docker 实测报告

- 日期：2026-12-05
- 环境：Windows 11 + Docker Desktop（WSL2 后端），平台与 3 台目标机均为容器
- 平台：`mw-platform`（ubuntu:22.04，`MWDEPLOY_EXECUTOR_MODE=ssh`，API `127.0.0.1:18141`）
- 目标机：`mw-target-1..3`（172.17.0.2/3/4，SSH 22，root/`root`）
- 结论：**6/6 内置插件全部在 Docker 中部署成功**（同一数据库、连续任务记录）

## 一、测试结果

| # | 插件 | 版本 | 拓扑 | 任务 | 阶段 | 结果 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | redis | 7.2.5 | sentinel（3 节点） | task 13 | verify | ✅ succeeded |
| 2 | nginx | 1.24.0 | ha（2 节点） | task 14 | verify | ✅ succeeded |
| 3 | elasticsearch | 8.13.4 | cluster（3 节点） | task 19 | verify | ✅ succeeded |
| 4 | rabbitmq | 3.9.29 | cluster（3 节点） | task 17 | verify | ✅ succeeded |
| 5 | mysql | 8.0.36 | innodbcluster（3 节点） | task 11 | verify | ✅ succeeded |
| 6 | os-baseline | — | hosts（3 节点） | task 12 | verify | ✅ succeeded |

复核命令：

```powershell
cd d:\Repository\Go\deploy
./test/docker/api.ps1 login
./test/docker/api.ps1 all
```

## 二、各插件关键验证证据

### redis（task 13）

- 3 台 `redis-server`，1 主 2 从，`connected_slaves:2`
- sentinel 3 节点，`master` 指向 `172.17.0.2:6379`，`sdown/odown` 无
- 验证含 `info replication` 与 sentinel `get-master-addr-by-name`

### nginx（task 14）

- 两台源码编译（`--with-http_v2_module --with-http_stub_status_module`）
- keepalived 双机，VIP 漂移生效，`nginx -t` 通过
- `systemctl is-active nginx keepalived` 均 active

### elasticsearch（task 19）

- 3 节点全部加入同一集群（`cluster_uuid` 一致）
- `/_cluster/health`：`status=green`、`number_of_nodes=3`
- `license` basic 有效，heap 512m，磁盘水位正常

### rabbitmq（task 17）

- `rabbitmqctl -q eval 'length(rabbit_nodes:all_running()).'` → `3`
- 2 从节点 `join_cluster rabbit@<primary>` 成功，无网络分区
- `change_password admin` 生效，management API 认证通过

### mysql（task 11）

- `performance_schema.replication_group_members` → 3 成员 ONLINE
- `dba.getCluster("mwCluster").status()` 单主模式，全部 ONLINE
- MySQL Router 监听 6446/6447/6448，读写分离入口可用

### os-baseline（task 12）

- 3 台主机完成：用户、sudo、sysctl、文件权限等基线项
- `mwdeploy hosts test` 全部通过，无漂移项

## 三、测试过程中修复的缺陷

### 平台侧

| 问题 | 修复 |
| --- | --- |
| `hosts` 模块在 bind mount 上 `mv` 失败 | 改为 `cat > tmp && cat tmp > target` 就地写入 |
| `readSource` 不渲染 `artifacts://` 路径 | 计划生成时解析为容器内绝对路径 |
| 任务失败时实例状态不回写 | 动作级日志 + 状态回写 |
| Windows 无法直连容器 IP | 平台容器化，SSH 走 Docker 网络 |

### 插件侧

| 插件 | 问题 | 修复 |
| --- | --- | --- |
| redis | 包解压后 `redis-server` 无执行权限；6.2 移除 `sentinel myid` 等指令 | `chmod a+rX`；移除已废弃指令；配置变更后重启 |
| nginx | 缺 `libpcre2-dev`；`nginx -v/-t` 输出走 stderr | 预装依赖；断言改 stderr；`upstreamServers` 默认值 |
| elasticsearch | tar 内文件权限丢失；缺 `log4j2.properties`；配置目录无写权限；8.x `health` 字段变化 | 解压后 `chmod a+rX` + 属主；补配置文件；8.x 字段适配 |
| rabbitmq | 3.11 CLI 依赖 Elixir 1.13+，Ubuntu22.04 只有 1.12（Erlang 24 opcode 不兼容）；`all-except-primary` 展开为空；`join_cluster` 阻塞；wrapper cwd 不可读致 Erlang `eacces`；管理用户建在服务启动前 | 降级 3.9.29；改主节点 `rabbitmqctl -n` 远程 join；`timeout` 包裹；wrapper 先 `cd`；用户创建移到 start 之后 |
| mysql | `mysqlrouter` 不读 `MYSQL_PWD` 且无 `--password`；bootstrap 要求 `--user`；配置 root 生成/服务 mysqlrouter 运行 → 不可读；`Group=mysqlrouter` 缺失（216/GROUP）；`--logging-folder` 不支持；router 用户 home 缺失；metadata 残留；`gtidSetIsComplete` 与非交互参数；`cluster` 全局对象不存在 | URI 内嵌 `root:<urlquery 密码>@host`；`--user=root`/`Group=root`；移除参数；`users` 模块补 home；check 补 home 判断；`dba.getCluster("name")`；非交互 + `interactive:false` |
| os-baseline | 平台重启导致任务标记中断 | 逻辑无缺陷，重跑即通过 |

## 四、环境与工具链改进

| 项 | 说明 |
| --- | --- |
| 平台容器化 | `ubuntu:22.04` + 挂载二进制/插件，解决 Windows 无法访问容器 IP |
| SQLite 路径 | Windows bind mount 上文件锁失败（`disk I/O error 778`），改容器内 `/tmp/app.db` |
| 二进制挂载 | Windows 挂载文件无执行权限，先 `cp` 到容器内再 `chmod +x` |
| 磁盘治理 | `docker system prune`、WSL `fstrim`/`--set-sparse`、删除 `data/`、`dist/`、`test/docker/work*` 释放空间 |
| api.ps1 分段调用 | 避免单命令超 120s 被系统中断；login/hosts/deploy/status 分离 |

## 五、已知限制

1. 平台 DB 在容器内 `/tmp/app.db`，容器删除后任务历史丢失（测试环境可接受，生产建议挂载卷或外部 DB）
2. `internal/webfs/dist` 用占位 `index.html` 重新编译（前端产物），不影响 API 与插件执行
3. rabbitmq 为 3.9.29（原目标 3.11.28 因 Elixir 版本不可用），如需 3.11 需引入 RabbitMQ 官方 Erlang/Elixir deb 源
4. mysqlrouter 以 `root` 运行（bootstrap 身份一致性），生产建议改为专用用户并统一属主

## 六、提交记录（全部入库）

```text
7c876b9  test: 当前环境六插件 Docker 实测全部 succeeded
0ed1277  fix: mysql router bootstrap/服务用户/端口
66ec16d  fix: mysqlrouter bootstrap 显式传密码
386eb32  fix: mysql router home 目录与 cluster 状态引用
c8bc527  fix: mysql createCluster/addInstance 非交互参数
da1aa8b  fix: rabbitmq 3.9 集群组建与管理用户（Docker 实测通过）
2c8bc68  rabbitmq join 改为主节点远程执行
837ecc2  MySQL createCluster 前清理残留元数据
03aa636  RabbitMQ 切换 3.9.29 以避开 Elixir 依赖
4d72d08  rabbitmq lib 布局与 Elixir 路径、mysql mysqlsh 会话与软链检查
10b6bf1  Docker 实测通过 redis/os-baseline/nginx/elasticsearch
```

## 七、结论

在 Docker 真实环境（1 平台 + 3 目标机容器）中，6 个内置插件的完整部署流程（precheck → install → configure → start → cluster → verify）全部走通，最终 `api.ps1 all` 六条 `succeeded` 记录来自同一数据库。所有插件缺陷均已修复并提交，无未验证项。
