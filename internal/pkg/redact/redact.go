// Package redact 负责对日志与审计内容做敏感信息脱敏。
package redact

import (
	"regexp"
	"strings"
)

const mask = "******"

var (
	kvPattern   = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token|auth_pass|requirepass|masterauth|default_pass|vrrp_password)\b(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;]+)`)
	urlPattern  = regexp.MustCompile(`(://[^:/\s]+:)([^@\s]+)(@)`)
	keyPattern  = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
	flagPattern = regexp.MustCompile(`(--password|--passwd|-p)\s+(\S+)`)
)

// String 返回脱敏后的文本。
func String(s string) string {
	if s == "" {
		return s
	}
	out := kvPattern.ReplaceAllStringFunc(s, func(m string) string {
		sub := kvPattern.FindStringSubmatch(m)
		if len(sub) < 4 {
			return mask
		}
		// MySQL 客户端报错里的 "(using password: YES/NO)" 是诊断信息而非敏感值，保留原样
		if isAuthHint(sub[3]) {
			return m
		}
		return sub[1] + sub[2] + mask
	})
	out = urlPattern.ReplaceAllString(out, "$1"+mask+"$3")
	out = keyPattern.ReplaceAllString(out, "-----BEGIN PRIVATE KEY-----"+mask+"-----END PRIVATE KEY-----")
	out = flagPattern.ReplaceAllString(out, "$1 "+mask)
	return out
}

// isAuthHint 判断是否只是“是否使用了密码”这类提示，而不是密码本身。
func isAuthHint(v string) bool {
	v = strings.Trim(v, "()'\" ")
	return strings.EqualFold(v, "yes") || strings.EqualFold(v, "no")
}

// Line 对单行做脱敏，超长时截断。
func Line(s string, max int) string {
	out := String(s)
	if max > 0 && len(out) > max {
		out = out[:max] + "...(truncated)"
	}
	return out
}

// ContainsSecret 判断文本中是否疑似包含敏感信息（用于校验器告警）。
func ContainsSecret(s string) bool {
	lower := strings.ToLower(s)
	if strings.Contains(lower, "password=") || strings.Contains(lower, "passwd=") {
		return true
	}
	return keyPattern.MatchString(s)
}
