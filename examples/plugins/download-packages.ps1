#!/usr/bin/env pwsh
# 下载各内置插件 manifest 引用的中间件安装包到 examples/plugins/<plugin>/files/
# 用法: ./examples/plugins/download-packages.ps1 [-SkipHash] [-Only <plugin>]
# 说明: 安装包不入库（.gitignore 已排除），manifest 的 source.type=file，
#       官方下载地址记录在各 manifest 的注释与本脚本 $pkgs 表中。
param(
    [switch]$SkipHash,
    [string]$Only
)

$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot

# plugin -> package 列表（file 相对插件根目录；url 为官方地址；sha256 与 manifest 一致，留空则仅提示）
$pkgs = @(
    @{ Plugin='redis';        File='files/redis-5.0.14.tar.gz';
       Url='https://download.redis.io/releases/redis-5.0.14.tar.gz';
       Sha='84d7c4e214bd0fcff62d19a66cba81b4d15b134b40cc6e923ced5c3a230ac1e3' },
    @{ Plugin='nginx';        File='files/nginx-1.24.0.tar.gz';
       Url='https://nginx.org/download/nginx-1.24.0.tar.gz';
       Sha='77a2541637b92a621e3ee76776c8b7b40cf6d707e69ba53a940283e30ff2f55d' },
    @{ Plugin='elasticsearch'; File='files/elasticsearch-6.8.12.tar.gz';
       Url='https://artifacts.elastic.co/downloads/elasticsearch/elasticsearch-6.8.12.tar.gz';
       Sha='e7710bff2a2ab867f7538caddd009abaca90e0e33666d30e6e8acb480838d23c' },
    @{ Plugin='logstash';     File='files/logstash-6.8.12.tar.gz';
       Url='https://artifacts.elastic.co/downloads/logstash/logstash-6.8.12.tar.gz';
       Sha='04b8ef41ca07ace6f4bcdffdcde3c7f27f5f7fcb36139f1638ccac978a652c2f' },
    @{ Plugin='prometheus';   File='files/prometheus-3.13.5.linux-amd64.tar.gz';
       Url='https://github.com/prometheus/prometheus/releases/download/v3.13.5/prometheus-3.13.5.linux-amd64.tar.gz';
       Sha='0388822ace519c5a3a8ef556a541ce1b536e21d872f82deded465bd27a5a0699' },
    @{ Plugin='node_exporter'; File='files/node_exporter-1.13.1.linux-amd64.tar.gz';
       Url='https://github.com/prometheus/node_exporter/releases/download/v1.13.1/node_exporter-1.13.1.linux-amd64.tar.gz';
       Sha='5c00c5234f1ee45900b25539a5a0ab82146a098c15c16a4ec3bc855b597a6477' },
    @{ Plugin='grafana';      File='files/grafana_12.4.17_47432725128_linux_amd64.tar.gz';
       Url='https://dl.grafana.com/oss/release/grafana-12.4.17.linux-amd64.tar.gz';
       Sha='8458be87589576a24fbeacc34d54da262b47a5981c7b02ca164f8a43a202456d' },
    @{ Plugin='rabbitmq';     File='files/rabbitmq-server-generic-unix-4.2.9.tar.xz';
       Url='https://github.com/rabbitmq/rabbitmq-server/releases/download/v4.2.9/rabbitmq-server-generic-unix-4.2.9.tar.xz';
       Sha='974df01a83a5c26843925827981603e2f955ba7f38236a7b3f9142e182ad8083' },
    @{ Plugin='mysql';        File='files/mysql-8.0.36-linux-glibc2.28-x86_64.tar.xz';
       Url='https://dev.mysql.com/get/Downloads/MySQL-8.0/mysql-8.0.36-linux-glibc2.28-x86_64.tar.xz';
       Sha='ffd80e375834dd07e25cc3c7f03ae1950668ec606655c9cb2eafdfb7e37d6026' },
    @{ Plugin='mysql';        File='files/mysql-8.0.42-linux-glibc2.17-x86_64.tar.xz';
       Url='https://dev.mysql.com/get/Downloads/MySQL-8.0/mysql-8.0.42-linux-glibc2.17-x86_64.tar.xz';
       Sha='de93b2d48adb33434fe5f6658f99a9f2a8b75345b802cb1951f041ade0668603' },
    @{ Plugin='mysql';        File='files/mysql-shell-8.0.36-linux-glibc2.28-x86_64.tar.gz';
       Url='https://dev.mysql.com/get/Downloads/MySQL-Shell/mysql-shell-8.0.36-linux-glibc2.28-x86_64.tar.gz';
       Sha='' },
    @{ Plugin='mysql';        File='files/mysql-router-8.0.36-linux-glibc2.28-x86_64.tar.xz';
       Url='https://dev.mysql.com/get/Downloads/MySQL-Router/mysql-router-8.0.36-linux-glibc2.28-x86_64.tar.xz';
       Sha='' },
    @{ Plugin='nacos';        File='files/nacos-server-2.3.0.gz';
       Url='https://github.com/alibaba/nacos/releases/download/2.3.0/nacos-server-2.3.0.tar.gz';
       Sha='b188e4ec43aa77e932b1e362fac6354c6f28d60017db7995fb1064c431c285b4' },
    @{ Plugin='xxl-job';      File='files/xxl-job-admin-2.4.0.jar';
       Url='https://github.com/xuxueli/xxl-job/releases/download/v2.4.0/xxl-job-admin-2.4.0.jar';
       Sha='8e7b89965209ff2b7249cd66334eeda2ba60f71dc07127f2ca4e9a527f691e08' },
    @{ Plugin='minio';        File='files/minio';
       Url='https://dl.min.io/server/minio/release/linux-amd64/archive/minio.RELEASE.2025-05-24T17-08-30Z';
       Sha='fe8b37f38487b6caf758a71d6669a8c42a9a3ec88e7381cc24a39f067b0fa4c9' },
    @{ Plugin='minio';        File='files/mc';
       Url='https://dl.min.io/client/mc/release/linux-amd64/archive/mc.RELEASE.2025-05-21T01-59-54Z';
       Sha='fb11c542a9d781fb228de1126c267a7933e98bee831654462fb352d5c9e94d24' }
)

$failed = @()
foreach ($pkg in $pkgs) {
    if ($Only -and $pkg.Plugin -ne $Only) { continue }
    $dest = Join-Path (Join-Path $root $pkg.Plugin) ($pkg.File -replace '/', '\')
    $dir = Split-Path $dest -Parent
    if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Force $dir | Out-Null }

    if (Test-Path $dest) {
        Write-Host "exists  $($pkg.Plugin)/$($pkg.File)"
    } else {
        Write-Host "fetch   $($pkg.Url)"
        & curl.exe -L --fail --retry 3 -o $dest $pkg.Url
        if ($LASTEXITCODE -ne 0) { $failed += $pkg.File; continue }
    }

    if ($pkg.Sha -and -not $SkipHash) {
        $actual = (Get-FileHash $dest -Algorithm SHA256).Hash.ToLower()
        if ($actual -ne $pkg.Sha) {
            Write-Warning "sha256 mismatch: $dest`n  expected $($pkg.Sha)`n  actual   $actual"
            $failed += $pkg.File
        } else {
            Write-Host "sha256  ok"
        }
    } elseif (-not $pkg.Sha) {
        Write-Host ("sha256  (待登记) " + (Get-FileHash $dest -Algorithm SHA256).Hash.ToLower())
    }
}

if ($failed.Count) {
    Write-Error "以下包下载或校验失败: $($failed -join ', ')"
    exit 1
}
Write-Host 'all packages ready'
