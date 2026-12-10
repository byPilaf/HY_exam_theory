package service

import (
	"context"
	crand "crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"exam-theory/internal/db"
	"exam-theory/internal/idgen"
	"exam-theory/internal/model"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
	qrcode "github.com/skip2/go-qrcode"
	"gorm.io/gorm"
)

const (
	entryCodeLength   = 12                                 // 考核扫码入口短码长度
	entryCodeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ" // 去除易混淆字符（0/O/1/I）的短码字符集
	defaultQRCodeSize = 256                                // 默认二维码图片边长（像素）
	minQRCodeSize     = 128                                // 最小二维码图片边长
	maxQRCodeSize     = 1024                               // 最大二维码图片边长
)

// TheoryExamService 简化版考核场次、二维码与考生名单业务服务。
// 考生名单快照增删查与 Excel 导入拆分在同包的 theory_exam_participant_service.go。
type TheoryExamService struct {
	tx            db.TxManager              // 统一事务管理器
	exams         *repo.ExamRepo            // 考核场次仓储
	participants  *repo.ExamParticipantRepo // 考生名单快照仓储
	papers        *repo.PaperRepo           // 试卷模板仓储
	banks         *repo.BankRepo            // 题库仓储
	knowledges    *repo.KnowledgeRepo       // 知识点仓储
	questions     *repo.QuestionRepo        // 试题仓储
	files         *repo.FileRepo            // 文件元数据仓储
	users         *repo.UserRepo            // 人员主表仓储
	paperService  *TheoryPaperService       // 试卷业务服务（复用试卷定义组装）
	publicBaseURL string                    // 默认对外访问根地址（用于生成扫码链接）
}

// NewTheoryExamService 创建考核场次业务服务实例。
func NewTheoryExamService(
	tx db.TxManager,
	exams *repo.ExamRepo,
	participants *repo.ExamParticipantRepo,
	papers *repo.PaperRepo,
	banks *repo.BankRepo,
	knowledges *repo.KnowledgeRepo,
	questions *repo.QuestionRepo,
	files *repo.FileRepo,
	users *repo.UserRepo,
	paperService *TheoryPaperService,
	publicBaseURL string,
) *TheoryExamService {
	return &TheoryExamService{
		tx:            tx,
		exams:         exams,
		participants:  participants,
		papers:        papers,
		banks:         banks,
		knowledges:    knowledges,
		questions:     questions,
		files:         files,
		users:         users,
		paperService:  paperService,
		publicBaseURL: strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"),
	}
}

// ---------- 请求入参 ----------

// ExamSaveInput 新增或编辑考核场次请求入参。
type ExamSaveInput struct {
	ExamID         string `json:"exam_id"`          // 考核场次 ID（编辑时必填）
	Title          string `json:"title"`            // 考核名称（必填，不超过 120 字）
	Description    string `json:"description"`      // 考核说明/考场须知（选填，不超过 1000 字）
	PaperID        string `json:"paper_id"`         // 绑定的源试卷 ID（必填；已有有效答卷时不可更换）
	AccessMode     string `json:"access_mode"`      // 准入模式：whitelist（默认，仅名单内）/ open（扫码即考）
	ShowJudgeMode  string `json:"show_judge_mode"`  // 交卷后逐题对错与得分展示策略：after_end（默认，考核结束/关闭后）/ immediate（交卷后立即）/ never（不展示）
	ShowAnswerMode string `json:"show_answer_mode"` // 交卷后标准答案与解析展示策略：after_end（默认，考核结束/关闭后）/ immediate（交卷后立即）/ never（不展示）
	StartAt        string `json:"start_at"`         // 考核开始时间（YYYY-MM-DD HH:mm:ss，空表示不限）
	EndAt          string `json:"end_at"`           // 考核截止时间（YYYY-MM-DD HH:mm:ss，空表示不限）
	IsOpen         *bool  `json:"is_open"`          // 是否开放答题（新增默认 true，编辑不传则保持原值）
}

// ExamListInput 考核场次分页查询请求入参。
type ExamListInput struct {
	Keyword    string `json:"keyword"`     // 关键字（匹配考核名称、说明、入口短码）
	PaperID    string `json:"paper_id"`    // 绑定试卷 ID 筛选
	AccessMode string `json:"access_mode"` // 准入模式筛选：whitelist / open
	IsOpen     *bool  `json:"is_open"`     // 开放状态筛选（nil 表示不限）
	Page       int    `json:"page"`        // 页码（从 1 开始）
	PageSize   int    `json:"page_size"`   // 每页条数
}

// ExamQRCodeInput 获取考核扫码二维码请求入参。
type ExamQRCodeInput struct {
	ExamID   string `json:"exam_id"`   // 考核场次 ID（必填）
	BaseURL  string `json:"base_url"`  // 可选前端访问根地址（如 https://exam.example.com），未传则回退配置或请求 Host
	JoinPath string `json:"join_path"` // 可选前端入口路径（默认 /exam/join，自动拼接 ?entry_code=<短码>）
	Size     int    `json:"size"`      // 可选二维码 PNG 边长像素（默认 256，范围 128~1024）
}

// ---------- 响应 DTO ----------

