# MWDeploy 一键构建脚本（Windows / PowerShell Core）
# 用法：
#   ./build.ps1                                   构建前端 + Windows 后端
#   ./build.ps1 -Target linux-amd64               构建前端 + Linux 后端
#   ./build.ps1 -SkipWeb                          仅构建后端（复用已内嵌的前端资源）
#   ./build.ps1 -Package                          构建并打包平台+插件一体化发布包
#   ./build.ps1 -PackagePlatform                  仅打包平台（二进制 + 配置 + README，不含 plugins/）
#   ./build.ps1 -PackagePlugins                   仅打包插件（plugins/，无需编译前后端）
#   ./build.ps1 -PackagePlatform -PackagePlugins  分别打包平台与插件（两个独立发布包）
#   ./build.ps1 -Target linux-amd64 -Package      构建并打包 linux-amd64 发布包
#   ./build.ps1 -Target linux-amd64 -PackageOffline 构建离线全量包（含全部安装包与安装脚本）
#   ./build.ps1 -Clean                            清理构建产物（保留 node_modules）
#   ./build.ps1 -Version 1.0.0
param(
    [switch]$SkipWeb,
    [switch]$Package,
    [switch]$PackagePlatform,
    [switch]$PackagePlugins,
    [switch]$PackageOffline,
    [switch]$Clean,
    [ValidateSet('windows-amd64', 'linux-amd64')]
    [string]$Target = 'windows-amd64',
    [string]$Version = ""
)

$ErrorActionPreference = "Stop"
$root = if ($PSScriptRoot) { $PSScriptRoot } else { (Get-Location).Path }
Set-Location $root

if ($Clean) {
    Write-Host "==> 清理构建产物" -ForegroundColor Cyan
    $cleanPaths = @(
        (Join-Path $root "bin"),
        (Join-Path $root "dist"),
        (Join-Path $root "web/dist"),
        (Join-Path $root "web/.vite"),
        (Join-Path $root "internal/webfs/dist")
    )
    foreach ($path in $cleanPaths) {
        if (Test-Path -LiteralPath $path) {
            Remove-Item -LiteralPath $path -Recurse -Force
            Write-Host "   已删除: $path"
        }
    }
    Write-Host "==> 清理完成（保留 web/node_modules）" -ForegroundColor Green
    return
}

if (-not $Version) {
    try {
        $Version = (git describe --tags --always --dirty 2>$null)
    } catch {
        $Version = ""
    }
    if (-not $Version) { $Version = "0.1.0-dev" }
}

# 离线包面向 Linux 部署（含 systemd 单元与安装脚本）
if ($PackageOffline) { $Target = 'linux-amd64' }

switch ($Target) {
    'windows-amd64' {
        $goOS = 'windows'
        $goArch = 'amd64'
        $buildBinary = 'mwdeploy.exe'
        $packageBinary = 'mwdeploy.exe'
        $archiveExt = 'zip'
    }
    'linux-amd64' {
        $goOS = 'linux'
        $goArch = 'amd64'
        $buildBinary = 'mwdeploy-linux-amd64'
        $packageBinary = 'mwdeploy'
        $archiveExt = 'tar.gz'
    }
}

# 仅打包插件时无需编译前后端
$onlyPlugins = $PackagePlugins -and -not ($Package -or $PackagePlatform -or $PackageOffline)

