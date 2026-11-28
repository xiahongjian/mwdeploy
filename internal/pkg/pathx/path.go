// Package pathx 校验插件包内的相对路径。
package pathx

import (
	"fmt"
	"path"
	"strings"
)

// SafeRel 校验插件内的相对路径：必须是 POSIX 相对路径，禁止绝对路径、
// 反斜杠、空路径与父目录穿越。
func SafeRel(rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("路径不能为空")
	}
	if strings.Contains(rel, "\\") {
		return "", fmt.Errorf("路径不能包含反斜杠: %s", rel)
	}
	if strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("路径必须为相对路径: %s", rel)
	}
	cleaned := path.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("路径不能越出插件目录: %s", rel)
	}
	return cleaned, nil
}

// SafeAbs 校验目标机绝对路径，禁止相对路径与 .. 穿越。
func SafeAbs(p string) error {
	if p == "" {
		return fmt.Errorf("目标路径不能为空")
	}
	if !strings.HasPrefix(p, "/") {
		return fmt.Errorf("目标路径必须是绝对路径: %s", p)
	}
	if path.Clean(p) != p && path.Clean(p)+"/" != p {
		return fmt.Errorf("目标路径包含非法片段: %s", p)
	}
	if strings.Contains(p, "..") {
		return fmt.Errorf("目标路径不能包含 ..: %s", p)
	}
	return nil
}