// ExamPaperSummaryDTO 考核内冻结试卷的摘要信息（来自 paper_snapshot）。
type ExamPaperSummaryDTO struct {
	PaperID             string  `json:"paper_id"`              // 源试卷 ID
	PaperName           string  `json:"paper_name"`            // 冻结的试卷名称
	PaperDetail         string  `json:"paper_detail"`          // 冻结的试卷说明
	BankID              string  `json:"bank_id"`               // 来源题库 ID
	TotalScore          float64 `json:"total_score"`           // 满分分值
	GradeScale          int     `json:"grade_scale"`           // 评定制代码（4 四级制 / 2 两级制）
	GradeScaleName      string  `json:"grade_scale_name"`      // 评定制中文名称
	ExcellentScore      float64 `json:"excellent_score"`       // 优秀分数线
	GoodScore           float64 `json:"good_score"`            // 良好分数线
	PassScore           float64 `json:"pass_score"`            // 及格/合格分数线
	DurationSeconds     int     `json:"duration_seconds"`      // 答题时长（秒，0 表示不限时）
	PaperMode           int     `json:"paper_mode"`            // 组卷模式代码（1 固定卷 / 2 随机卷）
	PaperModeName       string  `json:"paper_mode_name"`       // 组卷模式中文名称
	QuestionCount       int     `json:"question_count"`        // 单份试卷题量
	FrozenQuestionCount int     `json:"frozen_question_count"` // 冻结题池中的题目总数
}

// ExamDTO 考核场次列表与详情返回结构。
type ExamDTO struct {
	ExamID             string              `json:"exam_id"`               // 考核场次主键 UUID
	Title              string              `json:"title"`                 // 考核名称
	Description        string              `json:"description"`           // 考核说明
	PaperID            string              `json:"paper_id"`              // 绑定的源试卷 ID
	PaperName          string              `json:"paper_name"`            // 冻结试卷名称（便捷展示字段）
	PaperMode          int                 `json:"paper_mode"`            // 冻结试卷组卷模式
	PaperModeName      string              `json:"paper_mode_name"`       // 冻结试卷组卷模式中文名
	TotalScore         float64             `json:"total_score"`           // 冻结试卷满分
	DurationSeconds    int                 `json:"duration_seconds"`      // 冻结试卷时长（秒）
	QuestionCount      int                 `json:"question_count"`        // 冻结试卷题量
	EntryCode          string              `json:"entry_code"`            // 扫码入口唯一短码
	JoinPath           string              `json:"join_path"`             // 前端扫码直达相对路由（/#/exam/join/<entry_code>）
	AccessMode         string              `json:"access_mode"`           // 准入模式：whitelist / open
	AccessModeName     string              `json:"access_mode_name"`      // 准入模式中文名称
	ShowJudgeMode      string              `json:"show_judge_mode"`       // 交卷后逐题对错与得分展示策略：never / immediate / after_end
	ShowJudgeModeName  string              `json:"show_judge_mode_name"`  // 逐题对错与得分展示策略中文名称
	ShowAnswerMode     string              `json:"show_answer_mode"`      // 交卷后标准答案与解析展示策略：never / immediate / after_end
	ShowAnswerModeName string              `json:"show_answer_mode_name"` // 标准答案与解析展示策略中文名称
	StartAt            string              `json:"start_at"`              // 开始时间（为空表示不限）
	EndAt              string              `json:"end_at"`                // 截止时间（为空表示不限）
	IsOpen             bool                `json:"is_open"`               // 是否开放答题
	ParticipantCount   int                 `json:"participant_count"`     // 本场考生名单人数
	RunningCount       int                 `json:"running_count"`         // 进行中答卷数
	SubmittedCount     int                 `json:"submitted_count"`       // 已交卷答卷数
	CanChangePaper     bool                `json:"can_change_paper"`      // 当前是否允许更换试卷/删除（无进行中与已交卷答卷）
	PaperSummary       ExamPaperSummaryDTO `json:"paper_summary"`         // 冻结试卷完整摘要
	CreateAt           string              `json:"create_at"`             // 创建时间
	UpdateAt           string              `json:"update_at"`             // 更新时间
}

// ExamQRCodeDTO 考核扫码二维码返回结构。
type ExamQRCodeDTO struct {
	ExamID       string `json:"exam_id"`       // 考核场次主键 UUID
	Title        string `json:"title"`         // 考核名称
	EntryCode    string `json:"entry_code"`    // 当前有效的扫码入口短码
	JoinPath     string `json:"join_path"`     // 前端相对路由（/#/exam/join/<entry_code>）
	JoinURL      string `json:"join_url"`      // 完整扫码直达链接
	Size         int    `json:"size"`          // 二维码 PNG 边长（像素）
	QRCodeBase64 string `json:"qrcode_base64"` // 二维码 PNG Data URI（data:image/png;base64,...）
}

// ---------- 业务方法 ----------

