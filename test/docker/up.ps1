param(
    [int]$Nodes = 4,
    [int]$RhelNodes = 0,
    [string]$UbuntuImage = 'mwdeploy-target:22.04',
    [string]$RhelImage = 'mwdeploy-target:el7',
    [string]$Network = 'mwdeploy-test',
    [string]$Tag = 'mw-target',
    [string]$RhelTag = 'mw-rhel',
    [string]$PlatformName = 'mw-platform',
    [int]$ApiPort = 18141,
    [switch]$SkipBuild,
    [switch]$SkipImage,
    [switch]$SkipRhel
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root

$workDir = Join-Path $root 'test/docker/work'
$artifactsDir = Join-Path $workDir 'artifacts'
New-Item -ItemType Directory -Force $artifactsDir | Out-Null

if (-not $SkipBuild) {
    # 平台二进制使用当前分支代码构建（含 M3 快照/健康检查能力）
    $webIndex = Join-Path $root 'internal/webfs/dist/index.html'
    if (-not (Test-Path $webIndex)) {
        New-Item -ItemType Directory -Force (Split-Path $webIndex -Parent) | Out-Null
        Set-Content -Path $webIndex -Value '<!doctype html><html><body>mwdeploy</body></html>' -Encoding utf8
    }
    Write-Output '==> 构建 Linux 平台二进制 (bin/mwdeploy-linux-amd64)'
    & (Join-Path $root 'build.ps1') -Target linux-amd64 -SkipWeb
    if ($LASTEXITCODE -ne 0) { throw 'Linux 平台二进制构建失败' }
}
$binary = Join-Path $root 'bin/mwdeploy-linux-amd64'
if (-not (Test-Path $binary)) { throw "缺少平台二进制: $binary（去掉 -SkipBuild 重新运行）" }

if (-not $SkipImage) {
    Write-Output '==> 构建 Ubuntu 22.04 目标机镜像'
    docker build -t $UbuntuImage -f test/docker/Dockerfile.target test/docker
    if ($LASTEXITCODE -ne 0) { throw 'Ubuntu 目标机镜像构建失败' }

    if (-not $SkipRhel -and $RhelNodes -gt 0 -and (Test-Path 'test/docker/Dockerfile.target.el7')) {
        Write-Output '==> 构建 EL7 目标机镜像（可选，RabbitMQ RHEL7 兼容参考）'
        docker build -t $RhelImage -f test/docker/Dockerfile.target.el7 test/docker
        if ($LASTEXITCODE -ne 0) {
            Write-Warning 'EL7 目标机镜像构建失败，跳过 EL7 目标机'
            $SkipRhel = $true
        }
    }
}

if ($SkipRhel -or $RhelNodes -le 0) { $SkipRhel = $true; $RhelNodes = 0 }

# 固定网段与 IP，保证重建容器后 IP 不变
docker network inspect $Network *> $null
if ($LASTEXITCODE -ne 0) {
    docker network create --driver bridge --subnet 172.31.0.0/16 $Network | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "创建网络 $Network 失败" }
}

# 清理旧容器
$oldNames = @($PlatformName)
for ($i = 1; $i -le [Math]::Max($Nodes, 4); $i++) { $oldNames += "$Tag-$i" }
for ($i = 1; $i -le [Math]::Max($RhelNodes, 3); $i++) { $oldNames += "$RhelTag-$i" }
foreach ($n in $oldNames) { docker rm -f $n *> $null }

function Wait-Sshd([string]$name, [int]$attempts = 60) {
    for ($try = 0; $try -lt $attempts; $try++) {
        docker exec $name sh -c "ss -ltn 2>/dev/null | grep -qE ':22([[:space:]]|$)'" *> $null
        if ($LASTEXITCODE -eq 0) { return $true }
        Start-Sleep -Seconds 2
    }
    return $false
}

Write-Output "==> 启动 $Nodes 台 Ubuntu 目标容器（$Network）"
for ($i = 1; $i -le $Nodes; $i++) {
    $name = "$Tag-$i"
    $ip = "172.31.0.$((10 + $i))"
    docker run -d --name $name --hostname $name --network $Network --ip $ip --privileged $UbuntuImage | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "启动 $name 失败" }
}

