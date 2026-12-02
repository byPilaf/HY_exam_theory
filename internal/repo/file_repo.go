package repo

import (
	"context"
	"strings"
	"time"

	"exam-theory/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// FileRepo 上传文件元数据访问层（操作 exam_theory_file）。
type FileRepo struct {
	BaseRepo
}

// NewFileRepo 创建文件元数据 Repository 实例。
func NewFileRepo(base *gorm.DB) *FileRepo {
	return &FileRepo{BaseRepo: NewBaseRepo(base)}
}

// GetByID 按主键查询文件记录。
func (r *FileRepo) GetByID(ctx context.Context, fileID string) (*model.File, error) {
	var file model.File
	if err := r.DB(ctx).Where("file_id = ?", fileID).First(&file).Error; err != nil {
		return nil, err
	}
	return &file, nil
}

// GetByHash 按 SHA256 哈希查询已存在的文件记录（用于去重复用）。
func (r *FileRepo) GetByHash(ctx context.Context, fileHash string) (*model.File, error) {
	fileHash = strings.TrimSpace(fileHash)
	if fileHash == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var file model.File
	if err := r.DB(ctx).Where("file_hash = ?", fileHash).First(&file).Error; err != nil {
		return nil, err
	}
	return &file, nil
}

// Create 写入文件元数据记录，自动补全 UUID 与上传时间。
func (r *FileRepo) Create(ctx context.Context, file *model.File) error {
	if file.FileID == "" {
		file.FileID = uuid.NewString()
	}
	if file.CreateAt.IsZero() {
		file.CreateAt = time.Now()
	}
	return r.DB(ctx).Create(file).Error
}