// CreateExam 新增考核场次：事务内直绑试卷、冻结试卷与题池快照并生成唯一入口短码。
func (s *TheoryExamService) CreateExam(ctx context.Context, in ExamSaveInput) (*ExamDTO, error) {
	validated, err := validateExamSaveInput(in, false)
	if err != nil {
		return nil, err
	}

	// 事务外预先构建冻结试卷快照（全库加载试题 + 二分图校验 + 序列化），缩短事务持锁时间。
	snapshotJSON, err := s.buildFrozenPaperSnapshot(ctx, validated.PaperID)
	if err != nil {
		return nil, err
	}

	var created model.Exam
	err = s.tx.InTx(ctx, func(txCtx context.Context) error {
		exists, err := s.exams.ExistsByTitle(txCtx, validated.Title, "")
		if err != nil {
			return WrapBizError("校验考核名称唯一性失败", err)
		}
		if exists {
			return NewBizError(fmt.Sprintf("考核名称 %q 已存在", validated.Title))
		}

		entryCode, err := s.allocateUniqueEntryCode(txCtx, "")
		if err != nil {
			return err
		}

		isOpen, autoOpenDone := resolveExamOpenOnCreate(validated.StartAt, validated.EndAt, validated.IsOpen, time.Now())

		created = model.Exam{
			ExamID:         idgen.New(),
			Title:          validated.Title,
			Description:    validated.Description,
			PaperID:        validated.PaperID,
			PaperSnapshot:  snapshotJSON,
			EntryCode:      entryCode,
			AccessMode:     validated.AccessMode,
			ShowJudgeMode:  validated.ShowJudgeMode,
			ShowAnswerMode: validated.ShowAnswerMode,
			StartAt:        validated.StartAt,
			EndAt:          validated.EndAt,
			IsOpen:         isOpen,
			AutoOpenDone:   autoOpenDone,
		}
		if err := s.exams.Create(txCtx, &created); err != nil {
			return WrapBizError("创建考核场次失败", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	dto := toExamDTO(created, 0, repo.ExamAttemptStats{})
	return &dto, nil
}

// UpdateExam 编辑考核场次；若已有进行中或已交卷答卷，禁止更换绑定试卷。
func (s *TheoryExamService) UpdateExam(ctx context.Context, in ExamSaveInput) (*ExamDTO, error) {
	validated, err := validateExamSaveInput(in, true)
	if err != nil {
		return nil, err
	}

	// 若更换了绑定试卷，先在事务外预构建快照，减少持有 exam 行锁的时间。
	var prebuiltSnapshot string
	if curExam, err := s.exams.GetByID(ctx, validated.ExamID); err == nil && validated.PaperID != curExam.PaperID {
		prebuiltSnapshot, err = s.buildFrozenPaperSnapshot(ctx, validated.PaperID)
		if err != nil {
			return nil, err
		}
	}

	err = s.tx.InTx(ctx, func(txCtx context.Context) error {
		exam, err := s.exams.GetByIDForUpdate(txCtx, validated.ExamID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("考核场次不存在或已删除")
			}
			return WrapBizError("锁定考核场次失败", err)
		}

		exists, err := s.exams.ExistsByTitle(txCtx, validated.Title, exam.ExamID)
		if err != nil {
			return WrapBizError("校验考核名称唯一性失败", err)
		}
		if exists {
			return NewBizError(fmt.Sprintf("考核名称 %q 已存在", validated.Title))
		}

		snapshotJSON := exam.PaperSnapshot
		if validated.PaperID != exam.PaperID {
			activeCnt, err := s.exams.CountActiveAttempts(txCtx, exam.ExamID)
			if err != nil {
				return WrapBizError("校验考核答卷状态失败", err)
			}
			if activeCnt > 0 {
				return NewBizError("本场考核已有进行中或已交卷的答卷，禁止更换试卷")
			}
			if prebuiltSnapshot != "" {
				snapshotJSON = prebuiltSnapshot
			} else {
				snapshotJSON, err = s.buildFrozenPaperSnapshot(txCtx, validated.PaperID)
				if err != nil {
					return err
				}
			}
		}

		isOpen, autoOpenDone := resolveExamOpenOnUpdate(exam, validated.StartAt, validated.EndAt, validated.IsOpen, time.Now())

		exam.Title = validated.Title
		exam.Description = validated.Description
		exam.PaperID = validated.PaperID
		exam.PaperSnapshot = snapshotJSON
		exam.AccessMode = validated.AccessMode
		if validated.ShowJudgeMode != "" {
			exam.ShowJudgeMode = validated.ShowJudgeMode
		} else if strings.TrimSpace(exam.ShowJudgeMode) == "" {
			exam.ShowJudgeMode = model.RevealModeAfterEnd
		}
		if validated.ShowAnswerMode != "" {
			exam.ShowAnswerMode = validated.ShowAnswerMode
		} else if strings.TrimSpace(exam.ShowAnswerMode) == "" {
			exam.ShowAnswerMode = model.RevealModeAfterEnd
		}
		exam.StartAt = validated.StartAt
		exam.EndAt = validated.EndAt
		exam.IsOpen = isOpen
		exam.AutoOpenDone = autoOpenDone

		if err := s.exams.Update(txCtx, exam); err != nil {
			return WrapBizError("更新考核场次失败", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return s.ExamInfo(ctx, validated.ExamID)
}

// DeleteExam 软删除考核场次；若已有进行中或已交卷答卷则禁止删除。
func (s *TheoryExamService) DeleteExam(ctx context.Context, examID string) error {
	examID = strings.TrimSpace(examID)
	if examID == "" {
		return NewBizError("请提供考核场次 ID")
	}
	return s.tx.InTx(ctx, func(txCtx context.Context) error {
		exam, err := s.exams.GetByIDForUpdate(txCtx, examID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("考核场次不存在或已删除")
			}
			return WrapBizError("锁定考核场次失败", err)
		}
		activeCnt, err := s.exams.CountActiveAttempts(txCtx, exam.ExamID)
		if err != nil {
			return WrapBizError("校验考核答卷状态失败", err)
		}
		if activeCnt > 0 {
			return NewBizError("本场考核已有进行中或已交卷的答卷，禁止删除")
		}
		if err := s.exams.SoftDelete(txCtx, exam.ExamID); err != nil {
			return WrapBizError("删除考核场次失败", err)
		}
		return nil
	})
}

// ListExams 分页查询考核场次列表，并批量补齐人数与答卷统计。
func (s *TheoryExamService) ListExams(ctx context.Context, in ExamListInput) (*repo.PageResult[ExamDTO], error) {
	accessMode := strings.TrimSpace(in.AccessMode)
	if accessMode != "" && accessMode != model.AccessModeWhitelist && accessMode != model.AccessModeOpen {
		return nil, NewBizError("准入模式筛选值不合法（仅支持 whitelist 或 open）")
	}
	res, err := s.exams.List(ctx, repo.ExamListFilter{
		PageQuery:  repo.PageQuery{Page: in.Page, PageSize: in.PageSize},
		Keyword:    in.Keyword,
		PaperID:    in.PaperID,
		AccessMode: accessMode,
		IsOpen:     in.IsOpen,
	})
	if err != nil {
		return nil, WrapBizError("查询考核场次列表失败", err)
	}

	examIDs := make([]string, 0, len(res.List))
	for _, item := range res.List {
		examIDs = append(examIDs, item.ExamID)
	}
	participantCounts, err := s.exams.CountParticipantsByExams(ctx, examIDs)
	if err != nil {
		return nil, WrapBizError("统计考核考生人数失败", err)
	}
	attemptStats, err := s.exams.CountAttemptsByExams(ctx, examIDs)
	if err != nil {
		return nil, WrapBizError("统计考核答卷数失败", err)
	}

	dtos := make([]ExamDTO, 0, len(res.List))
	for _, item := range res.List {
		dtos = append(dtos, toExamDTO(item, participantCounts[item.ExamID], attemptStats[item.ExamID]))
	}
	return &repo.PageResult[ExamDTO]{
		List:     dtos,
		Total:    res.Total,
		Page:     res.Page,
		PageSize: res.PageSize,
	}, nil
}

// ExamInfo 查询单场考核的完整详情（含冻结试卷摘要、名单人数与答卷统计）。
func (s *TheoryExamService) ExamInfo(ctx context.Context, examID string) (*ExamDTO, error) {
	examID = strings.TrimSpace(examID)
	if examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}
	exam, err := s.exams.GetByID(ctx, examID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("考核场次不存在或已删除")
		}
		return nil, WrapBizError("查询考核场次失败", err)
	}
	participantCounts, err := s.exams.CountParticipantsByExams(ctx, []string{exam.ExamID})
	if err != nil {
		return nil, WrapBizError("统计考核考生人数失败", err)
	}
	attemptStats, err := s.exams.CountAttemptsByExams(ctx, []string{exam.ExamID})
	if err != nil {
		return nil, WrapBizError("统计考核答卷数失败", err)
	}
	dto := toExamDTO(*exam, participantCounts[exam.ExamID], attemptStats[exam.ExamID])
	return &dto, nil
}

// SetExamOpen 切换考核场次的开放答题开关。
func (s *TheoryExamService) SetExamOpen(ctx context.Context, examID string, isOpen bool) (*ExamDTO, error) {
	examID = strings.TrimSpace(examID)
	if examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		if _, err := s.exams.GetByIDForUpdate(txCtx, examID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("考核场次不存在或已删除")
			}
			return WrapBizError("锁定考核场次失败", err)
		}
		if err := s.exams.UpdateOpen(txCtx, examID, isOpen); err != nil {
			return WrapBizError("更新考核开放状态失败", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.ExamInfo(ctx, examID)
}

// RefreshEntryCode 重新生成唯一的扫码入口短码，旧二维码立即失效。
func (s *TheoryExamService) RefreshEntryCode(ctx context.Context, examID string) (*ExamDTO, error) {
	examID = strings.TrimSpace(examID)
	if examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		exam, err := s.exams.GetByIDForUpdate(txCtx, examID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("考核场次不存在或已删除")
			}
			return WrapBizError("锁定考核场次失败", err)
		}
		newCode, err := s.allocateUniqueEntryCode(txCtx, exam.EntryCode)
		if err != nil {
			return err
		}
		if err := s.exams.UpdateEntryCode(txCtx, exam.ExamID, newCode); err != nil {
			return WrapBizError("刷新扫码入口短码失败", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.ExamInfo(ctx, examID)
}

// GetExamQRCode 生成考核场次的扫码直达链接与 PNG Base64 二维码。
func (s *TheoryExamService) GetExamQRCode(ctx context.Context, in ExamQRCodeInput, fallbackBaseURL string) (*ExamQRCodeDTO, error) {
	examID := strings.TrimSpace(in.ExamID)
	if examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}
	exam, err := s.exams.GetByID(ctx, examID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("考核场次不存在或已删除")
		}
		return nil, WrapBizError("查询考核场次失败", err)
	}

	size := normalizeQRCodeSize(in.Size)
	joinPath := examJoinPathWithRoute(in.JoinPath, exam.EntryCode)
	joinURL := s.resolveExamJoinURL(in.BaseURL, fallbackBaseURL, in.JoinPath, exam.EntryCode)

	pngBytes, err := encodeQRCodePNG(joinURL, size)
	if err != nil {
		return nil, WrapBizError("生成二维码图片失败", err)
	}
	return &ExamQRCodeDTO{
		ExamID:       exam.ExamID,
		Title:        exam.Title,
		EntryCode:    exam.EntryCode,
		JoinPath:     joinPath,
		JoinURL:      joinURL,
		Size:         size,
		QRCodeBase64: "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes),
	}, nil
}

// BuildExamQRCodePNG 生成考核场次二维码的原始 PNG 字节（供直接图片预览或下载）。
func (s *TheoryExamService) BuildExamQRCodePNG(ctx context.Context, examID, baseURL, fallbackBaseURL, joinRoute string, size int) ([]byte, string, error) {
	examID = strings.TrimSpace(examID)
	if examID == "" {
		return nil, "", NewBizError("请提供考核场次 ID")
	}
	exam, err := s.exams.GetByID(ctx, examID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", NewBizError("考核场次不存在或已删除")
		}
		return nil, "", WrapBizError("查询考核场次失败", err)
	}
	joinURL := s.resolveExamJoinURL(baseURL, fallbackBaseURL, joinRoute, exam.EntryCode)
	pngBytes, err := encodeQRCodePNG(joinURL, normalizeQRCodeSize(size))
	if err != nil {
		return nil, "", WrapBizError("生成二维码图片失败", err)
	}
	return pngBytes, exam.Title, nil
}

// AutoOpenDueExams 执行一次扫描，将已到达开始时间且未截止的待开放考核自动开放。
func (s *TheoryExamService) AutoOpenDueExams(ctx context.Context) (int64, error) {
	return s.exams.AutoOpenDueExams(ctx)
}

// StartAutoOpenLoop 启动后台定时协程，周期性自动开放已到达开始时间的考核，直到 ctx 取消。
func (s *TheoryExamService) StartAutoOpenLoop(ctx context.Context, interval time.Duration, onError func(error), onOpened func(int64)) {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	runOnce := func() {
		defer func() {
			if rec := recover(); rec != nil && onError != nil && ctx.Err() == nil {
				onError(fmt.Errorf("自动开放到期考核扫描发生 panic: %v", rec))
			}
		}()
		runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		affected, err := s.AutoOpenDueExams(runCtx)
		if err != nil {
			if onError != nil && ctx.Err() == nil {
				onError(err)
			}
			return
		}
		if affected > 0 && onOpened != nil {
			onOpened(affected)
		}
	}

	// 启动时先补偿扫描一次，避免服务重启期间错过整点开始时间。
	runOnce()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce()
		}
	}
}

// resolveExamOpenOnCreate 根据开始/截止时间与显式开关计算新建考核的初始 is_open 与 auto_open_done。
// 规则：
//   - 未显式传 is_open：若填了未来开始时间则暂不开放（等待到点自动开放）；若已到开始时间（且未截止）或未限开始时间则默认开放；若已过截止时间则关闭。
//   - 显式传 is_open=false 且开始时间在未来：仍允许到点自动开放（auto_open_done=false）；其余显式指定情况标记 auto_open_done=true 以尊重考务选择。
func resolveExamOpenOnCreate(startAt, endAt *time.Time, explicitOpen *bool, now time.Time) (bool, bool) {
	if explicitOpen != nil {
		isOpen := *explicitOpen
		if !isOpen && startAt != nil && now.Before(*startAt) {
			return false, false
		}
		return isOpen, true
	}
	if startAt != nil && now.Before(*startAt) {
		return false, false
	}
	if endAt != nil && !now.Before(*endAt) {
		return false, true
	}
	return true, true
}

// resolveExamOpenOnUpdate 编辑考核时结合原状态与新时间窗计算 is_open 与 auto_open_done。
func resolveExamOpenOnUpdate(exam *model.Exam, newStartAt, newEndAt *time.Time, explicitOpen *bool, now time.Time) (bool, bool) {
	if explicitOpen != nil {
		isOpen := *explicitOpen
		if !isOpen && newStartAt != nil && now.Before(*newStartAt) {
			return false, false
		}
		return isOpen, true
	}

	isOpen := exam.IsOpen
	autoOpenDone := exam.AutoOpenDone
	if !sameTimePtr(exam.StartAt, newStartAt) {
		if newStartAt != nil && now.Before(*newStartAt) && !isOpen {
			// 重新设置了未来的开始时间且当前未开放，重新纳入到点自动开放队列。
			autoOpenDone = false
		} else if (newStartAt == nil || !now.Before(*newStartAt)) && (newEndAt == nil || now.Before(*newEndAt)) && !isOpen {
			// 清空开始时间改为不限开始时间，或开始时间调整为已开始且未截止，自动开放。
			isOpen = true
			autoOpenDone = true
		}
	}
	return isOpen, autoOpenDone
}

// sameTimePtr 判断两个可选时间指针是否表示同一时刻。
func sameTimePtr(a, b *time.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Equal(*b)
}

// ---------- 试卷快照冻结与内部辅助函数 ----------

// buildFrozenPaperSnapshot 读取试卷模板定义及所需题目完整内容，校验可行性后序列化为冻结快照 JSON。
func (s *TheoryExamService) buildFrozenPaperSnapshot(ctx context.Context, paperID string) (string, error) {
	paper, err := s.papers.GetByID(ctx, paperID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", NewBizError("所选试卷不存在或已删除")
		}
		return "", WrapBizError("查询试卷失败", err)
	}
	if s.banks != nil {
		if _, err := s.banks.GetByID(ctx, paper.BankID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return "", NewBizError("试卷所属题库不存在或已删除")
			}
			return "", WrapBizError("校验试卷所属题库失败", err)
		}
	}
	def, err := s.paperService.BuildPaperDefinition(ctx, *paper)
	if err != nil {
		return "", err
	}
	if err := theory.ValidatePaper(def); err != nil {
		return "", NewBizError(err.Error())
	}

	var questionRows []model.Question
	if def.Mode == theory.ModeFixed {
		qIDs := make([]string, 0, len(def.Questions))
		for _, item := range def.Questions {
			qIDs = append(qIDs, item.QuestionID.String())
		}
		rows, err := s.questions.ListByIDs(ctx, qIDs)
		if err != nil {
			return "", WrapBizError("查询固定卷试题失败", err)
		}
		byID := make(map[string]model.Question, len(rows))
		for _, q := range rows {
			if q.BankID != paper.BankID {
				return "", NewBizError("固定卷中存在不属于所选题库的试题，无法冻结快照")
			}
			byID[q.QuestionID] = q
		}
		questionRows = make([]model.Question, 0, len(def.Questions))
		for i, item := range def.Questions {
			q, ok := byID[item.QuestionID.String()]
			if !ok {
				return "", NewBizError(fmt.Sprintf("所选固定卷的第 %d 道试题已删除或不存在，请先编辑试卷", i+1))
			}
			questionRows = append(questionRows, q)
		}
	} else {
		allRows, err := s.questions.ListByBank(ctx, paper.BankID)
		if err != nil {
			return "", WrapBizError("查询随机卷题库试题失败", err)
		}
		pool := make([]theory.PoolQuestion, 0, len(allRows))
		poolByID := make(map[string]theory.PoolQuestion, len(allRows))
		for _, row := range allRows {
			qid, err := uuid.Parse(row.QuestionID)
			if err != nil {
				continue
			}
			var kid *uuid.UUID
			if row.KnowledgeID != nil && strings.TrimSpace(*row.KnowledgeID) != "" {
				if parsed, err := uuid.Parse(strings.TrimSpace(*row.KnowledgeID)); err == nil && parsed != uuid.Nil {
					kid = &parsed
				}
			}
			pq := theory.PoolQuestion{
				ID:           qid,
				Type:         int(row.QuestionType),
				KnowledgeID:  kid,
				DefaultScore: row.DefaultScore,
			}
			pool = append(pool, pq)
			poolByID[row.QuestionID] = pq
		}
		if _, err := theory.Draw(def.Rules, pool, nil); err != nil {
			return "", NewBizError(fmt.Sprintf("所选随机卷当前题库题量不足，无法创建考核（%s）", err.Error()))
		}
		// 仅冻结至少匹配一条抽题规则的候选题目，避免快照冗余整个大题库。
		questionRows = make([]model.Question, 0, len(allRows))
		for _, row := range allRows {
			pq, ok := poolByID[row.QuestionID]
			if !ok {
				continue
			}
			for _, rule := range def.Rules {
				if rule.Match(pq) {
					questionRows = append(questionRows, row)
					break
				}
			}
		}
	}

	kIDs := make([]string, 0)
	fIDs := make([]string, 0)
	for _, q := range questionRows {
		if q.KnowledgeID != nil && strings.TrimSpace(*q.KnowledgeID) != "" {
			kIDs = append(kIDs, *q.KnowledgeID)
		}
		if q.ImageFileID != nil && strings.TrimSpace(*q.ImageFileID) != "" {
			fIDs = append(fIDs, *q.ImageFileID)
		}
	}
	kNames, err := s.knowledges.MapNamesByIDs(ctx, kIDs)
	if err != nil {
		return "", WrapBizError("查询知识点名称失败", err)
	}
	filePaths, err := s.files.MapPathsByIDs(ctx, fIDs)
	if err != nil {
		return "", WrapBizError("查询试题配图路径失败", err)
	}

	frozen := make([]theory.FrozenQuestion, 0, len(questionRows))
	for _, q := range questionRows {
		qid, err := uuid.Parse(q.QuestionID)
		if err != nil {
			return "", WrapBizError("试题 ID 格式异常", err)
		}
		var kid *uuid.UUID
		kName := "未分类"
		if q.KnowledgeID != nil && strings.TrimSpace(*q.KnowledgeID) != "" {
			if parsed, err := uuid.Parse(strings.TrimSpace(*q.KnowledgeID)); err == nil && parsed != uuid.Nil {
				kid = &parsed
			}
			if name := kNames[*q.KnowledgeID]; name != "" {
				kName = name
			}
		}
		var fid *uuid.UUID
		imgPath := ""
		if q.ImageFileID != nil && strings.TrimSpace(*q.ImageFileID) != "" {
			if parsed, err := uuid.Parse(strings.TrimSpace(*q.ImageFileID)); err == nil && parsed != uuid.Nil {
				fid = &parsed
			}
			imgPath = filePaths[*q.ImageFileID]
		}
		options := make([]theory.Option, 0)
		if strings.TrimSpace(q.QuestionOptions) != "" {
			if err := json.Unmarshal([]byte(q.QuestionOptions), &options); err != nil {
				return "", WrapBizError("解析试题选项失败", err)
			}
		}
		var answer theory.Answer
		if strings.TrimSpace(q.QuestionAnswer) != "" {
			if err := json.Unmarshal([]byte(q.QuestionAnswer), &answer); err != nil {
				return "", WrapBizError("解析试题答案失败", err)
			}
		}
		frozen = append(frozen, theory.FrozenQuestion{
			QuestionID:    qid,
			Type:          int(q.QuestionType),
			KnowledgeID:   kid,
			KnowledgeName: kName,
			DefaultScore:  q.DefaultScore,
			Stem:          q.Stem,
			ImageFileID:   fid,
			ImagePath:     imgPath,
			Options:       options,
			Answer:        answer,
			Analysis:      q.Analysis,
		})
	}
	def.FrozenQuestions = frozen

	raw, err := json.Marshal(def)
	if err != nil {
		return "", WrapBizError("序列化试卷快照失败", err)
	}
	return string(raw), nil
}

