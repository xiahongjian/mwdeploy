param(
    [switch]$DryRun
)

$ErrorActionPreference = 'Stop'
$root = 'examples/plugins'

$map = @{
    'mysql'         = 'mysql-8.0.36-linux-glibc2.28-x86_64.tar.xz'
    'nginx'         = 'nginx-1.24.0.tar.gz'
    'rabbitmq'      = 'rabbitmq-server-generic-unix-3.13.3.tar.xz'
    'elasticsearch' = 'elasticsearch-8.13.4-linux-x86_64.tar.gz'
}

foreach ($plugin in $map.Keys) {
    $file = Join-Path (Join-Path (Join-Path $root $plugin) 'files') $map[$plugin]
    if (-not (Test-Path $file)) {
        Write-Output "[$plugin] 缺少安装包: $file"
        continue
    }
    $hash = (Get-FileHash $file -Algorithm SHA256).Hash.ToLower()
    $size = [math]::Round((Get-Item $file).Length / 1MB, 1)
    Write-Output "[$plugin] $size MB sha256=$hash"

    if ($DryRun) { continue }

    $manifest = Join-Path (Join-Path $root $plugin) 'manifest.yaml'
    $raw = [System.IO.File]::ReadAllText($manifest)
    $updated = [regex]::Replace($raw, 'sha256:\s*"[0-9a-fA-F]{64}"', "sha256: `"$hash`"")
    if ($updated -ne $raw) {
        [System.IO.File]::WriteAllText($manifest, $updated, (New-Object System.Text.UTF8Encoding $false))
        Write-Output "[$plugin] manifest sha256 已更新"
    } else {
        Write-Output "[$plugin] manifest 未变化"
    }

    # 重新生成 checksums.txt
    $dir = Join-Path $root $plugin
    $lines = New-Object System.Collections.Generic.List[string]
    Get-ChildItem $dir -Recurse -File | Where-Object { $_.Name -ne 'checksums.txt' } | Sort-Object FullName | ForEach-Object {
        $rel = [System.IO.Path]::GetRelativePath($dir, $_.FullName).Replace('\', '/')
        $h = (Get-FileHash $_.FullName -Algorithm SHA256).Hash.ToLower()
        $lines.Add("$h  $rel")
    }
    [System.IO.File]::WriteAllText((Join-Path $dir 'checksums.txt'), (($lines -join "`n") + "`n"), (New-Object System.Text.UTF8Encoding $false))
    Write-Output "[$plugin] checksums.txt 已更新"
}
