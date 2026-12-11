# MWDeploy 一键构建脚本（Windows / PowerShell Core）
# 用法：
#   ./build.ps1                                   构建前端 + Windows 后端
#   ./build.ps1 -Target linux-amd64               构建前端 + Linux 后端
#   ./build.ps1 -SkipWeb                          仅构建后端（复用已内嵌的前端资源）
#   ./build.ps1 -Package                          构建并打包 windows-amd64 发布包
#   ./build.ps1 -Target linux-amd64 -Package      构建并打包 linux-amd64 发布包
#   ./build.ps1 -Clean                            清理构建产物（保留 node_modules）
#   ./build.ps1 -Version 1.0.0
param(
    [switch]$SkipWeb,
    [switch]$Package,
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

if ($Package) {
    Write-Host "==> 打包发布包 ($Target)" -ForegroundColor Cyan
    $pkgName = "mwdeploy-$Version-$Target"
    $distRoot = Join-Path $root "dist"
    New-Item -ItemType Directory -Force -Path $distRoot | Out-Null
    $pkgDir = Join-Path $distRoot $pkgName
    if (Test-Path $pkgDir) { Remove-Item $pkgDir -Recurse -Force }
    New-Item -ItemType Directory -Force -Path $pkgDir | Out-Null

    Copy-Item (Join-Path $binDir $buildBinary) (Join-Path $pkgDir $packageBinary)
    Copy-Item (Join-Path $root "examples/plugins") (Join-Path $pkgDir "plugins") -Recurse
    Copy-Item (Join-Path $root "config.example.yaml") $pkgDir
    Copy-Item (Join-Path $root "README.md") $pkgDir

    $archive = Join-Path $distRoot "$pkgName.$archiveExt"
    if (Test-Path $archive) { Remove-Item $archive -Force }

    if ($archiveExt -eq 'zip') {
        # 压缩整个包目录，解压后带顶层目录，避免文件散落
        Compress-Archive -Path $pkgDir -DestinationPath $archive
        Write-Host "==> 发布包: dist/$pkgName.zip" -ForegroundColor Green
        Write-Host "   解压后直接运行 mwdeploy.exe，插件从同级 plugins/ 加载"
    } else {
        & tar -czf $archive -C $distRoot $pkgName
        if ($LASTEXITCODE -ne 0) { throw "tar 打包失败" }
        Write-Host "==> 发布包: dist/$pkgName.tar.gz" -ForegroundColor Green
        Write-Host "   解压后运行: chmod +x mwdeploy && ./mwdeploy --config config.yaml"
    }
}

Write-Host "==> 完成: bin/$buildBinary" -ForegroundColor Green
if ($Target -eq 'windows-amd64') {
    Write-Host "   启动: ./bin/mwdeploy.exe --config config.yaml"
} else {
    Write-Host "   启动: ./bin/mwdeploy-linux-amd64 --config config.yaml"
}
