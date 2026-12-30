param(
    [ValidateSet('all', 'port-conflict', 'network', 'disk-full', 'interrupted')]
    [string]$Scenario = 'all',
    [switch]$Reuse,
    [string]$ApiAddr = '127.0.0.1:18141'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root
$base = "http://$ApiAddr/api/v1"
$resultFile = 'test/drill/last-drill-result.txt'
$script:headers = $null
$script:results = @()

function Invoke-Api {
    param([string]$Method, [string]$Path, $Body = $null, [int]$TimeoutSec = 60)
    $p = @{
        Method     = $Method
        Uri        = "$base$Path"
        Headers    = $script:headers
        TimeoutSec = $TimeoutSec
    }
    if ($null -ne $Body) {
        $p.ContentType = 'application/json'
        $p.Body = ($Body | ConvertTo-Json -Depth 10 -Compress)
    }
    return Invoke-RestMethod @p
}

function Wait-Task {
    param([uint64]$TaskId, [int]$TimeoutSec = 180)
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    $task = $null
    while ((Get-Date) -lt $deadline) {
        Start-Sleep -Milliseconds 400
        $task = Invoke-Api GET "/tasks/$TaskId"
        if ($task.status -notin @('pending', 'running', 'canceling')) { break }
    }
    return $task
}

function Test-Snapshot {
    param([uint64]$TaskId)
    $detail = Invoke-Api GET "/tasks/$TaskId"
    $snap = $detail.contextSnapshot
    if ($null -eq $snap) { return $false }
    $total = @($snap.backups).Count + @($snap.createdDirs).Count + @($snap.renderedFiles).Count + @($snap.startedServices).Count
    return $total -gt 0
}

# 清理目标机残留（上一次部署的服务、目录、挂载、端口占用），恢复 sshd
function Reset-Target {
    param([int]$HostIndex)
    $n = "mw-target-$HostIndex"
    docker exec $n sh -c 'systemctl stop redis redis-server >/dev/null 2>&1 || true; pkill -x redis-server >/dev/null 2>&1 || true; umount /opt/redis >/dev/null 2>&1 || true; pkill -f "http[.]server" >/dev/null 2>&1 || true; mkdir -p /opt/redis; systemctl start ssh >/dev/null 2>&1 || true; true' *> $null
    # 等待 6379 端口真正释放
    for ($i = 0; $i -lt 20; $i++) {
        $busy = docker exec $n sh -c 'ss -ltn | grep -q ":6379 " && echo busy' 2>$null
        if ($busy -ne 'busy') { break }
        Start-Sleep -Milliseconds 200
    }
}

function New-DisposableCluster {
    param([string]$Name, [int]$HostId)
    $payload = @{
        name = $Name; pluginName = 'redis'; pluginVersion = '1.0.0'
        topology = 'standalone'; softwareVersion = ''; hostIds = @([uint64]$HostId)
        params = @{ password = 'Red#2026' }
    } | ConvertTo-Json -Depth 8 -Compress
    $created = Invoke-RestMethod -Method Post -Uri "$base/clusters" -Headers $script:headers -ContentType 'application/json' -Body $payload
    $cid = [uint64]$created.cluster.cluster.id
    $t = Invoke-Api POST "/clusters/$cid/tasks" @{ type = 'deploy' }
    return @{ ClusterID = $cid; TaskID = [uint64]$t.taskId }
}

function Assert-Recovery {
    param([uint64]$ClusterID, [uint64]$FailedTaskID, [string]$Name, [string]$ExpectPhase,
          [scriptblock]$Recover, [switch]$RequireSnapshot)
    $failed = Wait-Task -TaskId $FailedTaskID
    $phaseOk = ($failed.status -eq 'failed') -and ($failed.phase -eq $ExpectPhase)
    if (-not $phaseOk) {
        throw "[$Name] 未能在 $ExpectPhase 阶段失败：status=$($failed.status) phase=$($failed.phase) err=$($failed.errorMessage)"
    }
    $snap = if (Test-Snapshot -TaskId $FailedTaskID) { 'ok' } else { 'empty' }
    if ($RequireSnapshot -and $snap -ne 'ok') {
        throw "[$Name] 失败任务缺少 contextSnapshot"
    }
    # 先恢复故障环境，再触发续跑
    & $Recover
    $t = Invoke-Api POST "/tasks/$FailedTaskID/retry" @{}
    $retry = Wait-Task -TaskId ([uint64]$t.taskId)
    if ($retry.status -ne 'succeeded') {
        throw "[$Name] 恢复后续跑失败：status=$($retry.status) phase=$($retry.phase) err=$($retry.errorMessage)"
    }
    $detail = Invoke-Api GET "/clusters/$ClusterID"
    if ($null -eq $detail.health -or $detail.health.status -ne 'passed') {
        throw "[$Name] 恢复后健康快照未通过"
    }
    $script:results += [pscustomobject]@{
        scenario = $Name; failedPhase = $failed.phase; snapshot = $snap
        retryTask = $t.taskId; status = 'succeeded'; health = $detail.health.status
    }
    Write-Output "[$Name] PASS 失败阶段=$($failed.phase) 快照=$snap 续跑任务#$($t.taskId) 健康=$($detail.health.status)"
}

function Run-PortConflict {
    Reset-Target -HostIndex 1
    docker exec -d mw-target-1 python3 -m http.server 6379 --bind 0.0.0.0
    Start-Sleep -Milliseconds 800
    try {
        $c = New-DisposableCluster -Name 'drill-port-conflict' -HostId 1
        Assert-Recovery -ClusterID $c.ClusterID -FailedTaskID $c.TaskID -Name 'port-conflict' -ExpectPhase 'precheck' `
            -Recover { Reset-Target -HostIndex 1 }
    } finally {
        Reset-Target -HostIndex 1
    }
}

function Run-Network {
    Reset-Target -HostIndex 2
    docker exec mw-target-2 sh -c 'systemctl stop ssh'
    try {
        $c = New-DisposableCluster -Name 'drill-network' -HostId 2
        Assert-Recovery -ClusterID $c.ClusterID -FailedTaskID $c.TaskID -Name 'network' -ExpectPhase 'precheck' `
            -Recover { docker exec mw-target-2 sh -c 'systemctl start ssh' *> $null }
    } finally {
        Reset-Target -HostIndex 2
    }
}

function Run-DiskFull {
    Reset-Target -HostIndex 3
    docker exec mw-target-3 sh -c 'mkdir -p /opt/redis && mount -t tmpfs -o size=1m tmpfs /opt/redis'
    try {
        $c = New-DisposableCluster -Name 'drill-disk-full' -HostId 3
        Assert-Recovery -ClusterID $c.ClusterID -FailedTaskID $c.TaskID -Name 'disk-full' -ExpectPhase 'install' `
            -Recover { Reset-Target -HostIndex 3 }
    } finally {
        Reset-Target -HostIndex 3
    }
}

# 模拟平台进程被 kill 后重启（up.ps1 以 exec 方式启动二进制，故需重建进程而非重启容器）
function Restart-PlatformProcess {
    docker exec mw-platform sh -c 'pkill -x mwdeploy 2>/dev/null || true' *> $null
    $envPrefix = 'MWDEPLOY_EXECUTOR_MODE=ssh MWDEPLOY_ADMIN_PASSWORD=admin12345 MWDEPLOY_DATABASE_DSN=/tmp/app.db MWDEPLOY_PLUGINS_DIR=/opt/mwdeploy/plugins'
    docker exec -d mw-platform sh -c "cd /opt/mwdeploy && $envPrefix ./mwdeploy --addr :8080 --plugins-dir /opt/mwdeploy/plugins >> /tmp/mwdeploy.log 2>&1"
    $deadline = (Get-Date).AddSeconds(30)
    while ((Get-Date) -lt $deadline) {
        try {
            $h = Invoke-RestMethod -Uri "http://$ApiAddr/healthz" -TimeoutSec 2
            if ($h.status -eq 'ok') { return }
        } catch { }
        Start-Sleep -Milliseconds 400
    }
    throw '平台进程重启后未就绪'
}

function Run-Interrupted {
    Reset-Target -HostIndex 1
    $c = New-DisposableCluster -Name 'drill-interrupted' -HostId 1
    Start-Sleep -Milliseconds 1000
    Restart-PlatformProcess
    $t = Invoke-Api GET "/tasks/$($c.TaskID)"
    if ($t.status -ne 'failed' -or $t.errorCode -ne 'interrupted') {
        throw "[interrupted] 期望 failed(interrupted)，实际 $($t.status)/$($t.errorCode)"
    }
    $retry = Invoke-Api POST "/tasks/$($c.TaskID)/retry" @{}
    $ok = Wait-Task -TaskId ([uint64]$retry.taskId)
    if ($ok.status -ne 'succeeded') {
        throw "[interrupted] 续跑失败：$($ok.status) $($ok.errorMessage)"
    }
    $detail = Invoke-Api GET "/clusters/$($c.ClusterID)"
    $script:results += [pscustomobject]@{
        scenario = 'interrupted'; failedPhase = $t.phase; snapshot = '-'
        retryTask = $retry.taskId; status = 'succeeded'; health = $detail.health.status
    }
    Write-Output "[interrupted] PASS 中断=$($t.errorCode) 续跑任务#$($retry.taskId) 健康=$($detail.health.status)"
    Reset-Target -HostIndex 1
}

# ---- 主流程 ----
if (-not $Reuse) {
    Write-Output '==> 启动演练环境'
    & (Join-Path $root 'test/docker/up.ps1') -Nodes 3 -SkipBuild -SkipImage
}

$login = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
    -Body '{"username":"admin","password":"admin12345"}' -TimeoutSec 10
$script:headers = @{ Authorization = "Bearer $($login.token)" }
$cred = @((Invoke-Api GET '/credentials').items) | Where-Object { $_.name -eq 'drill-cred' } | Select-Object -First 1
if (-not $cred) {
    $cred = Invoke-Api POST '/credentials' @{ name = 'drill-cred'; type = 'password'; username = 'root'; secret = 'mwdeploy123' }
}
$existing = @((Invoke-Api GET '/hosts?pageSize=200').items)
for ($i = 1; $i -le 3; $i++) {
    $name = "drill-h$i"
    $found = $existing | Where-Object { $_.name -eq $name } | Select-Object -First 1
    if (-not $found) {
        $rec = Invoke-Api POST '/hosts' @{
            name = $name; ip = "172.31.0.$((10 + $i))"; sshPort = 22; sshUser = 'root'
            credentialId = $cred.id; sudoMode = 'nopasswd'; knownHostsPolicy = 'tofu'
        }
        Invoke-Api POST "/hosts/$($rec.id)/probe" | Out-Null
    }
}

$scenarios = @{
    'port-conflict' = ${function:Run-PortConflict}
    'network'       = ${function:Run-Network}
    'disk-full'     = ${function:Run-DiskFull}
    'interrupted'   = ${function:Run-Interrupted}
}

$selected = if ($Scenario -eq 'all') { @('port-conflict', 'network', 'disk-full', 'interrupted') } else { @($Scenario) }
foreach ($s in $selected) {
    try {
        & $scenarios[$s]
    } catch {
        $script:results += [pscustomobject]@{
            scenario = $s; failedPhase = '-'; snapshot = '-'
            retryTask = '-'; status = "FAILED: $($_.Exception.Message)"; health = '-'
        }
        Write-Output "[$s] FAILED $($_.Exception.Message)"
    } finally {
        $clusters = @((Invoke-Api GET '/clusters?pageSize=200').items)
        foreach ($c in ($clusters | Where-Object { $_.name -like 'drill-*' })) {
            try { Invoke-Api DELETE "/clusters/$($c.id)" | Out-Null } catch { }
        }
    }
}

Write-Output '=== 演练汇总 ==='
$script:results | Format-Table -AutoSize | Out-String | Write-Output
$script:results | Format-Table -AutoSize | Out-String | Set-Content -Path $resultFile -Encoding utf8
$failed = @($script:results | Where-Object { $_.status -ne 'succeeded' })
Write-Output "结果文件: $resultFile"
if ($failed.Count -gt 0) { exit 1 }
Write-Output '全部故障演练通过'
