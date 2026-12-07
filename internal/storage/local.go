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
	ext := sanitizeExt(filepath.Ext(originalName))
	safeSubDir := sanitizeSubDir(subDir)

	absBase, err := filepath.Abs(s.baseDir)
	if err != nil {
		return nil, fmt.Errorf("解析存储根目录失败: %w", err)
	}
	targetDir := filepath.Join(absBase, filepath.FromSlash(safeSubDir))
	if err := ensureInsideBase(absBase, targetDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建上传目录失败: %w", err)
	}

	fileName := uuid.NewString() + ext
	diskPath := filepath.Join(targetDir, fileName)
	if err := ensureInsideBase(absBase, diskPath); err != nil {
		return nil, err
	}

	dst, err := os.Create(diskPath)
	if err != nil {
		return nil, fmt.Errorf("创建目标文件失败: %w", err)
	}

	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(dst, hasher), content)
	closeErr := dst.Close()
	if copyErr != nil {
		_ = os.Remove(diskPath)
		return nil, fmt.Errorf("写入文件失败: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(diskPath)
		return nil, fmt.Errorf("关闭目标文件失败: %w", closeErr)
	}

	relPath := path.Join(s.publicPrefix, safeSubDir, fileName)
	return &port.StoredFile{
		FileName: originalName,
		FileType: strings.TrimPrefix(ext, "."),
		FileSize: written,
		FilePath: relPath,
		FileHash: hex.EncodeToString(hasher.Sum(nil)),
	}, nil
}

// Delete 删除位于存储根目录内的已落盘文件（文件不存在时忽略）。
func (s *LocalFileStore) Delete(_ context.Context, filePath string) error {
	trimmed := strings.TrimSpace(filePath)
	if trimmed == "" {
		return nil
	}
	rel := strings.TrimPrefix(trimmed, s.publicPrefix)
	rel = strings.TrimLeft(rel, "/")
	if rel == "" {
		return nil
	}
	absBase, err := filepath.Abs(s.baseDir)
	if err != nil {
		return fmt.Errorf("解析存储根目录失败: %w", err)
	}
	diskPath := filepath.Join(absBase, filepath.FromSlash(rel))
	if err := ensureInsideBase(absBase, diskPath); err != nil {
		return err
	}
	if err := os.Remove(diskPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("删除文件失败: %w", err)
	}
	return nil
}

// sanitizeSubDir 清洗子目录路径，防止绝对路径、盘符前缀及 .. 目录穿越。
func sanitizeSubDir(subDir string) string {
	raw := strings.ReplaceAll(strings.TrimSpace(subDir), "\\", "/")
	if raw == "" || strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) || filepath.VolumeName(raw) != "" {
		return "misc"
	}
	parts := strings.Split(raw, "/")
	cleanParts := make([]string, 0, len(parts))
	for _, seg := range parts {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." || seg == ".." {
			return "misc"
		}
		for _, r := range seg {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
				return "misc"
			}
		}
		cleanParts = append(cleanParts, seg)
	}
	if len(cleanParts) == 0 {
		return "misc"
	}
	return strings.Join(cleanParts, "/")
}

// sanitizeExt 清洗文件扩展名，仅保留合法 ASCII 字母与数字并限制最大长度。
func sanitizeExt(ext string) string {
	ext = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ext)), ".")
	if ext == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range ext {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			if b.Len() >= 16 {
				break
			}
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "." + b.String()
}

// ensureInsideBase 校验目标路径严格位于存储根目录内，防止目录穿越。
func ensureInsideBase(absBase, target string) error {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("解析目标路径失败: %w", err)
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil {
		return fmt.Errorf("校验存储路径失败: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("非法存储路径")
	}
	return nil
}
