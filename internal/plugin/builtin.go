package plugin

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// SyncResult 描述一次内置插件同步的结果。
type SyncResult struct {
	// Written 为实际写入（新增或内容变化）的文件数。
	Written int
	// Skipped 为内容一致、无需写入的文件数。
	Skipped int
	// Plugins 为本次同步涉及的插件目录名。
	Plugins []string
}

// Empty 表示没有任何写入。
func (r SyncResult) Empty() bool { return r.Written == 0 }

// SyncBuiltin 把内嵌插件同步到磁盘目录。
//
// 同步策略：逐文件比对内容，一致则跳过，不一致则覆盖；目录权限 0755、文件 0644。
// 内置插件是版本基线，外部目录可在其之上覆盖同名同版本插件。
func SyncBuiltin(src fs.FS, target string) (SyncResult, error) {
	var res SyncResult
	if strings.TrimSpace(target) == "" {
		return res, fmt.Errorf("内置插件目标目录为空")
	}

	names := map[string]bool{}
	err := fs.WalkDir(src, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == "." {
			return nil
		}
		rel := filepath.FromSlash(p)
		dst := filepath.Join(target, rel)

		if d.IsDir() {
			if !strings.Contains(strings.TrimSuffix(p, "/"), "/") {
				names[path.Base(p)] = true
			}
			return os.MkdirAll(dst, 0o755)
		}

		data, readErr := fs.ReadFile(src, p)
		if readErr != nil {
			return fmt.Errorf("读取内置文件 %s 失败: %w", p, readErr)
		}
		if existing, statErr := os.ReadFile(dst); statErr == nil && bytes.Equal(existing, data) {
			res.Skipped++
			return nil
		}
		if mkErr := os.MkdirAll(filepath.Dir(dst), 0o755); mkErr != nil {
			return fmt.Errorf("创建目录 %s 失败: %w", filepath.Dir(dst), mkErr)
		}
		if writeErr := os.WriteFile(dst, data, 0o644); writeErr != nil {
			return fmt.Errorf("写入内置文件 %s 失败: %w", dst, writeErr)
		}
		res.Written++
		return nil
	})
	if err != nil {
		return res, err
	}

	res.Plugins = make([]string, 0, len(names))
	for name := range names {
		res.Plugins = append(res.Plugins, name)
	}
	sort.Strings(res.Plugins)
	return res, nil
}
