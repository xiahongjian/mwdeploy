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
#   ./build.ps1 -Clean                            清理构建产物（保留 node_modules）
#   ./build.ps1 -Version 1.0.0
param(
    [switch]$SkipWeb,
    [switch]$Package,
    [switch]$PackagePlatform,
    [switch]$PackagePlugins,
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
$onlyPlugins = $PackagePlugins -and -not ($Package -or $PackagePlatform)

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
        [string]$DistRoot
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
if ($Package -or $PackagePlatform -or $PackagePlugins) {
    New-Item -ItemType Directory -Force -Path $distRoot | Out-Null
}

$platformItems = @(
    @{ Source = (Join-Path "bin" $buildBinary); Dest = $packageBinary },
    @{ Source = "config.example.yaml"; Dest = "config.example.yaml" },
    @{ Source = "README.md"; Dest = "README.md" }
)
$pluginsItems = @(
    @{ Source = "examples/plugins"; Dest = "plugins" }
)

if ($Package) {
    Write-Host "==> 打包一体化发布包 ($Target)" -ForegroundColor Cyan
    $name = "mwdeploy-$Version-$Target"
    New-ReleaseArchive -Name $name -Items ($platformItems + $pluginsItems) -Ext $archiveExt -DistRoot $distRoot | Out-Null
    Write-Host "   解压后运行 mwdeploy，插件从同级 plugins/ 加载"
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