// validatedExamInput 校验并规范化后的考核保存参数。
type validatedExamInput struct {
	ExamID         string
	Title          string
	Description    string
	PaperID        string
	AccessMode     string
	ShowJudgeMode  string
	ShowAnswerMode string
	StartAt        *time.Time
	EndAt          *time.Time
	IsOpen         *bool
}

// validateExamSaveInput 校验考核场次基础参数与时间窗合法性。
func validateExamSaveInput(in ExamSaveInput, requireID bool) (*validatedExamInput, error) {
	examID := strings.TrimSpace(in.ExamID)
	if requireID && examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, NewBizError("请输入考核名称")
	}
	if utf8.RuneCountInString(title) > 120 {
		return nil, NewBizError("考核名称不能超过 120 字")
	}
	desc := strings.TrimSpace(in.Description)
	if utf8.RuneCountInString(desc) > 1000 {
		return nil, NewBizError("考核说明不能超过 1000 字")
	}
	paperID := strings.TrimSpace(in.PaperID)
	if paperID == "" {
		return nil, NewBizError("请选择绑定试卷")
	}
	accessMode := strings.TrimSpace(in.AccessMode)
	if accessMode == "" {
		accessMode = model.AccessModeWhitelist
	}
	if accessMode != model.AccessModeWhitelist && accessMode != model.AccessModeOpen {
		return nil, NewBizError("准入模式不合法（仅支持 whitelist 或 open）")
	}
	showJudgeMode, err := validateRevealMode(in.ShowJudgeMode, "逐题对错与得分展示策略", !requireID)
	if err != nil {
		return nil, err
	}
	showAnswerMode, err := validateRevealMode(in.ShowAnswerMode, "标准答案与解析展示策略", !requireID)
	if err != nil {
		return nil, err
	}
	startAt, err := parseOptionalExamTime(in.StartAt, "考核开始时间")
	if err != nil {
		return nil, err
	}
	endAt, err := parseOptionalExamTime(in.EndAt, "考核截止时间")
	if err != nil {
		return nil, err
	}
	if startAt != nil && endAt != nil && !endAt.After(*startAt) {
		return nil, NewBizError("考核截止时间必须晚于开始时间")
	}
	return &validatedExamInput{
		ExamID:         examID,
		Title:          title,
		Description:    desc,
		PaperID:        paperID,
		AccessMode:     accessMode,
		ShowJudgeMode:  showJudgeMode,
		ShowAnswerMode: showAnswerMode,
		StartAt:        startAt,
		EndAt:          endAt,
		IsOpen:         in.IsOpen,
	}, nil
}

