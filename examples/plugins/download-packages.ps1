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
    @{ Plugin='elasticsearch'; File='files/elasticsearch-8.13.4-linux-x86_64.tar.gz';
       Url='https://artifacts.elastic.co/downloads/elasticsearch/elasticsearch-8.13.4-linux-x86_64.tar.gz';
       Sha='46b62db890b84cf22224838db9d38182941657f7f90a6744e8885f7ab22f900b' },
    @{ Plugin='rabbitmq';     File='files/rabbitmq-server-generic-unix-3.9.29.tar.xz';
       Url='https://github.com/rabbitmq/rabbitmq-server/releases/download/v3.9.29/rabbitmq-server-generic-unix-3.9.29.tar.xz';
       Sha='2a0dabf0fd52d07b341052915b74b06809dca76bc30ba4a8fce5798e86363d73' },
    @{ Plugin='mysql';        File='files/mysql-8.0.36-linux-glibc2.28-x86_64.tar.xz';
       Url='https://dev.mysql.com/get/Downloads/MySQL-8.0/mysql-8.0.36-linux-glibc2.28-x86_64.tar.xz';
       Sha='ffd80e375834dd07e25cc3c7f03ae1950668ec606655c9cb2eafdfb7e37d6026' },
    @{ Plugin='mysql';        File='files/mysql-shell-8.0.36-linux-glibc2.28-x86_64.tar.gz';
       Url='https://dev.mysql.com/get/Downloads/MySQL-Shell/mysql-shell-8.0.36-linux-glibc2.28-x86_64.tar.gz';
       Sha='' },
    @{ Plugin='mysql';        File='files/mysql-router-8.0.36-linux-glibc2.28-x86_64.tar.xz';
       Url='https://dev.mysql.com/get/Downloads/MySQL-Router/mysql-router-8.0.36-linux-glibc2.28-x86_64.tar.xz';
       Sha='' }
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
