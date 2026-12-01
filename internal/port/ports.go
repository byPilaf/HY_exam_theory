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

// Principal 请求上下文中的标准用户身份。
type Principal struct {
	UserID     string   `json:"user_id"`
	ExternalID string   `json:"external_id,omitempty"`
	IdentityNo string   `json:"identity_no"`
	Name       string   `json:"name"`
	DeptName   string   `json:"dept_name"`
	Roles      []string `json:"roles"`
}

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
	Authenticate(c *gin.Context) (*Principal, error)
}

// AttemptResultEvent 交卷或作废后对外发布的成绩事件。
type AttemptResultEvent struct {
	EventType      string     `json:"event_type"` // submitted | voided
	ExamID         string     `json:"exam_id"`
	ExternalExamID string     `json:"external_exam_id,omitempty"`
	AttemptID      string     `json:"attempt_id"`
	ParticipantID  string     `json:"participant_id"`
	UserID         string     `json:"user_id"`
	ExternalUserID string     `json:"external_user_id,omitempty"`
	IdentityNo     string     `json:"identity_no"`
	Score          *float64   `json:"score,omitempty"`
	TotalScore     float64    `json:"total_score"`
	LevelCode      string     `json:"level_code"`
	SubmitAt       *time.Time `json:"submit_at,omitempty"`
	CallbackURL    string     `json:"callback_url,omitempty"`
}

// ResultSink 成绩通知端口：独立模式为 Noop，组件模式可接入 Webhook Outbox 或进程内回调。
type ResultSink interface {
	PublishAttemptResult(ctx context.Context, event AttemptResultEvent) error
}

// StoredFile 文件落盘结果。
type StoredFile struct {
	FileName string
	FileType string
	FileSize int64
	FilePath string
	FileHash string
}

// FileStore 文件存储端口：独立模式落本地磁盘，组件模式可替换为对象存储或宿主文件服务。
type FileStore interface {
	Save(ctx context.Context, subDir, originalName string, content io.Reader) (*StoredFile, error)
}
