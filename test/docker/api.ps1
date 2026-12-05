# 分段调用平台 API，避免单条命令超过 120 秒
# 用法：
#   ./test/docker/api.ps1 login
#   ./test/docker/api.ps1 hosts
#   ./test/docker/api.ps1 deploy -Plugin redis
#   ./test/docker/api.ps1 status -TaskId 3
#   ./test/docker/api.ps1 logs -TaskId 3 -Lines 40
param(
    [Parameter(Mandatory = $true)][string]$Action,
    [string]$Plugin,
    [int]$TaskId,
    [int]$Lines = 40,
    [string]$Addr = ':18141'
)

$ErrorActionPreference = 'Stop'
$base = "http://127.0.0.1$Addr/api/v1"
$work = 'test/docker/work'
New-Item -ItemType Directory -Force $work | Out-Null

function Get-Headers {
    if (-not (Test-Path "$work/token.txt")) { throw '请先执行 login' }
    @{ Authorization = 'Bearer ' + ((Get-Content "$work/token.txt" -Raw).Trim()) }
}

$caseMap = @{
    'redis'         = @{ topology = 'sentinel'; nodes = 3; params = @{ installDir = '/opt/redis'; password = 'Redis#2026' } }
    'os-baseline'   = @{ topology = 'hosts'; nodes = 3; params = @{ selinuxState = 'permissive'; firewallState = 'keep'; packages = @() } }
    'nginx'         = @{ topology = 'ha'; nodes = 2; params = @{ installDir = '/opt/nginx'; vrrpPassword = 'Vrrp#26'; vip = '127.0.0.100' } }
    'mysql'         = @{ topology = 'innodbcluster'; nodes = 3; params = @{ installDir = '/opt/mysql'; rootPassword = 'Mysql#2026Pass' } }
    'rabbitmq'      = @{ topology = 'cluster'; nodes = 3; params = @{ installDir = '/opt/rabbitmq'; erlangCookie = 'RabbitCookie2026'; adminPassword = 'Rabbit#2026Pass' } }
    'elasticsearch' = @{ topology = 'cluster'; nodes = 3; params = @{ installDir = '/opt/elasticsearch'; esClusterName = 'docker-es'; heapSize = '512m' } }
}

switch ($Action) {
    'login' {
        $r = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
            -Body '{"username":"admin","password":"admin12345"}'
        $r.token | Set-Content "$work/token.txt" -NoNewline
        Write-Output "login ok"
    }
    'hosts' {
        $h = Get-Headers
        $creds = Invoke-RestMethod -Uri "$base/credentials" -Headers $h
        $cred = $creds.items | Where-Object { $_.name -eq 'docker-root' } | Select-Object -First 1
        if (-not $cred) {
            $cred = Invoke-RestMethod -Method Post -Uri "$base/credentials" -Headers $h -ContentType 'application/json' `
                -Body '{"name":"docker-root","type":"password","username":"root","secret":"mwdeploy123"}'
        }
        $existing = Invoke-RestMethod -Uri "$base/hosts?pageSize=200" -Headers $h
        foreach ($i in 1..3) {
            $name = "docker-$i"
            $found = $existing.items | Where-Object { $_.name -eq $name } | Select-Object -First 1
            if ($found) { Write-Output "$name reused id=$($found.id)"; continue }
            # 平台运行在容器内与目标机同一 bridge 网络，使用容器 IP:22 直连，
            # 集群节点间也能用该 IP 互访（Windows 宿主无法直连容器 IP）
            $ip = (& docker inspect "mw-target-$i" --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}').Trim()
            $port = 22
            $body = @{
                name = $name; ip = $ip; sshPort = $port; sshUser = 'root'
                credentialId = $cred.id; sudoMode = 'nopasswd'; knownHostsPolicy = 'tofu'
            } | ConvertTo-Json -Compress
            $rec = Invoke-RestMethod -Method Post -Uri "$base/hosts" -Headers $h -ContentType 'application/json' -Body $body
            Invoke-RestMethod -Method Post -Uri "$base/hosts/$($rec.id)/probe" -Headers $h | Out-Null
            Write-Output "$name created id=$($rec.id) ip=$ip port=$port"
        }
    }
    'deploy' {
        if (-not $caseMap.ContainsKey($Plugin)) { throw "未知插件: $Plugin" }
        $c = $caseMap[$Plugin]
        $h = Get-Headers
        $clusters = Invoke-RestMethod -Uri "$base/clusters?pageSize=200" -Headers $h
        $dup = $clusters.items | Where-Object { $_.name -eq "test-$Plugin" } | Select-Object -First 1
        if ($dup) { Invoke-RestMethod -Method Delete -Uri "$base/clusters/$($dup.id)" -Headers $h | Out-Null }
        $hostsResp = Invoke-RestMethod -Uri "$base/hosts?pageSize=200" -Headers $h
        $ids = @($hostsResp.items | Sort-Object name | Select-Object -First $c.nodes | ForEach-Object { $_.id })
        $payload = @{
            name = "test-$Plugin"; pluginName = $Plugin; pluginVersion = '1.0.0'
            topology = $c.topology; softwareVersion = ''; hostIds = $ids; params = $c.params
        } | ConvertTo-Json -Compress -Depth 6
        $created = Invoke-RestMethod -Method Post -Uri "$base/clusters" -Headers $h -ContentType 'application/json' -Body $payload
        $cid = $created.cluster.cluster.id
        $t = Invoke-RestMethod -Method Post -Uri "$base/clusters/$cid/tasks" -Headers $h -ContentType 'application/json' -Body '{"type":"deploy"}'
        Write-Output "cluster=$cid task=$($t.taskId)"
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
