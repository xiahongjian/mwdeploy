package executor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/pkg/sftp"

	"github.com/mwdeploy/mwdeploy/internal/pkg/idgen"
)

// Upload 通过 SFTP 原子写入文件。
func (e *SSHExecutor) Upload(ctx context.Context, req UploadRequest) error {
	if req.Dst == "" {
		return fmt.Errorf("目标路径为空")
	}
	client, err := e.ensureClient(ctx)
	if err != nil {
		return err
	}
	sc, err := sftp.NewClient(client)
	if err != nil {
		return fmt.Errorf("%w: 打开 SFTP 通道失败: %v", ErrTransport, err)
	}
	defer sc.Close()

	if req.CreateDirs {
		dir := path.Dir(req.Dst)
		if dir != "" && dir != "/" {
			if err := sc.MkdirAll(dir); err != nil {
				return fmt.Errorf("创建远端目录 %s 失败: %w", dir, err)
			}
		}
	}

	tmp := req.Dst + ".tmp." + idgen.RandomSuffix(6)
	f, err := sc.Create(tmp)
	if err != nil {
		return fmt.Errorf("创建远端文件 %s 失败: %w", tmp, err)
	}
	if _, err := f.Write(req.Content); err != nil {
		_ = f.Close()
		_ = sc.Remove(tmp)
		return fmt.Errorf("写入远端文件失败: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = sc.Remove(tmp)
		return fmt.Errorf("关闭远端文件失败: %w", err)
	}

	if req.Mode != "" {
		if err := sc.Chmod(tmp, parseMode(req.Mode)); err != nil {
			_ = sc.Remove(tmp)
			return fmt.Errorf("设置权限 %s 失败: %w", req.Mode, err)
		}
	}
	if req.SHA256 != "" {
		sum := sha256.Sum256(req.Content)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimPrefix(req.SHA256, "sha256:")) {
			_ = sc.Remove(tmp)
			return fmt.Errorf("文件摘要不一致")
		}
	}
	if err := sc.Rename(tmp, req.Dst); err != nil {
		// 部分 SFTP 服务不支持覆盖式 Rename
		_ = sc.Remove(req.Dst)
		if err2 := sc.Rename(tmp, req.Dst); err2 != nil {
			_ = sc.Remove(tmp)
			return fmt.Errorf("替换远端文件失败: %w", err)
		}
	}
	if req.Owner != "" {
		if _, err := e.Run(ctx, Command{Cmd: "chown " + req.Owner + " " + shellQuote(req.Dst), Sudo: req.Sudo || e.target.User != "root"}); err != nil {
			return fmt.Errorf("设置属主失败: %w", err)
		}
	}
	return nil
}

// Download 读取远端文件（最多 maxBytes）。
func (e *SSHExecutor) Download(ctx context.Context, p string, maxBytes int64) ([]byte, error) {
	client, err := e.ensureClient(ctx)
	if err != nil {
		return nil, err
	}
	sc, err := sftp.NewClient(client)
	if err != nil {
		return nil, fmt.Errorf("%w: 打开 SFTP 通道失败: %v", ErrTransport, err)
	}
	defer sc.Close()

	f, err := sc.Open(p)
	if err != nil {
		return nil, fmt.Errorf("打开远端文件 %s 失败: %w", p, err)
	}
	defer f.Close()

	limit := maxBytes
	if limit <= 0 {
		limit = 10 << 20
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil, fmt.Errorf("读取远端文件失败: %w", err)
	}
	return data, nil
}

func parseMode(mode string) os.FileMode {
	var m uint32
	for _, ch := range strings.TrimSpace(mode) {
		if ch < '0' || ch > '7' {
			return 0o644
		}
		m = m*8 + uint32(ch-'0')
	}
	if m == 0 {
		return 0o644
	}
	return os.FileMode(m)
}
