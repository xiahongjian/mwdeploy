# 分段调用平台 API，便于手工排查（容器使用固定 IP，见 up.ps1）
# 用法：
#   ./test/docker/api.ps1 login
#   ./test/docker/api.ps1 hosts
#   ./test/docker/api.ps1 deploy -Plugin minio     # 委托 run.ps1 -Only <plugin>
#   ./test/docker/api.ps1 status -TaskId 3
#   ./test/docker/api.ps1 logs -TaskId 3 -Lines 40
#   ./test/docker/api.ps1 all
param(
    [Parameter(Mandatory = $true)][string]$Action,
    [string]$Plugin,
    [int]$TaskId,
    [int]$Lines = 40,
    [string]$Addr = ':18141'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root
$base = "http://127.0.0.1$Addr/api/v1"
$work = 'test/docker/work'
New-Item -ItemType Directory -Force $work | Out-Null

function Get-Headers {
    if (-not (Test-Path "$work/token.txt")) { throw '请先执行 login' }
    @{ Authorization = 'Bearer ' + ((Get-Content "$work/token.txt" -Raw).Trim()) }
}

switch ($Action) {
    'login' {
        $r = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
            -Body '{"username":"admin","password":"admin12345"}'
        $r.token | Set-Content "$work/token.txt" -NoNewline
        Write-Output 'login ok'
    }
    'hosts' {
        $h = Get-Headers
        $creds = Invoke-RestMethod -Uri "$base/credentials" -Headers $h
        $cred = @($creds.items) | Where-Object { $_.name -eq 'docker-root' } | Select-Object -First 1
        if (-not $cred) {
            $cred = Invoke-RestMethod -Method Post -Uri "$base/credentials" -Headers $h -ContentType 'application/json' `
                -Body '{"name":"docker-root","type":"password","username":"root","secret":"mwdeploy123"}'
        }
        $existing = @((Invoke-RestMethod -Uri "$base/hosts?pageSize=200" -Headers $h).items)
        $targets = @()
        for ($i = 1; $i -le 4; $i++) { $targets += @{ name = "mw-target-$i"; ip = "172.31.0.$((10 + $i))" } }
        for ($i = 1; $i -le 3; $i++) { $targets += @{ name = "mw-rhel-$i"; ip = "172.31.0.$((20 + $i))" } }
        foreach ($t in $targets) {
            docker inspect $t.name *> $null
            if ($LASTEXITCODE -ne 0) { continue }
            $found = $existing | Where-Object { $_.name -eq $t.name } | Select-Object -First 1
            if ($found) { Write-Output "$($t.name) reused id=$($found.id) ip=$($t.ip)"; continue }
            $body = @{
                name = $t.name; ip = $t.ip; sshPort = 22; sshUser = 'root'
                credentialId = $cred.id; sudoMode = 'nopasswd'; knownHostsPolicy = 'tofu'
            } | ConvertTo-Json -Compress
            $rec = Invoke-RestMethod -Method Post -Uri "$base/hosts" -Headers $h -ContentType 'application/json' -Body $body
            Invoke-RestMethod -Method Post -Uri "$base/hosts/$($rec.id)/probe" -Headers $h | Out-Null
            Write-Output "$($t.name) created id=$($rec.id) ip=$($t.ip)"
        }
    }
    'deploy' {
        if (-not $Plugin) { throw 'deploy 需要 -Plugin <插件名或用例名>' }
        & (Join-Path $root 'test/docker/run.ps1') -Only $Plugin
        exit $LASTEXITCODE
    }
    'status' {
        $h = Get-Headers
        $t = Invoke-RestMethod -Uri "$base/tasks/$TaskId" -Headers $h
        Write-Output ("status={0} phase={1} progress={2} error={3}" -f $t.status, $t.phase, $t.progress, $t.errorMessage)
    }
    'logs' {
        $h = Get-Headers
        $l = Invoke-RestMethod -Uri "$base/tasks/$TaskId/logs?limit=$Lines" -Headers $h
        $l.items | ForEach-Object { "$($_.ts) $($_.line)" }
    }
    'all' {
        $h = Get-Headers
        $tasks = Invoke-RestMethod -Uri "$base/tasks?pageSize=20" -Headers $h
        $tasks.items | ForEach-Object { "{0,3} {1,-14} {2,-10} {3,-8} {4}" -f $_.id, $_.pluginName, $_.status, $_.phase, $_.errorMessage }
    }
    default { throw "未知动作: $Action" }
}
