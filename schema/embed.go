// Package schema 内嵌插件契约的 JSON Schema 定义。
// schema 属于平台级契约资产，独立于 examples/plugins 示例插件目录，
// 编译进二进制后 plugin validate 无需依赖文件系统相对路径即可校验。
package schema

import "embed"

//go:embed *.schema.json
var files embed.FS

// Manifest 返回 manifest.yaml 的 JSON Schema 原文。
func Manifest() ([]byte, error) { return files.ReadFile("manifest.schema.json") }

// Steps 返回 steps/*.yaml 的 JSON Schema 原文。
func Steps() ([]byte, error) { return files.ReadFile("steps.schema.json") }
