// Package cryptoutil 提供凭据加密与密钥派生能力。
package cryptoutil

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// KeySize 是 AES-256 的密钥长度。
const KeySize = 32

// ErrDecrypt 表示解密失败，调用方不应向用户暴露细节。
var ErrDecrypt = errors.New("凭据解密失败")

// Keyring 持有主密钥，提供 AES-256-GCM 加密能力。
type Keyring struct {
	primary []byte
	keyID   string
}

// LoadKeyring 按以下顺序加载主密钥：环境变量 → 密钥文件 → 自动生成。
func LoadKeyring(envName, keyFile string) (*Keyring, error) {
	if envName == "" {
		envName = "MWDEPLOY_MASTER_KEY"
	}
	if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
		key, err := decodeKey(v)
		if err != nil {
			return nil, fmt.Errorf("环境变量 %s 不是合法的 32 字节 base64 密钥: %w", envName, err)
		}
		return &Keyring{primary: key, keyID: "v1"}, nil
	}

	if keyFile == "" {
		keyFile = "./data/master.key"
	}
	if data, err := os.ReadFile(keyFile); err == nil {
		key, derr := decodeKey(strings.TrimSpace(string(data)))
		if derr != nil {
			return nil, fmt.Errorf("密钥文件 %s 内容非法: %w", keyFile, derr)
		}
		return &Keyring{primary: key, keyID: "v1"}, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("读取密钥文件失败: %w", err)
	}

	key := make([]byte, KeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("生成主密钥失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(keyFile), 0o700); err != nil {
		return nil, fmt.Errorf("创建密钥目录失败: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(key)
	if err := os.WriteFile(keyFile, []byte(encoded), 0o600); err != nil {
		return nil, fmt.Errorf("写入密钥文件失败: %w", err)
	}
	return &Keyring{primary: key, keyID: "v1"}, nil
}

func decodeKey(s string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		// 允许直接提供 32 字节原始密钥
		if len(s) == KeySize {
			return []byte(s), nil
		}
		return nil, err
	}
	if len(raw) != KeySize {
		return nil, fmt.Errorf("密钥长度必须为 %d 字节，当前 %d", KeySize, len(raw))
	}
	return raw, nil
}

// KeyID 返回当前主密钥版本标识。
func (k *Keyring) KeyID() string { return k.keyID }

// Encrypt 使用 AES-256-GCM 加密，输出 nonce||ciphertext||tag。
func (k *Keyring) Encrypt(plain []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(k.primary)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := gcm.Seal(nonce, nonce, plain, []byte(aad))
	return out, nil
}

// Decrypt 解密 Encrypt 的输出。
func (k *Keyring) Decrypt(data []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(k.primary)
	if err != nil {
		return nil, ErrDecrypt
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrDecrypt
	}
	if len(data) < gcm.NonceSize() {
		return nil, ErrDecrypt
	}
	nonce, ciphertext := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(aad))
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}

// DeriveKey 从主密钥派生出指定用途的子密钥（用于 JWT 等）。
func (k *Keyring) DeriveKey(label string) []byte {
	h := sha256.New()
	h.Write(k.primary)
	h.Write([]byte("|" + label))
	return h.Sum(nil)
}

// DeriveBase64 返回派生密钥的 base64 表示，便于写入配置。
func (k *Keyring) DeriveBase64(label string) string {
	return base64.StdEncoding.EncodeToString(k.DeriveKey(label))
}
