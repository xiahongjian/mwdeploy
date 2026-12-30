param(
    [string]$ApiAddr = '127.0.0.1:18141',
    [string]$ClusterName = 'test-minio',
    [int]$TimeoutSec = 600
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root

$base = "http://$ApiAddr/api/v1"
$script:headers = $null

function Invoke-Api {
    param([string]$Method, [string]$Path, $Body = $null)
    $p = @{ Method = $Method; Uri = "$base$Path"; Headers = $script:headers; TimeoutSec = 60 }
    if ($null -ne $Body) {
        $p.ContentType = 'application/json'
        $p.Body = ($Body | ConvertTo-Json -Depth 10 -Compress)
    }
    return Invoke-RestMethod @p
}

function Wait-Task {
    param([uint64]$TaskId, [int]$TimeoutSec)
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    $task = $null
    while ((Get-Date) -lt $deadline) {
        Start-Sleep -Seconds 2
        $task = Invoke-Api GET "/tasks/$TaskId"
        if ($task.status -notin @('pending', 'running', 'canceling')) { break }
    }
    return $task
}

$login = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
    -Body '{"username":"admin","password":"admin12345"}' -TimeoutSec 10
$script:headers = @{ Authorization = "Bearer $($login.token)" }

$clusters = @((Invoke-Api GET '/clusters?pageSize=200').items)
$mini = $clusters | Where-Object { $_.name -eq $ClusterName } | Select-Object -First 1
if (-not $mini) { throw "未找到实例 $ClusterName，请先执行 ./test/docker/run.ps1 -Only minio" }
$cid = [uint64]$mini.id

$detail = Invoke-Api GET "/clusters/$cid"
$ipToContainer = @{}
for ($i = 1; $i -le 4; $i++) { $ipToContainer["172.31.0.$((10 + $i))"] = "mw-target-$i" }
for ($i = 1; $i -le 3; $i++) { $ipToContainer["172.31.0.$((20 + $i))"] = "mw-rhel-$i" }

$node = @($detail.nodes)[0]
$hostIp = $node.host.ip
$container = $ipToContainer[$hostIp]
if (-not $container) { throw "无法根据主机 IP $hostIp 定位目标容器" }
Write-Output "实例 $ClusterName 节点 0 主机=$hostIp 容器=$container"

$unitPath = '/etc/systemd/system/minio.service'

# 先修改一个非敏感参数，保证 minio.env 内容变化，强制部署时 render-env 会重新渲染并生成备份
$curParams = $detail.params
$curParams | Add-Member -NotePropertyName rootUser -NotePropertyValue 'minioadmin2' -Force
Invoke-Api PATCH "/clusters/$cid" @{ params = $curParams } | Out-Null

# 1)  sabotage：把 systemd unit 文件替换为“非空同名目录”，使 configure 阶段 render-service 替换失败
docker exec $container sh -c "rm -rf $unitPath && mkdir -p $unitPath && touch $unitPath/blocker"
if ($LASTEXITCODE -ne 0) { throw '制造失败条件失败' }

try {
    $t = Invoke-Api POST "/clusters/$cid/tasks" @{ type = 'deploy'; force = $true }
    $failedTask = Wait-Task -TaskId ([uint64]$t.taskId) -TimeoutSec $TimeoutSec
    $taskId = [uint64]$t.taskId
    Write-Output "强制部署任务 #$taskId 状态: $($failedTask.status) phase=$($failedTask.phase) err=$($failedTask.errorCode): $($failedTask.errorMessage)"

    if ($failedTask.status -ne 'failed') { throw "期望强制部署失败，实际 $($failedTask.status)" }
    if ($failedTask.phase -ne 'configure') { throw "期望失败在 configure 阶段，实际 $($failedTask.phase)" }

    $taskDetail = Invoke-Api GET "/tasks/$taskId"
    $snap = $taskDetail.contextSnapshot
    if ($null -eq $snap) { throw '失败任务缺少 contextSnapshot' }
    $backups = @($snap.backups)
    $files = @($snap.renderedFiles)
    $dirs = @($snap.createdDirs)
    Write-Output "contextSnapshot: backups=$($backups.Count) renderedFiles=$($files.Count) createdDirs=$($dirs.Count) services=$(@($snap.startedServices).Count)"
    if ($backups.Count -eq 0) { throw 'contextSnapshot 缺少 backups' }
    if ($files.Count -eq 0) { throw 'contextSnapshot 缺少 renderedFiles' }
    if ($dirs.Count -eq 0) { throw 'contextSnapshot 缺少 createdDirs' }

    $envBackup = @($backups | Where-Object { $_.backup -like '*minio.env.bak.*' }).Count
    $envFile = @($files | Where-Object { $_.path -like '*minio.env' -and $_.sha256.Length -eq 64 }).Count
    if ($envBackup -eq 0) { throw 'contextSnapshot.backups 未包含 minio.env 备份' }
    if ($envFile -eq 0) { throw 'contextSnapshot.renderedFiles 未包含 minio.env 及摘要' }

    $diag = Invoke-Api GET "/tasks/$taskId/diagnostics"
    if ($null -eq $diag.contextSnapshot) { throw 'diagnostics 缺少 contextSnapshot' }
    Write-Output '失败快照断言通过'

    # 2) 恢复目标机并强制部署成功
    docker exec $container sh -c "rm -rf $unitPath"
    if ($LASTEXITCODE -ne 0) { throw '恢复 systemd unit 路径失败' }
    $t2 = Invoke-Api POST "/clusters/$cid/tasks" @{ type = 'deploy'; force = $true }
    $okTask = Wait-Task -TaskId ([uint64]$t2.taskId) -TimeoutSec $TimeoutSec
    if ($okTask.status -ne 'succeeded') {
        $logs = @((Invoke-Api GET "/tasks/$($t2.taskId)/logs?limit=100").items) | Select-Object -Last 20 | ForEach-Object { $_.line }
        $logs | ForEach-Object { Write-Output "  $_" }
        throw "恢复后强制部署失败: $($okTask.status) $($okTask.errorMessage)"
    }
    $after = Invoke-Api GET "/clusters/$cid"
    if ($after.cluster.status -ne 'running') { throw "实例状态应为 running，实际 $($after.cluster.status)" }
    if ($null -eq $after.health -or $after.health.status -ne 'passed') { throw '恢复后健康快照应为 passed' }
    Write-Output "恢复后强制部署任务 #$($t2.taskId) 成功，实例状态 $($after.cluster.status)，健康快照 $($after.health.status)"
    Write-Output '失败快照负向验证全部通过'
} catch {
    # 尽量恢复现场，便于后续重跑
    docker exec $container sh -c "rm -rf $unitPath" *> $null
    throw
}
