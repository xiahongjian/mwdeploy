// Package semver 提供最小可用的语义化版本比较与约束解析。
package semver

import (
	"fmt"
	"strconv"
	"strings"
)

// Version 是 major.minor.patch 形式的三段版本。
type Version struct {
	Major int
	Minor int
	Patch int
}

// Parse 解析版本号，忽略预发布与构建元数据。
func Parse(s string) (Version, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Version{}, fmt.Errorf("版本号为空")
	}
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return Version{}, fmt.Errorf("版本号格式非法: %s", s)
	}
	var v Version
	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return Version{}, fmt.Errorf("版本号格式非法: %s", s)
		}
		nums[i] = n
	}
	v.Major = nums[0]
	if len(nums) > 1 {
		v.Minor = nums[1]
	}
	if len(nums) > 2 {
		v.Patch = nums[2]
	}
	return v, nil
}

// String 输出标准形式。
func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Compare 比较两个版本：a<b 返回 -1，相等 0，a>b 返回 1。
func Compare(a, b Version) int {
	if a.Major != b.Major {
		return sign(a.Major - b.Major)
	}
	if a.Minor != b.Minor {
		return sign(a.Minor - b.Minor)
	}
	if a.Patch != b.Patch {
		return sign(a.Patch - b.Patch)
	}
	return 0
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	default:
		return 0
	}
}

type constraint struct {
	op string
	v  Version
}

// Constraints 是一组以空格分隔的约束，全部满足才成立。
type Constraints []constraint

// ParseConstraints 支持 >=、<=、>、<、= 与裸版本号。
func ParseConstraints(s string) (Constraints, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	fields := strings.Fields(s)
	out := make(Constraints, 0, len(fields))
	for _, f := range fields {
		op := "="
		switch {
		case strings.HasPrefix(f, ">="):
			op, f = ">=", f[2:]
		case strings.HasPrefix(f, "<="):
			op, f = "<=", f[2:]
		case strings.HasPrefix(f, ">"):
			op, f = ">", f[1:]
		case strings.HasPrefix(f, "<"):
			op, f = "<", f[1:]
		case strings.HasPrefix(f, "="):
			op, f = "=", f[1:]
		case strings.HasPrefix(f, "^"):
			// 简化：^1.2.3 等价于 >=1.2.3 <2.0.0
			base, err := Parse(f[1:])
			if err != nil {
				return nil, err
			}
			out = append(out, constraint{op: ">=", v: base})
			out = append(out, constraint{op: "<", v: Version{Major: base.Major + 1}})
			continue
		}
		v, err := Parse(f)
		if err != nil {
			return nil, err
		}
		out = append(out, constraint{op: op, v: v})
	}
	return out, nil
}

// Check 判断版本是否满足全部约束。
func (c Constraints) Check(v Version) bool {
	for _, item := range c {
		cmp := Compare(v, item.v)
		switch item.op {
		case ">=":
			if cmp < 0 {
				return false
			}
		case "<=":
			if cmp > 0 {
				return false
			}
		case ">":
			if cmp <= 0 {
				return false
			}
		case "<":
			if cmp >= 0 {
				return false
			}
		default:
			if cmp != 0 {
				return false
			}
		}
	}
	return true
}
