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
    docker run -d --name $name --privileged --cgroupns=host `
        -p "${port}:22" -v /sys/fs/cgroup:/sys/fs/cgroup:ro $Image | Out-Null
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
