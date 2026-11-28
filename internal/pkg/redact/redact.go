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
	out := kvPattern.ReplaceAllString(s, "$1$2"+mask)
	out = urlPattern.ReplaceAllString(out, "$1"+mask+"$3")
	out = keyPattern.ReplaceAllString(out, "-----BEGIN PRIVATE KEY-----"+mask+"-----END PRIVATE KEY-----")
	out = flagPattern.ReplaceAllString(out, "$1 "+mask)
	return out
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
