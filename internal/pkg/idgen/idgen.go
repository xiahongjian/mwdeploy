// Package idgen 生成请求标识与随机后缀。
package idgen

import (
	"crypto/rand"
	"encoding/hex"
	"math/big"
)

const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

// RequestID 生成 16 位十六进制请求 ID。
func RequestID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "0000000000000000"
	}
	return hex.EncodeToString(b)
}

// RandomSuffix 生成指定长度的随机小写字母数字串。
func RandomSuffix(n int) string {
	if n <= 0 {
		n = 6
	}
	out := make([]byte, n)
	max := big.NewInt(int64(len(alphabet)))
	for i := 0; i < n; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			out[i] = 'x'
			continue
		}
		out[i] = alphabet[idx.Int64()]
	}
	return string(out)
}

// Token 生成 n 字节随机数据的十六进制串。
func Token(n int) string {
	if n <= 0 {
		n = 16
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}
