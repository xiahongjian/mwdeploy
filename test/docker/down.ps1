param(
    [int]$Nodes = 4,
    [int]$RhelNodes = 0,
    [string]$Network = 'mwdeploy-test',
    [string]$Tag = 'mw-target',
    [string]$RhelTag = 'mw-rhel',
    [string]$PlatformName = 'mw-platform',
    [string]$UbuntuImage = 'mwdeploy-target:22.04',
    [string]$RhelImage = 'mwdeploy-target:el7',
    [switch]$Images
)

$ErrorActionPreference = 'Continue'
docker rm -f $PlatformName *> $null
for ($i = 1; $i -le [Math]::Max($Nodes, 4); $i++) {
    docker rm -f "$Tag-$i" *> $null
}
for ($i = 1; $i -le [Math]::Max($RhelNodes, 3); $i++) {
    docker rm -f "$RhelTag-$i" *> $null
}
docker network rm $Network *> $null
if ($Images) {
    docker rmi $UbuntuImage $RhelImage *> $null
    Write-Output '容器、网络与目标镜像已清理'
} else {
    Write-Output '容器与网络已清理'
}