if ($RhelNodes -gt 0) {
    Write-Output "==> 启动 $RhelNodes 台 EL7 目标容器（$Network）"
    for ($i = 1; $i -le $RhelNodes; $i++) {
        $name = "$RhelTag-$i"
        $ip = "172.31.0.$((20 + $i))"
        # EL7 systemd 219 不支持 cgroup v2，尝试 host cgroupns + seccomp unconfined
        docker run -d --name $name --hostname $name --network $Network --ip $ip `
            --privileged --cgroupns=host --security-opt seccomp=unconfined $RhelImage | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "启动 $name 失败" }
    }
}

Write-Output '==> 等待目标容器 sshd 就绪...'
$allTargets = @()
for ($i = 1; $i -le $Nodes; $i++) { $allTargets += "$Tag-$i" }
for ($i = 1; $i -le $RhelNodes; $i++) { $allTargets += "$RhelTag-$i" }
foreach ($name in $allTargets) {
    $ok = Wait-Sshd $name
    if (-not $ok) {
        Write-Warning "容器 $name 的 sshd 未在预期时间内就绪，请检查 docker logs $name"
    } else {
        Write-Output "  $name sshd ready"
    }
}

Write-Output "==> 启动平台容器 $PlatformName（API 127.0.0.1:$ApiPort）"
$pluginsMount = (Join-Path $root 'examples/plugins').Replace('\', '/')
$artifactsMount = $artifactsDir.Replace('\', '/')
docker run -d --name $PlatformName --hostname $PlatformName --network $Network --ip 172.31.0.2 `
    --entrypoint sleep `
    -p "127.0.0.1:${ApiPort}:8080" `
    --mount "type=bind,source=$pluginsMount,target=/opt/mwdeploy/plugins,readonly" `
    --mount "type=bind,source=$artifactsMount,target=/opt/mwdeploy/artifacts,readonly" `
    ubuntu:22.04 infinity | Out-Null
if ($LASTEXITCODE -ne 0) { throw '启动平台容器失败' }

docker exec $PlatformName mkdir -p /opt/mwdeploy /tmp
docker cp $binary "${PlatformName}:/opt/mwdeploy/mwdeploy"
docker exec $PlatformName chmod 0755 /opt/mwdeploy/mwdeploy

$envPrefix = "MWDEPLOY_EXECUTOR_MODE=ssh MWDEPLOY_ADMIN_PASSWORD=admin12345 MWDEPLOY_DATABASE_DSN=/tmp/app.db MWDEPLOY_PLUGINS_DIR=/opt/mwdeploy/plugins"
docker exec -d $PlatformName sh -c "cd /opt/mwdeploy && $envPrefix ./mwdeploy --addr :8080 --plugins-dir /opt/mwdeploy/plugins > /tmp/mwdeploy.log 2>&1"

$ready = $false
for ($try = 0; $try -lt 60; $try++) {
    try {
        $h = Invoke-RestMethod -Uri "http://127.0.0.1:$ApiPort/healthz" -TimeoutSec 2
        if ($h.status -eq 'ok') { $ready = $true; break }
    } catch { }
    Start-Sleep -Milliseconds 500
}
if (-not $ready) {
    $log = docker exec $PlatformName sh -c 'cat /tmp/mwdeploy.log 2>/dev/null'
    Write-Output $log
    throw '平台容器未就绪，见 $PlatformName:/tmp/mwdeploy.log'
}

Write-Output '==> 容器就绪'
for ($i = 1; $i -le $Nodes; $i++) { Write-Output "  $Tag-$i  -> 172.31.0.$((10 + $i)) (root / mwdeploy123)" }
for ($i = 1; $i -le $RhelNodes; $i++) { Write-Output "  $RhelTag-$i  -> 172.31.0.$((20 + $i)) (root / mwdeploy123)" }
Write-Output "  平台 API -> http://127.0.0.1:$ApiPort (admin / admin12345)"
