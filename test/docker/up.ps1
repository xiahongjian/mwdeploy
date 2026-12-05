param(
    [int]$Nodes = 3,
    [string]$Image = 'mwdeploy-target:22.04',
    [int]$BasePort = 2200,
    [string]$Tag = 'mw-target'
)

$ErrorActionPreference = 'Stop'
docker build -t $Image -f test/docker/Dockerfile.target test/docker
if ($LASTEXITCODE -ne 0) { throw '镜像构建失败' }

for ($i = 1; $i -le $Nodes; $i++) {
    $name = "$Tag-$i"
    $port = $BasePort + $i
    docker rm -f $name 2>$null | Out-Null
    # Docker Desktop 下挂载 /sys/fs/cgroup 反而会让 systemd 以 255 退出，
    # 只保留 --privileged 即可正常启动 systemd 与 sshd。
    docker run -d --name $name --privileged `
        -p "${port}:22" $Image | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "启动 $name 失败" }
    Write-Output "$name -> 127.0.0.1:$port (root / mwdeploy123)"
}

Write-Output '等待 sshd 就绪...'
Start-Sleep -Seconds 8
for ($i = 1; $i -le $Nodes; $i++) {
    $port = $BasePort + $i
    $ok = $false
    for ($try = 0; $try -lt 20; $try++) {
        $test = Test-NetConnection -ComputerName 127.0.0.1 -Port $port -InformationLevel Quiet -WarningAction SilentlyContinue
        if ($test) { $ok = $true; break }
        Start-Sleep -Seconds 2
    }
    Write-Output "port $port ready=$ok"
}

# Erlang：packages.rabbitmq.com 在当前网络不可达，改用 Ubuntu 自带 erlang-nox（24.x），
# 配套 RabbitMQ 3.11.28（官方支持 Erlang 24-25）
Write-Output '安装 Erlang/OTP（容器内执行，供 RabbitMQ 使用）...'
for ($i = 1; $i -le $Nodes; $i++) {
    $name = "$Tag-$i"
    docker exec $name sh -c "apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq erlang-nox > /dev/null 2>&1"
    $ver = docker exec $name erl -noshell -eval 'io:format("~s", [erlang:system_info(otp_release)]), halt().' 2>$null
    Write-Output "$name erlang_otp=$ver"
}

