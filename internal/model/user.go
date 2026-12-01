package model

import "time"

const (
	UserSourceLocal = "local"
	UserSourceHost  = "host"

	UserStatusDisabled = 0
	UserStatusActive   = 1
)

// User 人员主表（独立模式）兼组件镜像表（组件模式）。
// 所有非空字段保持值类型，不写 gorm:"default:..."，避免零值被忽略。
type User struct {
	UserID       string     `gorm:"column:user_id;primaryKey" json:"user_id"`
	Source       string     `gorm:"column:source" json:"source"`
	ExternalID   string     `gorm:"column:external_id" json:"external_id"`
	IdentityNo   string     `gorm:"column:identity_no" json:"identity_no"`
	Account      string     `gorm:"column:account" json:"account"`
	PasswordHash string     `gorm:"column:password_hash" json:"-"`
	Name         string     `gorm:"column:name" json:"name"`
	DeptName     string     `gorm:"column:dept_name" json:"dept_name"`
	Role         string     `gorm:"column:role" json:"role"` // admin | manager | examinee
	Status       int16      `gorm:"column:status" json:"status"`
	CreateAt     time.Time  `gorm:"column:create_at" json:"create_at"`
	UpdateAt     time.Time  `gorm:"column:update_at" json:"update_at"`
	DeleteAt     *time.Time `gorm:"column:delete_at" json:"-"`
}

func (User) TableName() string { return "exam_theory_user" }

// File 题图等上传文件元数据。
type File struct {
	FileID   string    `gorm:"column:file_id;primaryKey" json:"file_id"`
	FileName string    `gorm:"column:file_name" json:"file_name"`
	FileType string    `gorm:"column:file_type" json:"file_type"`
	FileSize int64     `gorm:"column:file_size" json:"file_size"`
	FilePath string    `gorm:"column:file_path" json:"file_path"`
	FileHash string    `gorm:"column:file_hash" json:"file_hash"`
	CreateAt time.Time `gorm:"column:create_at" json:"create_at"`
}

func (File) TableName() string { return "exam_theory_file" }
