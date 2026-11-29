// Package plugins 内嵌五个中间件部署包。
//
// 该目录既是对外可读的插件样例，也是编译进二进制的唯一来源：
// 二进制启动时会把这里的内容同步到 <plugins.dir>/_builtin，
// 再由注册表按目录加载，因此新增插件时需要同时加入下面的 embed 列表。
package plugins

import "embed"

// FS 暴露内置插件文件系统，根目录下为各插件的一级目录。
//
//go:embed all:redis all:mysql all:nginx all:rabbitmq all:elasticsearch
var FS embed.FS
