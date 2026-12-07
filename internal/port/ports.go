package port

import (
	"context"
	"io"
	"time"

	"github.com/gin-gonic/gin"
)

// 系统内统一收敛为三类角色，屏蔽外部宿主系统的角色差异。
const (
	RoleAdmin    = "admin"    // 系统管理员：人员/配置 + 全部考务权限
	RoleManager  = "manager"  // 考务/教员：题库、试卷、场次、二维码、监考收卷、作废、导出
	RoleExaminee = "examinee" // 考生：扫码/列表参加考试、理论练习、查看个人记录
)

// RoleName 返回系统角色编码对应的中文展示名称；未知角色返回原编码。
func RoleName(role string) string {
	switch role {
	case RoleAdmin:
		return "管理员"
	case RoleManager:
		return "考务教员"
	case RoleExaminee:
		return "考生"
	default:
		return role
	}
}

// Principal 请求上下文中的标准用户身份。
type Principal struct {
	UserID     string   `json:"user_id"`               // 本系统人员主键 UUID
	ExternalID string   `json:"external_id,omitempty"` // 外部宿主系统用户 ID
	IdentityNo string   `json:"identity_no"`           // 证件号/工号（跨系统对齐键）
	Name       string   `json:"name"`                  // 姓名
	DeptName   string   `json:"dept_name"`             // 所属部门/单位名称
	Roles      []string `json:"roles"`                 // 标准角色集合
}

// HasAnyRole 判断当前身份是否包含任意一个目标角色。
func (p Principal) HasAnyRole(targets ...string) bool {
	for _, role := range p.Roles {
		for _, target := range targets {
			if role == target {
				return true
			}
		}
	}
	return false
}

// Authenticator 认证端口：独立模式走本地 JWT，组件模式可切换为 SSO Ticket / 外部 JWT 互信。
type Authenticator interface {
	// Authenticate 从请求上下文解析并验证用户身份。
	Authenticate(c *gin.Context) (*Principal, error)
}

// AttemptResultEvent 交卷或作废后对外发布的成绩事件。
type AttemptResultEvent struct {
	EventType      string     `json:"event_type"`                 // 事件类型：submitted 交卷 / voided 作废
	ExamID         string     `json:"exam_id"`                    // 考核场次 ID
	ExternalExamID string     `json:"external_exam_id,omitempty"` // 外部宿主考核 ID
	AttemptID      string     `json:"attempt_id"`                 // 答卷 ID
	ParticipantID  string     `json:"participant_id"`             // 参试名单记录 ID
	UserID         string     `json:"user_id"`                    // 人员 ID
	ExternalUserID string     `json:"external_user_id,omitempty"` // 外部宿主考生 ID
	IdentityNo     string     `json:"identity_no"`                // 证件号/工号
	Score          *float64   `json:"score,omitempty"`            // 最终得分
	TotalScore     float64    `json:"total_score"`                // 试卷满分
	LevelCode      string     `json:"level_code"`                 // 评定等级代码
	SubmitAt       *time.Time `json:"submit_at,omitempty"`        // 交卷时间
	CallbackURL    string     `json:"callback_url,omitempty"`     // 宿主回调 Webhook 地址
}

// ResultSink 成绩通知端口：独立模式为 Noop，组件模式可接入 Webhook Outbox 或进程内回调。
type ResultSink interface {
	// PublishAttemptResult 发布答卷结算或作废事件。
	PublishAttemptResult(ctx context.Context, event AttemptResultEvent) error
}

// StoredFile 文件落盘后的元数据结果。
type StoredFile struct {
	FileName string // 原始文件名
	FileType string // 文件扩展名（不含点）
	FileSize int64  // 文件大小（字节）
	FilePath string // 对外相对访问路径
	FileHash string // 文件内容 SHA256 哈希
}

// FileStore 文件存储端口：独立模式落本地磁盘，组件模式可替换为对象存储或宿主文件服务。
type FileStore interface {
	// Save 保存上传文件到指定业务子目录并返回落盘元数据。
	Save(ctx context.Context, subDir, originalName string, content io.Reader) (*StoredFile, error)
	// Delete 删除已落盘文件（用于元数据写库失败回滚，文件不存在时视为成功）。
	Delete(ctx context.Context, filePath string) error
}
