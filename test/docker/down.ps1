param([int]$Nodes = 3, [string]$Tag = 'mw-target')

for ($i = 1; $i -le $Nodes; $i++) {
    docker rm -f "$Tag-$i" 2>$null | Out-Null
}
Write-Output '容器已清理'
