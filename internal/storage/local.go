package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"exam-theory/internal/port"

	"github.com/google/uuid"
)

// LocalFileStore 独立模式默认本地磁盘存储实现。
type LocalFileStore struct {
	baseDir      string // 磁盘存储根目录
	publicPrefix string // 对外静态访问前缀
}

// NewLocalFileStore 创建本地文件存储器实例。
func NewLocalFileStore(baseDir, publicPrefix string) *LocalFileStore {
	return &LocalFileStore{
		baseDir:      baseDir,
		publicPrefix: strings.TrimRight(publicPrefix, "/"),
	}
}

// Save 将上传文件流写入本地子目录，同时计算文件大小与 SHA256 哈希。
func (s *LocalFileStore) Save(_ context.Context, subDir, originalName string, content io.Reader) (*port.StoredFile, error) {
	ext := strings.ToLower(filepath.Ext(originalName))
	safeSubDir := filepath.Clean(strings.TrimSpace(subDir))
	if safeSubDir == "." || strings.HasPrefix(safeSubDir, "..") {
		safeSubDir = "misc"
	}
	targetDir := filepath.Join(s.baseDir, safeSubDir)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建上传目录失败: %w", err)
	}
	fileName := uuid.NewString() + ext
	diskPath := filepath.Join(targetDir, fileName)

	dst, err := os.Create(diskPath)
	if err != nil {
		return nil, fmt.Errorf("创建目标文件失败: %w", err)
	}
	defer dst.Close()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(dst, hasher), content)
	if err != nil {
		_ = os.Remove(diskPath)
		return nil, fmt.Errorf("写入文件失败: %w", err)
	}

	relPath := path.Join(s.publicPrefix, filepath.ToSlash(safeSubDir), fileName)
	return &port.StoredFile{
		FileName: originalName,
		FileType: strings.TrimPrefix(ext, "."),
		FileSize: written,
		FilePath: relPath,
		FileHash: hex.EncodeToString(hasher.Sum(nil)),
	}, nil
}
