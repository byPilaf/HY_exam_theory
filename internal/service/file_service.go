package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"exam-theory/internal/model"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"
)

const (
	// MaxUploadFileSize 单个上传文件允许的最大字节数（20MB）。
	MaxUploadFileSize = 20 << 20
	maxFileNameRunes  = 255
)

// allowedImageExts 通用文件上传允许的图片扩展名白名单（严格禁止 html/svg/js/txt 等非安全图片格式）。
var allowedImageExts = map[string]struct{}{
	".png":  {},
	".jpg":  {},
	".jpeg": {},
	".gif":  {},
	".bmp":  {},
	".webp": {},
}

// FileService 上传文件业务服务（支持按 SHA256 去重与持久化元数据）。
type FileService struct {
	files *repo.FileRepo // 文件元数据访问层
	store port.FileStore // 文件存储端口（本地磁盘/对象存储可替换）
}

// NewFileService 创建文件上传业务服务实例。
func NewFileService(files *repo.FileRepo, store port.FileStore) *FileService {
	return &FileService{files: files, store: store}
}

// FileDTO 对外返回的文件上传结果结构。
type FileDTO struct {
	FileID   string `json:"file_id"`   // 文件主键 UUID
	FileName string `json:"file_name"` // 原始文件名
	FileType string `json:"file_type"` // 文件扩展名（不含点）
	FileSize int64  `json:"file_size"` // 文件大小（字节）
	FilePath string `json:"file_path"` // 对外相对访问路径
	FileHash string `json:"file_hash"` // 文件内容 SHA256 哈希
	CreateAt string `json:"create_at"` // 上传时间（YYYY-MM-DD HH:mm:ss）
}

// ToFileDTO 将文件数据库模型转换为对外视图对象。
func ToFileDTO(f model.File) FileDTO {
	return FileDTO{
		FileID:   f.FileID,
		FileName: f.FileName,
		FileType: f.FileType,
		FileSize: f.FileSize,
		FilePath: f.FilePath,
		FileHash: f.FileHash,
		CreateAt: FormatTime(f.CreateAt),
	}
}

// Upload 校验并保存上传文件，若相同 SHA256 内容已存在则直接复用已有记录。
func (s *FileService) Upload(ctx context.Context, fileTip, originalName string, content []byte) (*FileDTO, error) {
	if len(content) == 0 {
		return nil, NewBizError("上传文件内容为空")
	}
	if len(content) > MaxUploadFileSize {
		return nil, NewBizError("上传文件大小不能超过 20MB")
	}
	originalName = strings.TrimSpace(filepath.Base(originalName))
	if originalName == "" || originalName == "." {
		return nil, NewBizError("上传文件名无效")
	}
	ext := strings.ToLower(filepath.Ext(originalName))
	if _, ok := allowedImageExts[ext]; !ok {
		return nil, NewBizError("仅支持上传 png/jpg/jpeg/gif/bmp/webp 格式图片")
	}
	if err := validateUploadedImageContent(ext, content); err != nil {
		return nil, err
	}
	originalName = truncateFileName(originalName, maxFileNameRunes)

	sum := sha256.Sum256(content)
	fileHash := hex.EncodeToString(sum[:])

	// 优先按 SHA256 去重复用，避免重复落盘与冗余元数据。
	if existed, err := s.files.GetByHash(ctx, fileHash); err == nil {
		dto := ToFileDTO(*existed)
		return &dto, nil
	} else if !repo.IsNotFound(err) {
		return nil, WrapBizError("查询历史文件记录失败", err)
	}

	subDir := sanitizeFileTip(fileTip)
	stored, err := s.store.Save(ctx, subDir, originalName, bytes.NewReader(content))
	if err != nil {
		return nil, WrapBizError("保存上传文件失败", err)
	}

	record := &model.File{
		FileName: stored.FileName,
		FileType: stored.FileType,
		FileSize: stored.FileSize,
		FilePath: stored.FilePath,
		FileHash: stored.FileHash,
	}
	if err := s.files.Create(ctx, record); err != nil {
		_ = s.store.Delete(ctx, stored.FilePath)
		return nil, WrapBizError("记录文件元数据失败", err)
	}
	dto := ToFileDTO(*record)
	return &dto, nil
}

// validateUploadedImageContent 校验上传图片字节流与声明扩展名是否真实一致，防止伪造后缀上传脚本。
func validateUploadedImageContent(ext string, content []byte) error {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif":
		_, format, err := image.DecodeConfig(bytes.NewReader(content))
		if err != nil {
			return NewBizError("上传图片内容无效或已损坏")
		}
		if ext == ".png" && format != "png" {
			return NewBizError("文件内容与 .png 扩展名不匹配")
		}
		if (ext == ".jpg" || ext == ".jpeg") && format != "jpeg" {
			return NewBizError("文件内容与 JPEG 扩展名不匹配")
		}
		if ext == ".gif" && format != "gif" {
			return NewBizError("文件内容与 .gif 扩展名不匹配")
		}
		return nil
	case ".bmp":
		if len(content) < 54 || content[0] != 'B' || content[1] != 'M' {
			return NewBizError("文件内容与 .bmp 扩展名不匹配")
		}
		dibSize := binary.LittleEndian.Uint32(content[14:18])
		if dibSize < 12 || dibSize > 124 {
			return NewBizError("无效的 BMP 图片头")
		}
		return nil
	case ".webp":
		if len(content) < 12 || string(content[:4]) != "RIFF" || string(content[8:12]) != "WEBP" {
			return NewBizError("文件内容与 .webp 扩展名不匹配")
		}
		return nil
	default:
		return NewBizError("不支持的文件类型")
	}
}

// truncateFileName 按最大字符数截断原始文件名并保留扩展名，避免超过数据库字段长度限制。
func truncateFileName(name string, maxRunes int) string {
	if utf8.RuneCountInString(name) <= maxRunes {
		return name
	}
	ext := filepath.Ext(name)
	extRunes := utf8.RuneCountInString(ext)
	if extRunes >= maxRunes {
		return string([]rune(name)[:maxRunes])
	}
	stem := strings.TrimSuffix(name, ext)
	keep := maxRunes - extRunes
	return string([]rune(stem)[:keep]) + ext
}

// sanitizeFileTip 清洗上传子目录提示名，仅保留字母、数字、下划线和连字符，防止路径穿越。
func sanitizeFileTip(tip string) string {
	tip = strings.TrimSpace(tip)
	if tip == "" {
		return "common"
	}
	var b strings.Builder
	for _, r := range tip {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	cleaned := b.String()
	if cleaned == "" {
		return "common"
	}
	if len(cleaned) > 64 {
		cleaned = cleaned[:64]
	}
	return cleaned
}
