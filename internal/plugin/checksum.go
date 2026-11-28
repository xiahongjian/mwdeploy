package plugin

import (
	"bufio"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// VerifyChecksums 校验 checksums.txt 中记录的全部文件。
func VerifyChecksums(root string) []Issue {
	var issues []Issue
	sumPath := filepath.Join(root, "checksums.txt")
	f, err := os.Open(sumPath)
	if err != nil {
		issues = append(issues, Issue{
			Path:     "checksums.txt",
			Message:  "文件不存在，无法校验插件完整性",
			Severity: SeverityWarning,
		})
		return issues
	}
	defer f.Close()

	listed := map[string]bool{}
	scanner := bufio.NewScanner(f)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "  ", 2)
		if len(parts) != 2 {
			issues = append(issues, Issue{
				Path:     "checksums.txt",
				Message:  fmt.Sprintf("第 %d 行格式非法，应为 <sha256>  <路径>", lineNo),
				Severity: SeverityError,
			})
			continue
		}
		want, rel := strings.ToLower(parts[0]), parts[1]
		listed[rel] = true
		full := filepath.Join(root, filepath.FromSlash(rel))
		data, rerr := os.ReadFile(full)
		if rerr != nil {
			issues = append(issues, Issue{
				Path:     rel,
				Message:  "清单中声明的文件不存在",
				Severity: SeverityError,
			})
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != want {
			issues = append(issues, Issue{
				Path:     rel,
				Message:  "文件摘要与 checksums.txt 不一致",
				Severity: SeverityError,
			})
		}
	}
	if err := scanner.Err(); err != nil {
		issues = append(issues, Issue{Path: "checksums.txt", Message: err.Error(), Severity: SeverityError})
	}

	// 检查是否有未登记的文件（忽略 checksums 与签名本身）
	var unlisted []string
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel == "checksums.txt" || rel == "checksums.txt.sig" {
			return nil
		}
		if !listed[rel] {
			unlisted = append(unlisted, rel)
		}
		return nil
	})
	if len(unlisted) > 0 {
		sort.Strings(unlisted)
		issues = append(issues, Issue{
			Path:     "checksums.txt",
			Message:  "以下文件未登记摘要: " + strings.Join(unlisted, ", "),
			Severity: SeverityWarning,
		})
	}
	return issues
}

// VerifySignature 用 Ed25519 公钥校验 checksums.txt.sig。
func VerifySignature(root, publicKeyFile string) error {
	sigPath := filepath.Join(root, "checksums.txt.sig")
	sigData, err := os.ReadFile(sigPath)
	if err != nil {
		return fmt.Errorf("读取签名文件失败: %w", err)
	}
	pubData, err := os.ReadFile(publicKeyFile)
	if err != nil {
		return fmt.Errorf("读取公钥失败: %w", err)
	}
	keyText := strings.TrimSpace(string(pubData))
	keyText = strings.TrimPrefix(keyText, "ed25519:")
	keyBytes, err := base64.StdEncoding.DecodeString(keyText)
	if err != nil || len(keyBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("公钥格式非法，需为 base64 编码的 32 字节 Ed25519 公钥")
	}
	sumPath := filepath.Join(root, "checksums.txt")
	payload, err := os.ReadFile(sumPath)
	if err != nil {
		return fmt.Errorf("读取 checksums.txt 失败: %w", err)
	}
	sigText := strings.TrimSpace(string(sigData))
	sigText = strings.TrimPrefix(sigText, "ed25519:")
	sig, err := base64.StdEncoding.DecodeString(sigText)
	if err != nil {
		return fmt.Errorf("签名内容不是合法 base64")
	}
	if !ed25519.Verify(ed25519.PublicKey(keyBytes), payload, sig) {
		return fmt.Errorf("签名校验失败")
	}
	return nil
}
