# 故障演练脚本（Docker 容器环境）

在真实 SSH 执行器下注入故障，验证平台的「前置校验拦截 → 失败现场快照 → 环境恢复后续跑」闭环。
覆盖 `docs/06-roadmap-risk.md` 中 M4 验收要求的断网、端口占用、磁盘满三类失败注入，以及中途 kill 任务后的续跑能力。

## 前置条件

1. Docker Desktop 已启动；`test/docker/Dockerfile.target` 镜像已构建。
2. 目标机镜像具备 `python3`、`ss`、`mount`（默认 Ubuntu 22.04 目标镜像已包含）。
3. 允许脚本访问 Docker 与平台 API。

## 用法

```powershell
# 一键跑完全部演练（自动起停容器，结果写入 test/drill/last-drill-result.txt）
./test/drill/run-drill.ps1

# 只跑某个场景
./test/drill/run-drill.ps1 -Scenario port-conflict

# 复用已启动的 test/docker 环境，不重新起停容器
./test/drill/run-drill.ps1 -Reuse
```

## 演练场景

| 场景 | 故障注入 | 预期失败 | 恢复动作 | 预期恢复 |
| --- | --- | --- | --- | --- |
| `port-conflict` | 目标机占用 6379 端口（python3 http.server） | `precheck` 失败，提示「端口 6379 已被占用」 | 结束占用进程 | 续跑成功，健康快照 passed |
| `network` | 目标机 `systemctl stop ssh` | `precheck` 失败，提示「连接目标主机失败」 | `systemctl start ssh` | 续跑成功 |
| `disk-full` | 在 `/opt/redis` 挂载 1MB tmpfs | `install` 失败，`No space left on device` | 卸载 tmpfs 并恢复目录 | 续跑成功 |
| `interrupted` | 部署进行中重启平台容器 | 任务被标记 `failed(interrupted)` | 平台重启后自动加载 | 续跑成功 |

每个场景均验证：失败任务停留在预期阶段、恢复后通过 `POST /tasks/:id/retry` 续跑成功、实例 `health.status == passed`。
失败现场快照 `contextSnapshot` 仅在失败前已产生实际变更时写入（如 `disk-full` 在基线创建目录后失败），
前置校验阶段即失败的场景无变更故快照为空；配置阶段失败的快照专项验证见 `test/docker/verify-snapshot.ps1`。

## 安全说明

- 所有故障仅作用于 `test/docker/up.ps1` 启动的临时容器（`mw-target-*` / `mw-platform`），通过 `-Reuse` 复用环境时请确认目标容器为测试容器。
- 脚本在 `finally` 中清理端口占用、恢复 sshd、卸载 tmpfs，避免污染后续场景。
- 演练结束可使用 `./test/docker/down.ps1 -Nodes 3` 清理容器。