// parseOptionalExamTime 解析可选的考核时间字段（支持 YYYY-MM-DD HH:mm:ss、YYYY-MM-DD HH:mm 与 RFC3339）。
func parseOptionalExamTime(raw, fieldLabel string) (*time.Time, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil, nil
	}
	for _, layout := range []string{TimeLayout, "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return &t, nil
		}
	}
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		local := t.In(time.Local)
		return &local, nil
	}
	return nil, NewBizError(fmt.Sprintf("%s格式错误，请使用 YYYY-MM-DD HH:mm:ss", fieldLabel))
}

// allocateUniqueEntryCode 生成数据库内唯一的 12 位考核入口短码。
func (s *TheoryExamService) allocateUniqueEntryCode(ctx context.Context, excludeCode string) (string, error) {
	exclude := strings.ToUpper(strings.TrimSpace(excludeCode))
	for i := 0; i < 10; i++ {
		code, err := generateEntryCode(entryCodeLength)
		if err != nil {
			return "", WrapBizError("生成扫码入口短码失败", err)
		}
		if code == exclude {
			continue
		}
		exists, err := s.exams.ExistsByEntryCode(ctx, code)
		if err != nil {
			return "", WrapBizError("校验扫码入口短码唯一性失败", err)
		}
		if !exists {
			return code, nil
		}
	}
	return "", NewBizError("生成唯一扫码入口短码失败，请重试")
}

