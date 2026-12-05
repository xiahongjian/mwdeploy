param(
    [int]$Nodes = 3,
    [string]$Addr = ':18140',
    [int]$BasePort = 2200,
    [string]$Root = 'test/docker/work',
    [string[]]$Only = @()
)

$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force $Root | Out-Null
# 首次运行使用干净数据库；单插件重跑时复用已有主机与实例
if ($Only.Count -eq 0) {
    Remove-Item "$Root/app.db*" -Force -ErrorAction SilentlyContinue
}

$env:MWDEPLOY_ADMIN_PASSWORD = 'admin12345'
$env:MWDEPLOY_DATABASE_DSN = "$Root/app.db"
$env:MWDEPLOY_PLUGINS_DIR = 'examples/plugins'
$env:MWDEPLOY_EXECUTOR_MODE = 'ssh'

$exe = Join-Path (Get-Location) 'bin/mwdeploy.exe'
$proc = Start-Process -FilePath $exe -ArgumentList '--addr', $Addr -PassThru `
    -RedirectStandardOutput "$Root/run.log" -RedirectStandardError "$Root/run.err.log"

try {
    $base = "http://127.0.0.1$Addr/api/v1"
    $ready = $false
    for ($i = 0; $i -lt 30; $i++) {
        try { Invoke-RestMethod -Uri "http://127.0.0.1$Addr/healthz" | Out-Null; $ready = $true; break } catch { Start-Sleep -Seconds 1 }
    }
    if (-not $ready) { throw "平台未启动，见 $Root/run.log" }

    $login = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
        -Body '{"username":"admin","password":"admin12345"}'
    $h = @{ Authorization = "Bearer $($login.token)" }
    $cred = Invoke-RestMethod -Method Post -Uri "$base/credentials" -Headers $h -ContentType 'application/json' `
        -Body '{"name":"docker-root","type":"password","username":"root","secret":"mwdeploy123"}'

    $hostIDs = @()
    $existing = Invoke-RestMethod -Uri "$base/hosts?pageSize=200" -Headers $h
    for ($i = 1; $i -le $Nodes; $i++) {
        $port = $BasePort + $i
        $name = "docker-$i"
        $found = $existing.items | Where-Object { $_.name -eq $name } | Select-Object -First 1
        if ($found) {
            $hostIDs += $found.id
            continue
        }
        # 主机表按 IP 唯一（不是 IP:port），用 loopback 别名区分三台容器：
        # Docker 端口映射监听 0.0.0.0，因此 127.0.0.N:port 同样可达
        $ip = "127.0.0.$i"
        $body = @{
            name = $name; ip = $ip; sshPort = $port; sshUser = 'root'
            credentialId = $cred.id; sudoMode = 'nopasswd'; knownHostsPolicy = 'tofu'
        } | ConvertTo-Json -Compress
        $rec = Invoke-RestMethod -Method Post -Uri "$base/hosts" -Headers $h -ContentType 'application/json' -Body $body
        Invoke-RestMethod -Method Post -Uri "$base/hosts/$($rec.id)/probe" -Headers $h | Out-Null
        $hostIDs += $rec.id
    }

    $cases = @(
        @{ plugin = 'redis'; topology = 'sentinel'; nodes = 3; params = @{ installDir = '/opt/redis'; password = 'Redis#2026' } },
        @{ plugin = 'os-baseline'; topology = 'hosts'; nodes = 3; params = @{ selinuxState = 'permissive'; firewallState = 'keep'; packages = @() } },
        @{ plugin = 'nginx'; topology = 'ha'; nodes = 2; params = @{ installDir = '/opt/nginx'; vrrpPassword = 'Vrrp#26'; vip = '127.0.0.100' } },
        # innodbcluster 需要 mysql-shell 与 mysql-router，均已放入 files/
        @{ plugin = 'mysql'; topology = 'innodbcluster'; nodes = 3; params = @{ installDir = '/opt/mysql'; rootPassword = 'Mysql#2026Pass' } },
        @{ plugin = 'rabbitmq'; topology = 'cluster'; nodes = 3; params = @{ installDir = '/opt/rabbitmq'; erlangCookie = 'RabbitCookie2026'; adminPassword = 'Rabbit#2026Pass' } },
        @{ plugin = 'elasticsearch'; topology = 'cluster'; nodes = 3; params = @{ installDir = '/opt/elasticsearch'; esClusterName = 'docker-es'; heapSize = '1g' } }
    )

    $results = @()
    foreach ($c in $cases) {
        if ($Only.Count -gt 0 -and $Only -notcontains $c.plugin) { continue }
        $ids = @($hostIDs[0..($c.nodes - 1)])
        $clusterName = "test-$($c.plugin)"
        $existingCluster = Invoke-RestMethod -Uri "$base/clusters?pageSize=200" -Headers $h
        $dup = $existingCluster.items | Where-Object { $_.name -eq $clusterName } | Select-Object -First 1
        if ($dup) {
            Write-Output "[$($c.plugin)] 删除旧实例 $clusterName"
            Invoke-RestMethod -Method Delete -Uri "$base/clusters/$($dup.id)" -Headers $h | Out-Null
        }
        $payload = @{
            name = $clusterName; pluginName = $c.plugin; pluginVersion = '1.0.0'
            topology = $c.topology; softwareVersion = ''; hostIds = $ids; params = $c.params
        } | ConvertTo-Json -Compress -Depth 6
        try {
            $created = Invoke-RestMethod -Method Post -Uri "$base/clusters" -Headers $h -ContentType 'application/json' -Body $payload
            $cid = $created.cluster.cluster.id
            $t = Invoke-RestMethod -Method Post -Uri "$base/clusters/$cid/tasks" -Headers $h -ContentType 'application/json' -Body '{"type":"deploy"}'
            $tid = $t.taskId
            $info = $null
            for ($i = 0; $i -lt 900; $i++) {
                Start-Sleep -Seconds 2
                $info = Invoke-RestMethod -Uri "$base/tasks/$tid" -Headers $h
                if ($info.status -notin @('pending', 'running', 'canceling')) { break }
            }
            $results += [pscustomobject]@{ plugin = $c.plugin; status = $info.status; phase = $info.phase; error = $info.errorMessage }
        } catch {
            $results += [pscustomobject]@{ plugin = $c.plugin; status = 'create_failed'; phase = ''; error = $_.ErrorDetails.Message }
        }
        Write-Output ("[{0}] {1} {2}" -f $c.plugin, $results[-1].status, $results[-1].error)
    }

    Write-Output '=== 汇总 ==='
    $results | Format-Table -AutoSize | Out-String | Write-Output
} finally {
    Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
}
