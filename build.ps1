# MWDeploy 一键构建脚本（Windows / PowerShell Core）
# 用法：
#   ./build.ps1              构建前端 + 后端
#   ./build.ps1 -SkipWeb     仅构建后端（复用已内嵌的前端资源）
#   ./build.ps1 -Package     构建并打包为发布包（二进制 + plugins + 配置样例）
#   ./build.ps1 -Version 1.0.0
param(
    [switch]$SkipWeb,
    [switch]$Package,
    [string]$Version = ""
)

$ErrorActionPreference = "Stop"
$root = if ($PSScriptRoot) { $PSScriptRoot } else { (Get-Location).Path }
Set-Location $root

if (-not $Version) {
    try {
        $Version = (git describe --tags --always --dirty 2>$null)
    } catch {
        $Version = ""
    }
    if (-not $Version) { $Version = "0.1.0-dev" }
}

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
    $target = Join-Path $root "internal/webfs/dist"
    if (Test-Path $target) { Remove-Item $target -Recurse -Force }
    Copy-Item (Join-Path $root "web/dist") $target -Recurse
}

Write-Host "==> 编译后端 (version=$Version)" -ForegroundColor Cyan
New-Item -ItemType Directory -Force -Path (Join-Path $root "bin") | Out-Null
go build -trimpath -ldflags "-s -w -X main.Version=$Version" -o (Join-Path $root "bin/mwdeploy.exe") ./cmd/mwdeploy
if ($LASTEXITCODE -ne 0) { throw "go build 失败" }

if ($Package) {
    Write-Host "==> 打包发布包" -ForegroundColor Cyan
    $platform = "windows-amd64"
    $pkgName = "mwdeploy-$Version-$platform"
    $distRoot = Join-Path $root "dist"
    New-Item -ItemType Directory -Force -Path $distRoot | Out-Null
    $pkgDir = Join-Path $distRoot $pkgName
    if (Test-Path $pkgDir) { Remove-Item $pkgDir -Recurse -Force }
    New-Item -ItemType Directory -Force -Path $pkgDir | Out-Null

    Copy-Item (Join-Path $root "bin/mwdeploy.exe") $pkgDir
    Copy-Item (Join-Path $root "examples/plugins") (Join-Path $pkgDir "plugins") -Recurse
    Copy-Item (Join-Path $root "config.example.yaml") $pkgDir
    Copy-Item (Join-Path $root "README.md") $pkgDir

    $zip = Join-Path $distRoot "$pkgName.zip"
    if (Test-Path $zip) { Remove-Item $zip -Force }
    # 压缩整个包目录，解压后带顶层目录，避免文件散落
    Compress-Archive -Path $pkgDir -DestinationPath $zip
    Write-Host "==> 发布包: dist/$pkgName.zip" -ForegroundColor Green
    Write-Host "   解压后直接运行 mwdeploy.exe，插件从同级 plugins/ 加载"
}

Write-Host "==> 完成: bin/mwdeploy.exe" -ForegroundColor Green
Write-Host "   启动: ./bin/mwdeploy.exe --config config.yaml"