// generateEntryCode 使用加密随机源生成指定长度的大写字母数字短码。
func generateEntryCode(length int) (string, error) {
	if length <= 0 {
		length = entryCodeLength
	}
	maxIdx := big.NewInt(int64(len(entryCodeAlphabet)))
	buf := make([]byte, length)
	for i := 0; i < length; i++ {
		n, err := crand.Int(crand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		buf[i] = entryCodeAlphabet[n.Int64()]
	}
	return string(buf), nil
}

// examJoinPath 返回前端扫码直考默认相对路由（/exam/join?entry_code=<短码>）。
func examJoinPath(entryCode string) string {
	return examJoinPathWithRoute("", entryCode)
}

// examJoinPathWithRoute 按指定前端入口路径（默认 /exam/join）拼接 Query 形式的扫码路由。
func examJoinPathWithRoute(route, entryCode string) string {
	code := strings.ToUpper(strings.TrimSpace(entryCode))
	p := strings.TrimSpace(route)
	if p == "" {
		p = "/exam/join"
	}
	// 拦截协议相对路径（//evil.com），避免开放重定向。
	for strings.HasPrefix(p, "//") {
		p = strings.TrimPrefix(p, "/")
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	sep := "?"
	if strings.Contains(p, "?") {
		sep = "&"
	}
	return p + sep + "entry_code=" + code
}

// resolveExamJoinURL 按“入参 base_url > 配置 public_base_url > 请求 Host”优先级拼接完整扫码 URL。
// 仅接受 http:// 或 https:// 协议（兼容内网任意 IP/端口），拦截 javascript:/data: 等伪协议。
func (s *TheoryExamService) resolveExamJoinURL(reqBaseURL, fallbackBaseURL, joinRoute, entryCode string) string {
	base := sanitizeBaseURL(reqBaseURL)
	if base == "" {
		base = sanitizeBaseURL(s.publicBaseURL)
	}
	if base == "" {
		base = sanitizeBaseURL(fallbackBaseURL)
	}
	path := examJoinPathWithRoute(joinRoute, entryCode)
	if base == "" {
		return path
	}
	return base + path
}

func sanitizeBaseURL(raw string) string {
	b := strings.TrimRight(strings.TrimSpace(raw), "/")
	if b == "" {
		return ""
	}
	lower := strings.ToLower(b)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ""
	}
	return b
}

// normalizeQRCodeSize 将二维码边长像素钳制到合理区间 [128, 1024]。
func normalizeQRCodeSize(size int) int {
	if size <= 0 {
		return defaultQRCodeSize
	}
	if size < minQRCodeSize {
		return minQRCodeSize
	}
	if size > maxQRCodeSize {
		return maxQRCodeSize
	}
	return size
}

// encodeQRCodePNG 将目标链接编码为中等容错级别的 PNG 二维码字节。
func encodeQRCodePNG(content string, size int) ([]byte, error) {
	return qrcode.Encode(content, qrcode.Medium, normalizeQRCodeSize(size))
}

// accessModeName 返回准入模式的中文名称。
func accessModeName(mode string) string {
	switch mode {
	case model.AccessModeWhitelist:
		return "仅名单内考生"
	case model.AccessModeOpen:
		return "扫码即考"
	default:
		return "未知"
	}
}

// normalizeRevealMode 规范化展示策略枚举，空值默认回退到 after_end（考核结束后展示）。
func normalizeRevealMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case model.RevealModeNever:
		return model.RevealModeNever
	case model.RevealModeImmediate:
		return model.RevealModeImmediate
	case model.RevealModeAfterEnd:
		return model.RevealModeAfterEnd
	default:
		return model.RevealModeAfterEnd
	}
}