# 离线安装包：在打包前校验所有插件引用的本地安装包齐备
function Assert-OfflinePackages {
    $missing = @()
    foreach ($dir in (Get-ChildItem -Path (Join-Path $root 'examples/plugins') -Directory)) {
        $yamlFiles = @(Get-ChildItem -Path $dir.FullName -Recurse -Include '*.yaml', '*.yml' -File)
        foreach ($f in $yamlFiles) {
            $text = Get-Content -LiteralPath $f.FullName -Raw
            foreach ($m in [regex]::Matches($text, 'files/[A-Za-z0-9_.-]+')) {
                $rel = $m.Value
                if ($rel.Contains('{{') -or $rel -match '-$') { continue }
                $full = Join-Path $dir.FullName ($rel -replace '/', '\')
                if (-not (Test-Path -LiteralPath $full)) {
                    $short = "$($dir.Name)/$rel"
                    if ($missing -notcontains $short) { $missing += $short }
                }
            }
        }
    }
    if ($missing.Count -gt 0) {
        throw ("离线包缺少以下安装包，请先运行 ./examples/plugins/download-packages.ps1：`n  " + ($missing -join "`n  "))
    }
    Write-Host "==> 离线包依赖校验通过（所有插件安装包齐备）" -ForegroundColor Green
}

if (-not $onlyPlugins) {
    if (-not $SkipWeb) {
        Write-Host "==> 构建前端" -ForegroundColor Cyan
        Push-Location (Join-Path $root "web")
        try {
            npm install --no-audit --no-fund
            if ($LASTEXITCODE -ne 0) { throw "npm install 失败" }
            npm run build
            if ($LASTEXITCODE -ne 0) { throw "npm run build 失败" }
        } finally {
            Pop-Location
        }

        Write-Host "==> 同步静态资源到 internal/webfs/dist" -ForegroundColor Cyan
        $webTargetDir = Join-Path $root "internal/webfs/dist"
        if (Test-Path $webTargetDir) { Remove-Item $webTargetDir -Recurse -Force }
        Copy-Item (Join-Path $root "web/dist") $webTargetDir -Recurse
    }

    Write-Host "==> 编译后端 (target=$Target, version=$Version)" -ForegroundColor Cyan
    $binDir = Join-Path $root "bin"
    New-Item -ItemType Directory -Force -Path $binDir | Out-Null

    $oldGoOS = $env:GOOS
    $oldGoArch = $env:GOARCH
    $oldCgoEnabled = $env:CGO_ENABLED
    try {
        $env:GOOS = $goOS
        $env:GOARCH = $goArch
        $env:CGO_ENABLED = '0'
        go build -trimpath -ldflags "-s -w -X main.Version=$Version" -o (Join-Path $binDir $buildBinary) ./cmd/mwdeploy
        if ($LASTEXITCODE -ne 0) { throw "go build 失败" }
    } finally {
        $env:GOOS = $oldGoOS
        $env:GOARCH = $oldGoArch
        $env:CGO_ENABLED = $oldCgoEnabled
    }
}

# 将 $Items 中的 @{ Source; Dest } 相对路径复制到 $pkgDir，再按 $Ext 压缩
function New-ReleaseArchive {
    param(
        [string]$Name,
        [array]$Items,
        [string]$Ext,
        [string]$DistRoot,
        [scriptblock]$BeforeArchive
    )
    $pkgDir = Join-Path $DistRoot $Name
    if (Test-Path $pkgDir) { Remove-Item $pkgDir -Recurse -Force }
    New-Item -ItemType Directory -Force -Path $pkgDir | Out-Null

    foreach ($item in $Items) {
        $src = Join-Path $root $item.Source
        if (-not (Test-Path $src)) { throw "打包缺少源文件: $src" }
        $dst = Join-Path $pkgDir $item.Dest
        Copy-Item $src $dst -Recurse
    }

    if ($BeforeArchive) { & $BeforeArchive $pkgDir }

    $archive = Join-Path $DistRoot "$Name.$Ext"
    if (Test-Path $archive) { Remove-Item $archive -Force }
    if ($Ext -eq 'zip') {
        # 压缩整个包目录，解压后带顶层目录，避免文件散落
        Compress-Archive -Path $pkgDir -DestinationPath $archive
    } else {
        & tar -czf $archive -C $DistRoot $Name
        if ($LASTEXITCODE -ne 0) { throw "tar 打包失败" }
    }
    Write-Host "==> 发布包: dist/$Name.$Ext" -ForegroundColor Green
    return $archive
}

$distRoot = Join-Path $root "dist"
if ($Package -or $PackagePlatform -or $PackagePlugins -or $PackageOffline) {
    New-Item -ItemType Directory -Force -Path $distRoot | Out-Null
}

$platformItems = @(
    @{ Source = (Join-Path "bin" $buildBinary); Dest = $packageBinary },
    @{ Source = "config.example.yaml"; Dest = "config.example.yaml" },
    @{ Source = "README.md"; Dest = "README.md" },
    @{ Source = "deploy"; Dest = "deploy" }
)
$pluginsItems = @(
    @{ Source = "examples/plugins"; Dest = "plugins" }
)

if ($Package) {
    Write-Host "==> 打包一体化发布包 ($Target)" -ForegroundColor Cyan
    $name = "mwdeploy-$Version-$Target"
    New-ReleaseArchive -Name $name -Items ($platformItems + $pluginsItems) -Ext $archiveExt -DistRoot $distRoot | Out-Null
    Write-Host "   解压后运行 mwdeploy，插件从同级 plugins/ 加载；Linux 可用 deploy/install.sh 托管"
}

if ($PackageOffline) {
    Assert-OfflinePackages
    Write-Host "==> 打包离线全量安装包 ($Target)" -ForegroundColor Cyan
    $name = "mwdeploy-$Version-$Target-offline"
    $offlineItems = $platformItems + $pluginsItems + @(
        @{ Source = "docs"; Dest = "docs" },
        @{ Source = "examples/plugins/download-packages.ps1"; Dest = "download-packages.ps1" }
    )
    $genSums = {
        param($dir)
        # 生成整包 SHA256 清单，便于离线环境校验完整性
        $sumFile = Join-Path $dir "SHA256SUMS"
        $lines = Get-ChildItem -Path $dir -Recurse -File | Where-Object { $_.Name -ne 'SHA256SUMS' } |
            Sort-Object FullName | ForEach-Object {
                $rel = [System.IO.Path]::GetRelativePath($dir, $_.FullName).Replace('\', '/')
                "$((Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash.ToLower())  $rel"
            }
        [System.IO.File]::WriteAllText($sumFile, (($lines -join "`n") + "`n"), (New-Object System.Text.UTF8Encoding $false))
    }
    New-ReleaseArchive -Name $name -Items $offlineItems -Ext $archiveExt -DistRoot $distRoot -BeforeArchive $genSums | Out-Null
    Write-Host "   离线包含全部插件与安装包缓存、systemd 单元、安装脚本与 SHA256SUMS"
    Write-Host "   Linux 部署: sudo ./deploy/install.sh"
}

if ($PackagePlatform) {
    Write-Host "==> 打包平台发布包 ($Target)" -ForegroundColor Cyan
    $name = "mwdeploy-$Version-$Target-platform"
    New-ReleaseArchive -Name $name -Items $platformItems -Ext $archiveExt -DistRoot $distRoot | Out-Null
    Write-Host "   平台包不含 plugins/，可通过 plugins.dir 指向外部插件目录"
}

if ($PackagePlugins) {
    Write-Host "==> 打包插件发布包（与平台/架构无关）" -ForegroundColor Cyan
    $name = "mwdeploy-$Version-plugins"
    New-ReleaseArchive -Name $name -Items $pluginsItems -Ext $archiveExt -DistRoot $distRoot | Out-Null
    Write-Host "   解压后作为 plugins/ 目录，配合平台包使用"
}

if (-not $onlyPlugins) {
    Write-Host "==> 完成: bin/$buildBinary" -ForegroundColor Green
    if ($Target -eq 'windows-amd64') {
        Write-Host "   启动: ./bin/mwdeploy.exe --config config.yaml"
    } else {
        Write-Host "   启动: ./bin/mwdeploy-linux-amd64 --config config.yaml"
    }
}
