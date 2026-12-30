# 校验安装包结构与插件的 stripComponents / 期望路径是否匹配
# 不依赖 Docker，直接用 Windows 自带 tar（bsdtar）读取包头
$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root

$targets = @(
    @{ plugin = 'redis';         file = 'redis-6.2.6.tar.gz';                                  strip = 1; expect = 'src/Makefile';        kind = 'gzip' },
    @{ plugin = 'nginx';         file = 'nginx-1.24.0.tar.gz';                                 strip = 1; expect = 'configure';           kind = 'gzip' },
    @{ plugin = 'mysql';         file = 'mysql-8.0.42-linux-glibc2.17-x86_64.tar.xz';          strip = 1; expect = 'bin/mysqld';          kind = 'xz' },
    @{ plugin = 'rabbitmq';      file = 'rabbitmq-server-generic-unix-4.2.9.tar.xz';           strip = 1; expect = 'sbin/rabbitmq-server'; kind = 'xz' },
    @{ plugin = 'elasticsearch'; file = 'elasticsearch-6.8.12.tar.gz';                         strip = 1; expect = 'bin/elasticsearch';    kind = 'gzip' },
    @{ plugin = 'logstash';      file = 'logstash-6.8.12.tar.gz';                              strip = 1; expect = 'bin/logstash';        kind = 'gzip' },
    @{ plugin = 'openjdk';       file = 'microsoft-jdk-11.0.33.1-linux-x64.tar.gz';            strip = 1; expect = 'bin/java';             kind = 'gzip' },
    @{ plugin = 'prometheus';    file = 'prometheus-3.13.5.linux-amd64.tar.gz';                strip = 1; expect = 'prometheus';           kind = 'gzip' },
    @{ plugin = 'node_exporter'; file = 'node_exporter-1.13.1.linux-amd64.tar.gz';             strip = 1; expect = 'node_exporter';        kind = 'gzip' },
    @{ plugin = 'grafana';       file = 'grafana_12.4.17_47432725128_linux_amd64.tar.gz';      strip = 1; expect = 'bin/grafana-server';   kind = 'gzip' },
    @{ plugin = 'nacos';         file = 'nacos-server-2.3.0.gz';                               strip = 1; expect = 'target/nacos-server.jar'; kind = 'gzip' }
)

$fail = 0
foreach ($t in $targets) {
    $path = "examples/plugins/$($t.plugin)/files/$($t.file)"
    if (-not (Test-Path $path)) {
        Write-Output "[$($t.plugin)] MISSING $path"
        $fail++
        continue
    }

    $bytes = [System.IO.File]::ReadAllBytes($path)
    $isGzip = ($bytes[0] -eq 0x1F -and $bytes[1] -eq 0x8B)
    $isXz = ($bytes[0] -eq 0xFD -and $bytes[1] -eq 0x37)
    $actual = if ($isGzip) { 'gzip' } elseif ($isXz) { 'xz' } else { 'plain-tar' }

    $entries = & tar -tf $path 2>&1
    if ($LASTEXITCODE -ne 0) {
        Write-Output "[$($t.plugin)] 无法读取 tar: $($entries | Select-Object -First 1)"
        $fail++
        continue
    }

    $tops = $entries | ForEach-Object { ($_ -split '/')[0] } | Where-Object { $_ } | Select-Object -Unique
    $top = $tops | Select-Object -First 1
    $want = if ($t.strip -eq 1) { "$top/$($t.expect)" } else { $t.expect }
    $hit = $entries -contains $want -or $entries -contains "$want/"

    $status = if ($hit) { 'OK' } else { 'MISSING'; $fail++ }
    Write-Output ("[{0}] {1} top={2} entries={3} expect={4} -> {5}" -f `
        $t.plugin, $actual, $top, $entries.Count, $want, $status)
}

Write-Output "---"
Write-Output ("failures={0}" -f $fail)
