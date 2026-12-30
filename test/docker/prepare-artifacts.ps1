param(
    [switch]$DryRun,
    [switch]$SkipArtifacts
)

# 校验插件安装包是否齐备，并准备 Docker 验证需要的 MySQL Shell / Router artifacts。
# 不再自动改写 manifest 的 sha256 与 checksums.txt，避免本地损坏/替换的包误改仓库文件。
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root

$pkgs = @(
    @{ plugin = 'redis';         file = 'redis-6.2.6.tar.gz' },
    @{ plugin = 'nginx';         file = 'nginx-1.24.0.tar.gz' },
    @{ plugin = 'mysql';         file = 'mysql-8.0.36-linux-glibc2.28-x86_64.tar.xz'; note = '本地可能已截断，run.ps1 默认改用 8.0.42' },
    @{ plugin = 'mysql';         file = 'mysql-8.0.42-linux-glibc2.17-x86_64.tar.xz' },
    @{ plugin = 'rabbitmq';      file = 'rabbitmq-server-generic-unix-4.2.9.tar.xz' },
    @{ plugin = 'rabbitmq';      file = 'erlang-27.3.4.11-1.el7.x86_64.rpm' },
    @{ plugin = 'elasticsearch'; file = 'elasticsearch-6.8.12.tar.gz' },
    @{ plugin = 'logstash';      file = 'logstash-6.8.12.tar.gz' },
    @{ plugin = 'openjdk';       file = 'microsoft-jdk-11.0.33.1-linux-x64.tar.gz' },
    @{ plugin = 'prometheus';    file = 'prometheus-3.13.5.linux-amd64.tar.gz' },
    @{ plugin = 'node_exporter'; file = 'node_exporter-1.13.1.linux-amd64.tar.gz' },
    @{ plugin = 'grafana';       file = 'grafana_12.4.17_47432725128_linux_amd64.tar.gz' },
    @{ plugin = 'nacos';         file = 'nacos-server-2.3.0.gz' },
    @{ plugin = 'xxl-job';       file = 'xxl-job-admin-2.4.0.jar' },
    @{ plugin = 'minio';         file = 'minio' },
    @{ plugin = 'minio';         file = 'mc' }
)

foreach ($p in $pkgs) {
    $file = Join-Path (Join-Path (Join-Path 'examples/plugins' $p.plugin) 'files') $p.file
    if (-not (Test-Path $file)) {
        Write-Output "[$($p.plugin)] 缺少安装包: $file"
        continue
    }
    $hash = (Get-FileHash $file -Algorithm SHA256).Hash.ToLower()
    $size = [math]::Round((Get-Item $file).Length / 1MB, 1)
    $extra = if ($p.note) { " ($($p.note))" } else { '' }
    Write-Output "[$($p.plugin)] $($p.file) $size MB sha256=$hash$extra"
}

if ($SkipArtifacts) { exit 0 }

$artRoot = Join-Path $root 'test/docker/work/artifacts'
$artifacts = @(
    @{ dir = 'mysql-shell/8.0.36';  file = 'mysql-shell-8.0.36-linux-glibc2.28-x86_64.tar.gz';
       url = 'https://downloads.mysql.com/archives/get/p/43/file/mysql-shell-8.0.36-linux-glibc2.28-x86-64bit.tar.gz' },
    @{ dir = 'mysql-router/8.0.42'; file = 'mysql-router-8.0.42-linux-glibc2.28-x86_64.tar.xz';
       url = 'https://cdn.mysql.com/archives/mysql-router/mysql-router-8.0.42-linux-glibc2.28-x86_64.tar.xz' },
    @{ dir = 'mysql-router/8.0.36'; file = 'mysql-router-8.0.36-linux-glibc2.28-x86_64.tar.xz';
       url = 'https://cdn.mysql.com/archives/mysql-router/mysql-router-8.0.36-linux-glibc2.28-x86_64.tar.xz' }
)

foreach ($a in $artifacts) {
    $dir = Join-Path $artRoot $a.dir
    $dest = Join-Path $dir $a.file
    New-Item -ItemType Directory -Force $dir | Out-Null
    if (-not (Test-Path $dest)) {
        if ($DryRun) {
            Write-Output "[artifact] 缺少 $dest（DryRun 不下载）"
            continue
        }
        Write-Output "[artifact] 下载 $($a.file)"
        & curl.exe -sSL --retry 2 -o $dest $a.url
        if ($LASTEXITCODE -ne 0 -or -not (Test-Path $dest)) {
            Write-Output "[artifact] 下载失败: $($a.url)"
            continue
        }
    }
    # 平台 resolveSrc 会按 artifacts/<name>/<fileName> 查找，复制一份扁平路径
    $flatName = Split-Path $a.dir -Parent
    Copy-Item $dest (Join-Path (Join-Path $artRoot $flatName) $a.file) -Force
    $size = [math]::Round((Get-Item $dest).Length / 1MB, 1)
    Write-Output "[artifact] $($a.dir)/$($a.file) $size MB"
}
