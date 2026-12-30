param(
    [int]$Nodes = 4,
    [int]$RhelNodes = 0,
    [string]$ApiAddr = '127.0.0.1:18141',
    [string[]]$Only = @(),
    [int]$TimeoutSec = 1800
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root

$base = "http://$ApiAddr/api/v1"
$script:headers = $null

function Invoke-Api {
    param([string]$Method, [string]$Path, $Body = $null)
    $p = @{
        Method     = $Method
        Uri        = "$base$Path"
        Headers    = $script:headers
        TimeoutSec = 60
    }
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

# 1) 登录
try {
    $login = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
        -Body '{"username":"admin","password":"admin12345"}' -TimeoutSec 10
} catch {
    throw "无法连接平台 API（$base），请先执行 ./test/docker/up.ps1"
}
$script:headers = @{ Authorization = "Bearer $($login.token)" }

# 2) 凭据
$creds = Invoke-Api GET '/credentials'
$cred = @($creds.items) | Where-Object { $_.name -eq 'docker-root' } | Select-Object -First 1
if (-not $cred) {
    $cred = Invoke-Api POST '/credentials' @{ name = 'docker-root'; type = 'password'; username = 'root'; secret = 'mwdeploy123' }
}

# 3) 主机（Ubuntu 目标机 + 可选 EL7 目标机）
$existingHosts = @((Invoke-Api GET '/hosts?pageSize=200').items)

function Ensure-ContainerHost {
    param([string]$name, [string]$ip)
    $found = $existingHosts | Where-Object { $_.name -eq $name } | Select-Object -First 1
    if ($found) {
        return [pscustomobject]@{ id = [uint64]$found.id; name = $name; ip = $ip }
    }
    $rec = Invoke-Api POST '/hosts' @{
        name = $name; ip = $ip; sshPort = 22; sshUser = 'root'
        credentialId = $cred.id; sudoMode = 'nopasswd'; knownHostsPolicy = 'tofu'
    }
    return [pscustomobject]@{ id = [uint64]$rec.id; name = $name; ip = $ip }
}

$ubuntuHosts = @()
for ($i = 1; $i -le $Nodes; $i++) {
    $name = "mw-target-$i"
    $ip = "172.31.0.$((10 + $i))"
    docker inspect $name *> $null
    if ($LASTEXITCODE -ne 0) { continue }
    $h = Ensure-ContainerHost -name $name -ip $ip
    Invoke-Api POST "/hosts/$($h.id)/probe" | Out-Null
    $ubuntuHosts += $h
}
if ($ubuntuHosts.Count -eq 0) { throw '没有发现 Ubuntu 目标容器，请先执行 ./test/docker/up.ps1' }

$rhelHosts = @()
for ($i = 1; $i -le $RhelNodes; $i++) {
    $name = "mw-rhel-$i"
    $ip = "172.31.0.$((20 + $i))"
    docker inspect $name *> $null
    if ($LASTEXITCODE -ne 0) { continue }
    $h = Ensure-ContainerHost -name $name -ip $ip
    Invoke-Api POST "/hosts/$($h.id)/probe" | Out-Null
    $rhelHosts += $h
}

# 各用例在共享的测试容器上顺序执行，每个插件的 baseline sysctl/ulimit profile 会以
# 相同优先级写入 /var/lib/mwdeploy/baseline，跨插件同键不同值会触发冲突检测。
# 用例之间清理测试容器的 baseline 状态，使每个用例独立校验自身基线。
function Reset-BaselineState {
    foreach ($n in @($ubuntuHosts + $rhelHosts | ForEach-Object { $_.name })) {
        docker exec $n sh -c 'rm -f /var/lib/mwdeploy/baseline/sysctl/*.conf /var/lib/mwdeploy/baseline/ulimit/*.conf' *> $null
    }
}

$mysqlStandaloneIp = $ubuntuHosts[[Math]::Min(3, $ubuntuHosts.Count - 1)].ip
$esIp = $ubuntuHosts[0].ip
$ctx = @{ mysqlIp = $mysqlStandaloneIp; esIp = $esIp }

# 4) 测试矩阵（按依赖顺序）
$cases = @(
    @{ name = 'openjdk'; plugin = 'openjdk'; topology = 'standalone'; group = 'ubuntu'; nodes = $ubuntuHosts.Count
       params = @{ installDir = '/opt/openjdk'; configDir = '/etc/opt/openjdk'; linkCommands = $true } },
    @{ name = 'os-baseline'; plugin = 'os-baseline'; topology = 'hosts'; group = 'ubuntu'; nodes = [Math]::Min(3, $ubuntuHosts.Count); skipHealth = $true
       params = @{ selinuxState = 'permissive'; firewallState = 'keep'; packages = @() } },
    @{ name = 'redis-sentinel'; plugin = 'redis'; topology = 'sentinel'; group = 'ubuntu'; nodes = [Math]::Min(3, $ubuntuHosts.Count)
       params = @{ installDir = '/opt/redis'; password = 'Redis#2026' } },
    @{ name = 'nginx-ha'; plugin = 'nginx'; topology = 'ha'; group = 'ubuntu'; nodes = [Math]::Min(2, $ubuntuHosts.Count)
       params = @{ installDir = '/opt/nginx'; vrrpPassword = 'Vrrp#26'; vip = '127.0.0.100' } },
    # 本地 mysql-8.0.36 安装包已损坏（34MB 截断），使用校验通过的 8.0.42 + 对应版本 router artifacts
    @{ name = 'mysql-innodbcluster'; plugin = 'mysql'; topology = 'innodbcluster'; group = 'ubuntu'; nodes = [Math]::Min(3, $ubuntuHosts.Count); softwareVersion = '8.0.42'
       params = @{ installDir = '/opt/mysql'; rootPassword = 'Mysql#2026Pass' } },
    @{ name = 'mysql-standalone'; plugin = 'mysql'; topology = 'standalone'; group = 'ubuntu'; nodes = 1; hostIndex = [Math]::Min(3, $ubuntuHosts.Count - 1); softwareVersion = '8.0.42'
       params = @{ installDir = '/opt/mysql'; dataDir = '/var/opt/mysql/data'; rootPassword = 'Mysql#2026Pass' } },
    @{ name = 'elasticsearch-cluster'; plugin = 'elasticsearch'; topology = 'cluster'; group = 'ubuntu'; nodes = [Math]::Min(3, $ubuntuHosts.Count)
       params = @{ installDir = '/opt/elasticsearch'; esClusterName = 'docker-es'; heapSize = '512m' } },
    @{ name = 'rabbitmq-cluster'; plugin = 'rabbitmq'; topology = 'cluster'; group = 'ubuntu'; nodes = [Math]::Min(3, $ubuntuHosts.Count)
       params = @{ installDir = '/opt/rabbitmq'; erlangCookie = 'RabbitCookie2026'; adminPassword = 'Rabbit#2026Pass' } },
    @{ name = 'nacos-cluster'; plugin = 'nacos'; topology = 'cluster'; group = 'ubuntu'; nodes = [Math]::Min(3, $ubuntuHosts.Count)
       params = @{ installDir = '/opt/nacos'; javaBin = '/opt/openjdk/bin/java'; mysqlBin = 'mysql'; dbHost = '__MYSQL_IP__'; dbPort = 3306; dbName = 'nacos'; dbUser = 'root'; dbPassword = 'Mysql#2026Pass' } },
    @{ name = 'xxl-job-cluster'; plugin = 'xxl-job'; topology = 'cluster'; group = 'ubuntu'; nodes = [Math]::Min(2, $ubuntuHosts.Count)
       params = @{ installDir = '/opt/xxl-job'; configDir = '/etc/opt/xxl-job'; dataDir = '/var/opt/xxl-job'; logDir = '/var/opt/xxl-job/logs'; javaBin = '/opt/openjdk/bin/java'; mysqlBin = 'mysql'; dbHost = '__MYSQL_IP__'; dbPort = 3306; dbName = 'xxl_job'; dbUser = 'root'; dbPassword = 'Mysql#2026Pass' } },
    @{ name = 'logstash'; plugin = 'logstash'; topology = 'standalone'; group = 'ubuntu'; nodes = 1
       params = @{ installDir = '/opt/logstash'; dataDir = '/var/opt/logstash/data'; configDir = '/etc/opt/logstash'; esHosts = 'http://__ES_IP__:9200'; javaHome = '/usr/lib/jvm/java-11-openjdk-amd64'; heapSize = '512m' } },
    @{ name = 'grafana'; plugin = 'grafana'; topology = 'standalone'; group = 'ubuntu'; nodes = 1
       params = @{ installDir = '/opt/grafana'; dataDir = '/var/opt/grafana'; configDir = '/etc/opt/grafana'; adminPassword = 'Grafana#2026Pass' } },
    @{ name = 'prometheus'; plugin = 'prometheus'; topology = 'standalone'; group = 'ubuntu'; nodes = 1
       params = @{ installDir = '/opt/prometheus'; dataDir = '/var/opt/prometheus/data'; configDir = '/etc/opt/prometheus' } },
    @{ name = 'node-exporter'; plugin = 'node-exporter'; topology = 'standalone'; group = 'ubuntu'; nodes = [Math]::Min(2, $ubuntuHosts.Count)
       params = @{ installDir = '/opt/node_exporter'; textfileDir = '/var/lib/node_exporter/textfile_collector' } },
    @{ name = 'minio'; plugin = 'minio'; topology = 'standalone'; group = 'ubuntu'; nodes = 1
       params = @{ installDir = '/opt/minio'; dataDir = '/var/opt/minio/data'; configDir = '/etc/opt/minio'; rootUser = 'minioadmin'; rootPassword = 'Minio#2026Pass' } }
)

$results = @()
foreach ($c in $cases) {
    if ($Only.Count -gt 0 -and -not ($Only | Where-Object { $_ -eq $c.plugin -or $_ -eq $c.name })) { continue }
    $clusterName = "test-$($c.name)"

    $pool = if ($c.group -eq 'rhel') { $rhelHosts } else { $ubuntuHosts }
    if ($pool.Count -lt $c.nodes -or $c.nodes -le 0) {
        $results += [pscustomobject]@{ case = $c.name; plugin = $c.plugin; status = 'skipped'; health = '-'; steps = 0; detail = "缺少 $($c.group) 目标容器（需要 $($c.nodes) 台）" }
        Write-Output "[$($c.name)] SKIPPED 缺少 $($c.group) 目标容器"
        continue
    }
    $targets = if ($null -ne $c.hostIndex) { @($pool[$c.hostIndex]) } else { @($pool[0..($c.nodes - 1)]) }
    $hostIds = @($targets | ForEach-Object { [uint64]$_.id })
    Reset-BaselineState

    try {
        $clusters = Invoke-Api GET '/clusters?pageSize=200'
        $dup = @($clusters.items) | Where-Object { $_.name -eq $clusterName } | Select-Object -First 1
        if ($dup) { Invoke-Api DELETE "/clusters/$($dup.id)" | Out-Null }

        $paramsJson = ($c.params | ConvertTo-Json -Depth 10 -Compress)
        $paramsJson = $paramsJson.Replace('__MYSQL_IP__', $ctx.mysqlIp).Replace('__ES_IP__', $ctx.esIp)
        $swVer = if ($c.ContainsKey('softwareVersion')) { $c.softwareVersion } else { '' }
        $payload = '{"name":"' + $clusterName + '","pluginName":"' + $c.plugin + '","pluginVersion":"1.0.0","topology":"' + $c.topology +
            '","softwareVersion":"' + $swVer + '","hostIds":' + (ConvertTo-Json -InputObject $hostIds -Compress) + ',"params":' + $paramsJson + '}'
        $created = Invoke-RestMethod -Method Post -Uri "$base/clusters" -Headers $script:headers -ContentType 'application/json' -Body $payload -TimeoutSec 60
        $cid = [uint64]$created.cluster.cluster.id
        $t = Invoke-Api POST "/clusters/$cid/tasks" @{ type = 'deploy' }
        $tid = [uint64]$t.taskId
        $task = Wait-Task -TaskId $tid -TimeoutSec $TimeoutSec
        $steps = @((Invoke-Api GET "/tasks/$tid/steps").items)
        $badSteps = @($steps | Where-Object { $_.status -notin @('succeeded', 'skipped') })
        $healthSteps = @($steps | Where-Object { $_.stepId -like 'health-*' }).Count

        $healthInfo = '-'
        $healthOk = $true
        $detailText = ''
        if ($task.status -eq 'succeeded') {
            if ($badSteps.Count -gt 0) {
                $healthOk = $false
                $detailText = "存在异常步骤: " + (($badSteps | ForEach-Object { "$($_.stepId)=$($_.status)" }) -join ', ')
            } elseif (-not $c.skipHealth) {
                $detail = Invoke-Api GET "/clusters/$cid"
                if ($null -eq $detail.health) {
                    $healthOk = $false
                    $detailText = '缺少健康快照 health'
                } elseif ($detail.health.status -ne 'passed' -or [int]$detail.health.summary.failed -ne 0 -or @($detail.health.checks).Count -eq 0) {
                    $healthOk = $false
                    $detailText = "健康快照未通过: status=$($detail.health.status) failed=$($detail.health.summary.failed) checks=$(@($detail.health.checks).Count)"
                } elseif ($healthSteps -eq 0) {
                    $healthOk = $false
                    $detailText = 'verify 阶段未执行 health-* 步骤'
                } else {
                    $healthInfo = "passed($($detail.health.summary.passed)/$($detail.health.summary.total))"
                }
            }
        } else {
            $healthOk = $false
            $detailText = "task=$($task.status) phase=$($task.phase) err=$($task.errorCode): $($task.errorMessage)"
        }

        $ok = ($task.status -eq 'succeeded') -and $healthOk
        if (-not $ok) {
            $logs = @((Invoke-Api GET "/tasks/$tid/logs?limit=200").items)
            $tail = $logs | Select-Object -Last 25 | ForEach-Object { $_.line }
            Write-Output "---- [$($c.name)] 失败，任务 #$tid 末尾日志 ----"
            $tail | ForEach-Object { Write-Output "  $_" }
            if ($badSteps.Count -gt 0) {
                Write-Output ('  失败步骤: ' + (($badSteps | ForEach-Object { "$($_.stepId)[$($_.status)] $($_.errorMessage)" }) -join '; '))
            }
            Write-Output '---- end ----'
        }
        $res = [pscustomobject]@{
            case = $c.name; plugin = $c.plugin
            status = $(if ($ok) { 'succeeded' } else { 'failed' })
            health = $healthInfo; steps = $steps.Count; detail = $detailText
        }
        $results += $res
        Write-Output ("[{0}] {1} health={2} steps={3} {4}" -f $c.name, $res.status, $res.health, $res.steps, $res.detail)
    } catch {
        $errText = if ($_.ErrorDetails.Message) { $_.ErrorDetails.Message } else { $_.Exception.Message }
        $results += [pscustomobject]@{ case = $c.name; plugin = $c.plugin; status = 'failed'; health = '-'; steps = 0; detail = $errText }
        Write-Output ("[{0}] FAILED {1}" -f $c.name, $errText)
    }
}

# 5) 额外验证：verify 任务应刷新健康快照
$verifyOk = $true
if (($Only.Count -eq 0 -or ($Only | Where-Object { $_ -eq 'minio' -or $_ -eq 'verify' })) -and @($results | Where-Object { $_.case -eq 'minio' -and $_.status -eq 'succeeded' }).Count -gt 0) {
    try {
        $clusters = Invoke-Api GET '/clusters?pageSize=200'
        $mini = @($clusters.items) | Where-Object { $_.name -eq 'test-minio' } | Select-Object -First 1
        $t2 = Invoke-Api POST "/clusters/$($mini.id)/tasks" @{ type = 'verify' }
        $verifyTask = Wait-Task -TaskId ([uint64]$t2.taskId) -TimeoutSec 300
        $after = (Invoke-Api GET "/clusters/$($mini.id)").health
        $updated = ($null -ne $after) -and ([uint64]$after.taskId -eq [uint64]$t2.taskId)
        if ($verifyTask.status -ne 'succeeded' -or -not $updated -or $after.status -ne 'passed') {
            $verifyOk = $false
            $results += [pscustomobject]@{ case = 'minio-verify-refresh'; plugin = 'minio'; status = 'failed'; health = '-'; steps = 0; detail = "verify task=$($verifyTask.status) healthTaskId=$($after.taskId)" }
            Write-Output "==> [minio-verify-refresh] FAILED verify=$($verifyTask.status) healthTaskId=$($after.taskId)"
        } else {
            $results += [pscustomobject]@{ case = 'minio-verify-refresh'; plugin = 'minio'; status = 'succeeded'; health = 'passed'; steps = 0; detail = "health.taskId=$($after.taskId)" }
            Write-Output "==> [minio-verify-refresh] succeeded health.taskId=$($after.taskId)"
        }
    } catch {
        $verifyOk = $false
        Write-Output "==> [minio-verify-refresh] FAILED $($_.Exception.Message)"
    }
}

Write-Output '=== 汇总 ==='
$results | Format-Table -AutoSize | Out-String | Write-Output
$failed = @($results | Where-Object { $_.status -ne 'succeeded' -and $_.status -ne 'skipped' })
if ($failed.Count -gt 0 -or -not $verifyOk) {
    Write-Output "失败用例: $($failed.Count)"
    exit 1
}
Write-Output '全部用例通过'
