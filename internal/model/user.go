package model

import "time"

const (
	UserSourceLocal = "local" // 本系统自建人员（独立模式）
	UserSourceHost  = "host"  // 外部宿主同步人员（组件模式）

	UserStatusDisabled int16 = 0 // 停用
	UserStatusActive   int16 = 1 // 正常

	RegisterStatusPending  int16 = 0 // 注册申请待审核
	RegisterStatusApproved int16 = 1 // 注册申请已通过
	RegisterStatusRejected int16 = 2 // 注册申请已驳回
)

// User 人员主表（独立模式）兼组件镜像表（组件模式）。
// 所有非空字段保持值类型，不写 gorm:"default:..."，避免零值被忽略。
type User struct {
	UserID       string     `gorm:"column:user_id;primaryKey" json:"user_id"` // 人员主键 UUID
	Source       string     `gorm:"column:source" json:"source"`              // 人员来源：local 本系统 / host 宿主同步
	ExternalID   string     `gorm:"column:external_id" json:"external_id"`    // 外部宿主系统用户 ID（独立模式为空）
	IdentityNo   string     `gorm:"column:identity_no" json:"identity_no"`    // 证件号/工号（跨系统唯一对齐键，统一大写）
	Account      string     `gorm:"column:account" json:"account"`            // 登录账号（独立模式使用）
	PasswordHash string     `gorm:"column:password_hash" json:"-"`            // bcrypt 密码哈希（组件模式可为空）
	Name         string     `gorm:"column:name" json:"name"`                  // 姓名
	DeptID       string     `gorm:"column:dept_id" json:"dept_id"`            // 所属部门 ID（关联 exam_theory_dept.dept_id，可为空）
	DeptName     string     `gorm:"column:dept_name" json:"dept_name"`        // 所属部门/单位名称（冗余快照，便于列表展示与组件模式解耦）
	Role         string     `gorm:"column:role" json:"role"`                  // 角色：admin 管理员 / manager 考务教员 / examinee 考生
	Status       int16      `gorm:"column:status" json:"status"`              // 账号状态：1 正常 / 0 停用
	TokenVersion int        `gorm:"column:token_version" json:"-"`            // 登录凭证版本号（改密/改角色/停用/删除时递增以立即失效旧 JWT）
	CreateAt     time.Time  `gorm:"column:create_at" json:"create_at"`        // 创建时间
	UpdateAt     time.Time  `gorm:"column:update_at" json:"update_at"`        // 更新时间
	DeleteAt     *time.Time `gorm:"column:delete_at" json:"-"`                // 软删除时间（为空表示未删除）
}

func (User) TableName() string { return "exam_theory_user" }

// UserRegister 自助注册申请表（审核通过后写入 exam_theory_user）。
type UserRegister struct {
	RegisterID    string     `gorm:"column:register_id;primaryKey" json:"register_id"` // 注册申请主键 UUID
	Account       string     `gorm:"column:account" json:"account"`                    // 申请登录账号
	IdentityNo    string     `gorm:"column:identity_no" json:"identity_no"`            // 申请证件号/工号（统一大写）
	PasswordHash  string     `gorm:"column:password_hash" json:"-"`                    // bcrypt 密码哈希
	Name          string     `gorm:"column:name" json:"name"`                          // 申请人姓名
	DeptID        string     `gorm:"column:dept_id" json:"dept_id"`                    // 申请所属部门 ID（关联 exam_theory_dept.dept_id）
	DeptName      string     `gorm:"column:dept_name" json:"dept_name"`                // 所属部门/单位名称
	Role          string     `gorm:"column:role" json:"role"`                          // 申请角色：examinee / manager
	AuditStatus   int16      `gorm:"column:audit_status" json:"audit_status"`          // 审核状态：0 待审核 / 1 已通过 / 2 已驳回
	AuditRemark   string     `gorm:"column:audit_remark" json:"audit_remark"`          // 审核备注/驳回原因
	AuditUserID   string     `gorm:"column:audit_user_id" json:"audit_user_id"`        // 审核人 ID
	AuditUserName string     `gorm:"column:audit_user_name" json:"audit_user_name"`    // 审核人姓名快照
	AuditAt       *time.Time `gorm:"column:audit_at" json:"audit_at,omitempty"`        // 审核时间
	CreatedUserID string     `gorm:"column:created_user_id" json:"created_user_id"`    // 审核通过后生成的正式人员 ID
	CreateAt      time.Time  `gorm:"column:create_at" json:"create_at"`                // 提交申请时间
	UpdateAt      time.Time  `gorm:"column:update_at" json:"update_at"`                // 更新时间
}

func (UserRegister) TableName() string { return "exam_theory_user_register" }

// File 题图等上传文件元数据表。
type File struct {
	FileID   string    `gorm:"column:file_id;primaryKey" json:"file_id"` // 文件主键 UUID
	FileName string    `gorm:"column:file_name" json:"file_name"`        // 原始文件名
	FileType string    `gorm:"column:file_type" json:"file_type"`        // 文件扩展名（不含点，如 png/jpg）
	FileSize int64     `gorm:"column:file_size" json:"file_size"`        // 文件大小（字节）
	FilePath string    `gorm:"column:file_path" json:"file_path"`        // 相对访问路径（如 /uploads/question/xxx.png）
	FileHash string    `gorm:"column:file_hash" json:"file_hash"`        // 文件内容 SHA256 哈希（用于去重）
	CreateAt time.Time `gorm:"column:create_at" json:"create_at"`        // 上传时间
}

func (File) TableName() string { return "exam_theory_file" }
