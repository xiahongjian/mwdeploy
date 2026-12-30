# 一键跑完 Docker 端到端测试，结果写入 test/docker/last-result.txt
# 用法（在仓库根目录）：
#   ./test/docker/run-all.ps1
param(
    [int]$Nodes = 4,
    [int]$RhelNodes = 3,
    [string]$ResultFile = 'test/docker/last-result.txt'
)

$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Push-Location $root
try {
    "" | Set-Content $ResultFile -Encoding utf8
    "=== $(Get-Date -Format 'yyyy-MM-dd HH:mm:ss') up.ps1 ===" | Tee-Object -FilePath $ResultFile -Append
    ./test/docker/up.ps1 -Nodes $Nodes -RhelNodes $RhelNodes *>&1 | Tee-Object -FilePath $ResultFile -Append

    "=== run.ps1 ===" | Tee-Object -FilePath $ResultFile -Append
    ./test/docker/run.ps1 -Nodes $Nodes *>&1 | Tee-Object -FilePath $ResultFile -Append

    "=== done ===" | Tee-Object -FilePath $ResultFile -Append
} finally {
    Pop-Location
}