// validateRevealMode 校验展示策略字段；defaultIfEmpty=true 时空串回退为 after_end，否则返回空串表示编辑时保持原值。
func validateRevealMode(raw, fieldLabel string, defaultIfEmpty bool) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		if defaultIfEmpty {
			return model.RevealModeAfterEnd, nil
		}
		return "", nil
	}
	switch mode {
	case model.RevealModeNever, model.RevealModeImmediate, model.RevealModeAfterEnd:
		return mode, nil
	default:
		return "", NewBizError(fmt.Sprintf("%s不合法（仅支持 never、immediate 或 after_end）", fieldLabel))
	}
}

// revealModeName 返回交卷后展示策略的中文名称。
func revealModeName(mode string) string {
	switch normalizeRevealMode(mode) {
	case model.RevealModeNever:
		return "不展示"
	case model.RevealModeImmediate:
		return "交卷后立即展示"
	case model.RevealModeAfterEnd:
		return "考核结束后展示"
	default:
		return "考核结束后展示"
	}
}

// formatOptionalTimePtr 格式化可选时间指针，nil 返回空串。
func formatOptionalTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return FormatTime(*t)
}

// parseExamPaperSummary 从 paper_snapshot JSON 解析出冻结试卷摘要。
func parseExamPaperSummary(paperID, snapshot string) ExamPaperSummaryDTO {
	summary := ExamPaperSummaryDTO{PaperID: paperID}
	if strings.TrimSpace(snapshot) == "" {
		return summary
	}
	var def theory.Paper
	if err := json.Unmarshal([]byte(snapshot), &def); err != nil {
		return summary
	}
	if def.PaperID != uuid.Nil {
		summary.PaperID = def.PaperID.String()
	}
	if def.BankID != uuid.Nil {
		summary.BankID = def.BankID.String()
	}
	summary.PaperName = def.Name
	summary.PaperDetail = def.Detail
	summary.TotalScore = def.TotalScore
	summary.GradeScale = def.GradeScale
	summary.GradeScaleName = gradeScaleLabel(def.GradeScale)
	summary.ExcellentScore = def.ExcellentScore
	summary.GoodScore = def.GoodScore
	summary.PassScore = def.PassScore
	summary.DurationSeconds = def.DurationSeconds
	summary.PaperMode = def.Mode
	summary.PaperModeName = paperModeLabel(def.Mode)
	summary.QuestionCount = def.QuestionCount()
	summary.FrozenQuestionCount = len(def.FrozenQuestions)
	return summary
}

// toExamDTO 将数据库 Exam 模型与统计值组装为 ExamDTO。
func toExamDTO(exam model.Exam, participantCount int, stats repo.ExamAttemptStats) ExamDTO {
	summary := parseExamPaperSummary(exam.PaperID, exam.PaperSnapshot)
	return ExamDTO{
		ExamID:             exam.ExamID,
		Title:              exam.Title,
		Description:        exam.Description,
		PaperID:            exam.PaperID,
		PaperName:          summary.PaperName,
		PaperMode:          summary.PaperMode,
		PaperModeName:      summary.PaperModeName,
		TotalScore:         summary.TotalScore,
		DurationSeconds:    summary.DurationSeconds,
		QuestionCount:      summary.QuestionCount,
		EntryCode:          exam.EntryCode,
		JoinPath:           examJoinPath(exam.EntryCode),
		AccessMode:         exam.AccessMode,
		AccessModeName:     accessModeName(exam.AccessMode),
		ShowJudgeMode:      normalizeRevealMode(exam.ShowJudgeMode),
		ShowJudgeModeName:  revealModeName(exam.ShowJudgeMode),
		ShowAnswerMode:     normalizeRevealMode(exam.ShowAnswerMode),
		ShowAnswerModeName: revealModeName(exam.ShowAnswerMode),
		StartAt:            formatOptionalTimePtr(exam.StartAt),
		EndAt:              formatOptionalTimePtr(exam.EndAt),
		IsOpen:             exam.IsOpen,
		ParticipantCount:   participantCount,
		RunningCount:       stats.RunningCount,
		SubmittedCount:     stats.SubmittedCount,
		CanChangePaper:     stats.RunningCount == 0 && stats.SubmittedCount == 0,
		PaperSummary:       summary,
		CreateAt:           FormatTime(exam.CreateAt),
		UpdateAt:           FormatTime(exam.UpdateAt),
	}
}
