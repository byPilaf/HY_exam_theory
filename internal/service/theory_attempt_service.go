package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"exam-theory/internal/db"
	"exam-theory/internal/idgen"
	"exam-theory/internal/model"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// errAttemptExpired 内部哨兵错误：答卷已超过截止时间，需在独立事务中触发超时自动交卷。
var errAttemptExpired = errors.New("attempt_expired")

// TheoryAttemptService 正式考试答卷、扫码直考、自动交卷、监考收卷与成绩记录业务服务。
// 考务监考收卷、答卷记录查询/作废/导出拆分在同包的 theory_record_service.go。
type TheoryAttemptService struct {
	tx           db.TxManager              // 统一事务管理器
	exams        *repo.ExamRepo            // 考核场次仓储
	participants *repo.ExamParticipantRepo // 考生名单快照仓储
	attempts     *repo.AttemptRepo         // 正式答卷仓储
	resultSink   port.ResultSink           // 交卷/作废成绩通知端口
}

// NewTheoryAttemptService 创建正式考试答卷与成绩记录业务服务实例。
func NewTheoryAttemptService(
	tx db.TxManager,
	exams *repo.ExamRepo,
	participants *repo.ExamParticipantRepo,
	attempts *repo.AttemptRepo,
	resultSink port.ResultSink,
) *TheoryAttemptService {
	return &TheoryAttemptService{
		tx:           tx,
		exams:        exams,
		participants: participants,
		attempts:     attempts,
		resultSink:   resultSink,
	}
}

// ---------- 请求入参 ----------

// SaveAnswerInput 学员单题保存作答请求入参。
type SaveAnswerInput struct {
	AttemptID         string            `json:"attempt_id"`          // 答卷主键 UUID（必填）
	AttemptQuestionID string            `json:"attempt_question_id"` // 答卷题目记录 ID（与 question_id 二选一）
	QuestionID        string            `json:"question_id"`         // 来源试题 ID（兼容传入）
	UserAnswer        theory.UserAnswer `json:"user_answer"`         // 学员作答（选择类传 choices，填空类传 blanks；均为空表示清空作答）
}

// ---------- 响应 DTO ----------

// StudentExamItemDTO 学员端可参加考核列表项与扫码解析结果结构。
type StudentExamItemDTO struct {
	ExamID            string   `json:"exam_id"`             // 考核场次主键 UUID
	Title             string   `json:"title"`               // 考核名称
	Description       string   `json:"description"`         // 考核说明/考场须知
	EntryCode         string   `json:"entry_code"`          // 扫码入口短码
	AccessMode        string   `json:"access_mode"`         // 准入模式：whitelist / open
	ShowJudgeMode     string   `json:"show_judge_mode"`     // 交卷后逐题对错与得分展示策略：never / immediate / after_end
	ShowAnswerMode    string   `json:"show_answer_mode"`    // 交卷后标准答案与解析展示策略：never / immediate / after_end
	StartAt           string   `json:"start_at"`            // 考核开始时间（空表示不限）
	EndAt             string   `json:"end_at"`              // 考核截止时间（空表示不限）
	IsOpen            bool     `json:"is_open"`             // 是否开放答题
	PaperName         string   `json:"paper_name"`          // 冻结试卷名称
	PaperMode         int      `json:"paper_mode"`          // 组卷模式：1 固定 / 2 随机
	PaperModeName     string   `json:"paper_mode_name"`     // 组卷模式中文名称
	GradeScale        int      `json:"grade_scale"`         // 评定制：4 四级制 / 2 两级制
	GradeScaleName    string   `json:"grade_scale_name"`    // 评定制中文名称
	TotalScore        float64  `json:"total_score"`         // 试卷满分
	PassScore         float64  `json:"pass_score"`          // 及格/合格分数线
	DurationSeconds   int      `json:"duration_seconds"`    // 答题时长（秒，0 表示不限时）
	QuestionCount     int      `json:"question_count"`      // 题目总数
	ParticipantID     string   `json:"participant_id"`      // 参试名单记录 ID
	ExamState         string   `json:"exam_state"`          // 学员当前状态：ready / running / submitted / not_open / not_started / ended
	ExamStateName     string   `json:"exam_state_name"`     // 状态中文名称
	CanStart          bool     `json:"can_start"`           // 当前是否可点击“开始考试”
	StatusMessage     string   `json:"status_message"`      // 状态说明文案（不可开考时展示原因）
	AttemptID         string   `json:"attempt_id"`          // 当前有效答卷 ID（进行中或已交卷时有值）
	AttemptStatus     int      `json:"attempt_status"`      // 答卷状态：0 未开考 / 1 进行中 / 2 已交卷 / 3 已作废
	AttemptStartAt    string   `json:"attempt_start_at"`    // 开考时间
	AttemptDeadlineAt string   `json:"attempt_deadline_at"` // 截止交卷时间
	RemainingSeconds  int      `json:"remaining_seconds"`   // 剩余秒数（进行中且限时时 >= 0；不限时为 -1；其余为 0）
	SubmitAt          string   `json:"submit_at"`           // 交卷时间
	SubmitType        int      `json:"submit_type"`         // 交卷方式代码
	SubmitTypeName    string   `json:"submit_type_name"`    // 交卷方式中文名称
	Score             *float64 `json:"score"`               // 最终得分（已交卷时有值）
	LevelCode         string   `json:"level_code"`          // 评定等级代码
	LevelName         string   `json:"level_name"`          // 评定等级中文名称
}

// AttemptQuestionDTO 学员端与管理端共用的单道答卷题目结构。
// 答题进行中（status=1）时不返回标准答案、解析与判分字段，防止前端泄题。
type AttemptQuestionDTO struct {
	ID               string             `json:"id"`                 // 答卷题目主键 UUID
	QuestionID       string             `json:"question_id"`        // 来源试题 ID
	Sort             int                `json:"sort"`               // 题号顺序（从 1 开始）
	QuestionType     int                `json:"question_type"`      // 题型代码
	QuestionTypeName string             `json:"question_type_name"` // 题型中文名称
	KnowledgeName    string             `json:"knowledge_name"`     // 知识点名称
	Stem             string             `json:"stem"`               // 题干内容
	ImageFileID      *string            `json:"image_file_id"`      // 题图文件 ID
	ImagePath        string             `json:"image_path"`         // 题图访问路径
	Options          []theory.Option    `json:"options"`            // 选项列表
	BlankCount       int                `json:"blank_count"`        // 填空题空格数量
	Score            float64            `json:"score"`              // 本题满分
	UserAnswer       *theory.UserAnswer `json:"user_answer"`        // 考生作答（未作答为 null）
	Answered         bool               `json:"answered"`           // 是否已作答
	AnswerAt         string             `json:"answer_at"`          // 最后作答时间
	Answer           *theory.Answer     `json:"answer,omitempty"`   // 标准答案（受考核 show_answer_mode 策略控制；管理端始终可见）
	AnswerText       string             `json:"answer_text,omitempty"`
	Analysis         string             `json:"analysis,omitempty"`   // 题目解析（受考核 show_answer_mode 策略控制；管理端始终可见）
	IsCorrect        *bool              `json:"is_correct,omitempty"` // 是否答对（受考核 show_judge_mode 策略控制；管理端始终可见）
	GotScore         *float64           `json:"got_score,omitempty"`  // 本题实得分（受考核 show_judge_mode 策略控制；管理端始终可见）
}

// AttemptDetailDTO 学员端答卷详情返回结构（含倒计时、进度统计与全部题目）。
type AttemptDetailDTO struct {
	AttemptID        string               `json:"attempt_id"`        // 答卷主键 UUID
	ExamID           string               `json:"exam_id"`           // 所属考核场次 ID
	ExamTitle        string               `json:"exam_title"`        // 考核名称
	PaperName        string               `json:"paper_name"`        // 试卷名称
	ParticipantID    string               `json:"participant_id"`    // 参试记录 ID
	Status           int                  `json:"status"`            // 答卷状态：1 进行中 / 2 已交卷 / 3 已作废
	StatusName       string               `json:"status_name"`       // 答卷状态中文名称
	TotalScore       float64              `json:"total_score"`       // 本卷满分
	QuestionCount    int                  `json:"question_count"`    // 题目总数
	AnsweredCount    int                  `json:"answered_count"`    // 已作答题数
	CorrectCount     int                  `json:"correct_count"`     // 答对题数（仅 show_judge=true 时统计，否则为 0）
	ShowJudgeMode    string               `json:"show_judge_mode"`   // 本场考核的逐题对错与得分展示策略：never / immediate / after_end
	ShowAnswerMode   string               `json:"show_answer_mode"`  // 本场考核的标准答案与解析展示策略：never / immediate / after_end
	ShowJudge        bool                 `json:"show_judge"`        // 本次返回是否已展示逐题对错与每题得分
	ShowAnswer       bool                 `json:"show_answer"`       // 本次返回是否已展示标准答案与题目解析
	DurationSeconds  int                  `json:"duration_seconds"`  // 试卷规定时长（秒，0 表示不限时）
	StartAt          string               `json:"start_at"`          // 开考时间
	DeadlineAt       string               `json:"deadline_at"`       // 截止交卷时间（空表示不限时）
	RemainingSeconds int                  `json:"remaining_seconds"` // 剩余秒数（进行中且限时时 >= 0；不限时为 -1；已结束为 0）
	SubmitAt         string               `json:"submit_at"`         // 交卷时间
	SubmitType       int                  `json:"submit_type"`       // 交卷方式代码
	SubmitTypeName   string               `json:"submit_type_name"`  // 交卷方式中文名称
	Score            *float64             `json:"score"`             // 最终得分
	LevelCode        string               `json:"level_code"`        // 评定等级代码
	LevelName        string               `json:"level_name"`        // 评定等级中文名称
	VoidReason       string               `json:"void_reason,omitempty"`
	Questions        []AttemptQuestionDTO `json:"questions"` // 答卷题目列表（按题号升序）
}

// SaveAnswerResult 单题保存作答返回结果。
type SaveAnswerResult struct {
	AttemptQuestionID string            `json:"attempt_question_id"` // 答卷题目 ID
	Answered          bool              `json:"answered"`            // 是否已作答
	UserAnswer        theory.UserAnswer `json:"user_answer"`         // 规范化后的作答内容
	AnswerAt          string            `json:"answer_at"`           // 保存时间
}

// ---------- 学员端核心方法 ----------

// ResolveExam 扫码直考入口解析：按 entry_code 校验场次、时间窗与名单归属，返回“待开考 / 进行中 / 已交卷”等状态。
// 该接口为只读解析态：open 模式下未入名单学员不提前写库，延迟到点击 StartAttempt 且满足开考条件时自动补录。
func (s *TheoryAttemptService) ResolveExam(ctx context.Context, principal port.Principal, entryCode string) (*StudentExamItemDTO, error) {
	code := strings.ToUpper(strings.TrimSpace(entryCode))
	if code == "" {
		return nil, NewBizError("请提供考核入口短码")
	}
	exam, err := s.exams.GetByEntryCode(ctx, code)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("考核不存在或二维码已失效")
		}
		return nil, WrapBizError("查询考核场次失败", err)
	}

	participant, err := s.participants.FindByExamAndPrincipal(ctx, exam.ExamID, principal.UserID, principal.IdentityNo)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, WrapBizError("查询考生名单失败", err)
		}
		if exam.AccessMode != model.AccessModeOpen {
			return nil, NewBizError("您不在本场考核名单中，请联系考务人员")
		}
		// open 模式只读预览：不写入 participant，避免未开考或截止场次被扫码污染名单。
		item := buildStudentExamItem(*exam, model.ExamParticipant{}, nil, time.Now())
		return &item, nil
	}
	if participant.UserID == "" && principal.UserID != "" {
		_ = s.participants.BindUserID(ctx, participant.ParticipantID, principal.UserID)
		participant.UserID = principal.UserID
	}

	var activeAttempt *model.Attempt
	if a, err := s.attempts.FindActiveByParticipant(ctx, exam.ExamID, participant.ParticipantID); err == nil {
		// 若进行中答卷已过截止时间，立即触发超时结算，避免前端看到 0 秒卡死态。
		if a.Status == model.AttemptStatusRunning && a.DeadlineAt != nil && !time.Now().Before(*a.DeadlineAt) {
			if _, _, sErr := s.settleAttempt(ctx, a.AttemptID, model.SubmitTypeTimeout); sErr != nil {
				return nil, sErr
			}
			if refreshed, rErr := s.attempts.GetByID(ctx, a.AttemptID); rErr == nil {
				a = refreshed
			}
		}
		activeAttempt = a
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, WrapBizError("查询答卷状态失败", err)
	}

	item := buildStudentExamItem(*exam, *participant, activeAttempt, time.Now())
	return &item, nil
}

// ListStudentExams 查询当前登录学员可参加的考核列表及每场当前答卷状态。
func (s *TheoryAttemptService) ListStudentExams(ctx context.Context, principal port.Principal) ([]StudentExamItemDTO, error) {
	pList, err := s.participants.ListByPrincipal(ctx, principal.UserID, principal.IdentityNo)
	if err != nil {
		return nil, WrapBizError("查询个人参试名单失败", err)
	}
	if len(pList) == 0 {
		return []StudentExamItemDTO{}, nil
	}

	examIDs := make([]string, 0, len(pList))
	pByExam := make(map[string]model.ExamParticipant, len(pList))
	for _, p := range pList {
		if prev, dup := pByExam[p.ExamID]; dup {
			// 优先保留已绑定当前 user_id 的参试记录，与 FindByExamAndPrincipal 策略保持一致。
			if prev.UserID != principal.UserID && p.UserID == principal.UserID {
				pByExam[p.ExamID] = p
			}
			continue
		}
		pByExam[p.ExamID] = p
		examIDs = append(examIDs, p.ExamID)
	}
	pIDs := make([]string, 0, len(examIDs))
	for _, eid := range examIDs {
		pIDs = append(pIDs, pByExam[eid].ParticipantID)
	}

	examList, err := s.exams.ListByIDs(ctx, examIDs)
	if err != nil {
		return nil, WrapBizError("查询考核场次失败", err)
	}
	attemptMap, err := s.attempts.MapLatestByParticipants(ctx, pIDs)
	if err != nil {
		return nil, WrapBizError("查询个人答卷状态失败", err)
	}

	now := time.Now()
	result := make([]StudentExamItemDTO, 0, len(examList))
	for _, exam := range examList {
		p := pByExam[exam.ExamID]
		var attemptPtr *model.Attempt
		if a, ok := attemptMap[p.ParticipantID]; ok {
			if a.Status == model.AttemptStatusRunning && a.DeadlineAt != nil && !now.Before(*a.DeadlineAt) {
				_, _, _ = s.settleAttempt(ctx, a.AttemptID, model.SubmitTypeTimeout)
				if refreshed, rErr := s.attempts.GetByID(ctx, a.AttemptID); rErr == nil {
					a = *refreshed
				}
			}
			// 已作废答卷不影响重考，仅在无有效答卷时按未开考展示。
			if a.Status == model.AttemptStatusRunning || a.Status == model.AttemptStatusSubmitted {
				copyA := a
				attemptPtr = &copyA
			}
		}
		result = append(result, buildStudentExamItem(exam, p, attemptPtr, now))
	}
	return result, nil
}

// StartAttempt 学员开考：高并发下避免整场 exam 排他锁阻塞，事务外完成抽题计算，
// 事务内仅锁定个人 participant → attempt（open 模式首次建名单时通过短事务锁 exam 保护）。
func (s *TheoryAttemptService) StartAttempt(ctx context.Context, principal port.Principal, examID string) (*AttemptDetailDTO, error) {
	examID = strings.TrimSpace(examID)
	if examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}

	// 1. 事务外读取考核场次，校验存在性。
	exam, err := s.exams.GetByID(ctx, examID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("考核场次不存在或已删除")
		}
		return nil, WrapBizError("查询考核场次失败", err)
	}

	// 2. 确认考生名单：若不在名单内且为 open 模式，在校验开考条件后通过极短事务补录 participant。
	if _, err := s.participants.FindByExamAndPrincipal(ctx, exam.ExamID, principal.UserID, principal.IdentityNo); err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, WrapBizError("查询考生名单失败", err)
		}
		if exam.AccessMode != model.AccessModeOpen {
			return nil, NewBizError("您不在本场考核名单中，请联系考务人员")
		}
		if msg := checkExamStartable(*exam, time.Now()); msg != "" {
			return nil, NewBizError(msg)
		}
		if _, err := s.ensureParticipantForOpenExam(ctx, exam.ExamID, principal); err != nil {
			return nil, err
		}
	}

	// 3. 事务外提前解析冻结快照并预抽题，避免高并发开考在持锁期间做重计算与大 JSON 反序列化。
	var def theory.Paper
	if err := json.Unmarshal([]byte(exam.PaperSnapshot), &def); err != nil {
		return nil, WrapBizError("解析考核冻结试卷快照失败", err)
	}
	compactSnapshot, err := buildCompactPaperSnapshot(def)
	if err != nil {
		return nil, WrapBizError("构造答卷试卷元数据快照失败", err)
	}
	preparedAttemptID := idgen.New()
	preparedQuestions, err := drawAttemptQuestions(def, preparedAttemptID)
	if err != nil {
		return nil, err
	}

	var targetAttemptID string
	var needTimeoutSettleID string

	err = s.tx.InTx(ctx, func(txCtx context.Context) error {
		// 仅锁当前考生自己的 participant 行（而非整场 exam 行），消除千人同点开考全局串行瓶颈。
		lockedParticipant, err := s.participants.FindByExamAndPrincipalForUpdate(txCtx, exam.ExamID, principal.UserID, principal.IdentityNo)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("您不在本场考核名单中，请联系考务人员")
			}
			return WrapBizError("锁定考生名单失败", err)
		}
		if lockedParticipant.UserID == "" && principal.UserID != "" {
			if err := s.participants.BindUserID(txCtx, lockedParticipant.ParticipantID, principal.UserID); err != nil {
				return WrapBizError("绑定考生账号失败", err)
			}
			lockedParticipant.UserID = principal.UserID
		}

		// 锁个人有效答卷行（participant -> attempt 固定顺序）。
		now := time.Now()
		existing, err := s.attempts.FindActiveByParticipantForUpdate(txCtx, exam.ExamID, lockedParticipant.ParticipantID)
		if err == nil {
			if existing.Status == model.AttemptStatusSubmitted {
				return NewBizError("您已完成本场考试，不可重复开考")
			}
			if existing.Status == model.AttemptStatusRunning {
				if existing.DeadlineAt != nil && !now.Before(*existing.DeadlineAt) {
					needTimeoutSettleID = existing.AttemptID
					return errAttemptExpired
				}
				targetAttemptID = existing.AttemptID
				return nil
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return WrapBizError("校验已有答卷失败", err)
		}

		// 在写入新答卷前重新确认考核最新开放状态与时间窗，且核对试卷未在并发期间被替换。
		freshExam, err := s.exams.GetByID(txCtx, exam.ExamID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("考核场次不存在或已删除")
			}
			return WrapBizError("校验考核场次状态失败", err)
		}
		if msg := checkExamStartable(*freshExam, now); msg != "" {
			return NewBizError(msg)
		}
		if freshExam.PaperID != exam.PaperID {
			return NewBizError("本场考核试卷刚刚已更新，请重新点击开始考试")
		}

		deadlineAt := computeAttemptDeadline(now, def.DurationSeconds, freshExam.EndAt)
		attempt := &model.Attempt{
			AttemptID:     preparedAttemptID,
			ExamID:        freshExam.ExamID,
			ParticipantID: lockedParticipant.ParticipantID,
			UserID:        principal.UserID,
			Status:        model.AttemptStatusRunning,
			PaperSnapshot: compactSnapshot,
			TotalScore:    def.TotalScore,
			QuestionCount: len(preparedQuestions),
			StartAt:       now,
			DeadlineAt:    deadlineAt,
			SubmitType:    0,
		}
		if err := s.attempts.Create(txCtx, attempt); err != nil {
			return WrapBizError("创建答卷失败", err)
		}
		if err := s.attempts.CreateQuestionsBatch(txCtx, preparedQuestions, 100); err != nil {
			return WrapBizError("写入答卷题目失败", err)
		}
		targetAttemptID = preparedAttemptID
		return nil
	})
	if errors.Is(err, errAttemptExpired) && needTimeoutSettleID != "" {
		if _, _, sErr := s.settleAttempt(ctx, needTimeoutSettleID, model.SubmitTypeTimeout); sErr != nil {
			return nil, sErr
		}
		return s.GetAttemptInfo(ctx, principal, needTimeoutSettleID)
	}
	if err != nil {
		return nil, err
	}

	return s.GetAttemptInfo(ctx, principal, targetAttemptID)
}

// GetAttemptInfo 查询学员端答卷详情（含剩余秒数与题目；进行中绝不返回标准答案与解析）。
func (s *TheoryAttemptService) GetAttemptInfo(ctx context.Context, principal port.Principal, attemptID string) (*AttemptDetailDTO, error) {
	attemptID = strings.TrimSpace(attemptID)
	if attemptID == "" {
		return nil, NewBizError("请提供答卷 ID")
	}
	attempt, err := s.attempts.GetByID(ctx, attemptID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("答卷不存在")
		}
		return nil, WrapBizError("查询答卷失败", err)
	}
	if err := s.verifyAttemptOwnership(ctx, *attempt, principal); err != nil {
		return nil, err
	}

	// 若进行中但已过截止时间，立即超时结算后返回完整成绩。
	if attempt.Status == model.AttemptStatusRunning && attempt.DeadlineAt != nil && !time.Now().Before(*attempt.DeadlineAt) {
		if _, _, sErr := s.settleAttempt(ctx, attempt.AttemptID, model.SubmitTypeTimeout); sErr != nil {
			return nil, sErr
		}
		if refreshed, rErr := s.attempts.GetByID(ctx, attempt.AttemptID); rErr == nil {
			attempt = refreshed
		}
	}

	var exam *model.Exam
	examTitle := ""
	if loaded, err := s.exams.GetByID(ctx, attempt.ExamID); err == nil {
		exam = loaded
		examTitle = loaded.Title
	}
	qRows, err := s.attempts.ListQuestions(ctx, attempt.AttemptID)
	if err != nil {
		return nil, WrapBizError("查询答卷题目失败", err)
	}

	now := time.Now()
	showJudgeMode := model.RevealModeAfterEnd
	showAnswerMode := model.RevealModeAfterEnd
	if exam != nil {
		showJudgeMode = normalizeRevealMode(exam.ShowJudgeMode)
		showAnswerMode = normalizeRevealMode(exam.ShowAnswerMode)
	}
	// 仅已交卷状态才按考核配置策略决定是否向学员揭晓逐题对错/得分与标准答案/解析；进行中与已作废均严格隐藏。
	showJudge, showAnswer := resolveAttemptRevealFlags(attempt.Status, exam, now)
	return buildAttemptDetailDTO(*attempt, examTitle, qRows, showJudgeMode, showAnswerMode, showJudge, showAnswer, now), nil
}

// SaveAnswer 学员单题保存作答（支持断网重连后增量保存，复用 pkg/theory.NormalizeUserAnswer 校验）。
func (s *TheoryAttemptService) SaveAnswer(ctx context.Context, principal port.Principal, in SaveAnswerInput) (*SaveAnswerResult, error) {
	attemptID := strings.TrimSpace(in.AttemptID)
	if attemptID == "" {
		return nil, NewBizError("请提供答卷 ID")
	}
	targetQID := strings.TrimSpace(in.AttemptQuestionID)
	if targetQID == "" {
		targetQID = strings.TrimSpace(in.QuestionID)
	}
	if targetQID == "" {
		return nil, NewBizError("请提供题目 ID（attempt_question_id 或 question_id）")
	}

	var res SaveAnswerResult
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		attempt, err := s.attempts.GetByIDForUpdate(txCtx, attemptID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("答卷不存在")
			}
			return WrapBizError("锁定答卷失败", err)
		}
		if err := s.verifyAttemptOwnership(txCtx, *attempt, principal); err != nil {
			return err
		}
		if attempt.Status != model.AttemptStatusRunning {
			return NewBizError("答卷已结束，无法继续保存作答")
		}
		now := time.Now()
		if attempt.DeadlineAt != nil && !now.Before(*attempt.DeadlineAt) {
			return errAttemptExpired
		}

		q, err := s.attempts.GetQuestion(txCtx, attempt.AttemptID, targetQID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("答卷中不存在该题目")
			}
			return WrapBizError("查询答卷题目失败", err)
		}

		options := make([]theory.Option, 0)
		if strings.TrimSpace(q.QuestionOptions) != "" {
			if err := json.Unmarshal([]byte(q.QuestionOptions), &options); err != nil {
				return WrapBizError("解析题目选项失败", err)
			}
		}

		normalized, err := theory.NormalizeUserAnswer(int(q.QuestionType), q.Stem, options, in.UserAnswer)
		if err != nil {
			return NewBizError(err.Error())
		}
		answered := theory.Answered(int(q.QuestionType), normalized)

		var rawPtr *string
		var answerAtPtr *time.Time
		if answered {
			b, err := json.Marshal(normalized)
			if err != nil {
				return WrapBizError("序列化作答内容失败", err)
			}
			text := string(b)
			rawPtr = &text
			answerAtPtr = &now
		}
		if err := s.attempts.UpdateQuestionAnswer(txCtx, q.ID, rawPtr, answerAtPtr); err != nil {
			return WrapBizError("保存作答失败", err)
		}

		res = SaveAnswerResult{
			AttemptQuestionID: q.ID,
			Answered:          answered,
			UserAnswer:        normalized,
			AnswerAt:          formatOptionalTimePtr(answerAtPtr),
		}
		return nil
	})
	if errors.Is(err, errAttemptExpired) {
		if _, _, sErr := s.settleAttempt(ctx, attemptID, model.SubmitTypeTimeout); sErr != nil {
			return nil, sErr
		}
		return nil, NewBizError("已超过答题截止时间，系统已自动交卷")
	}
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// SubmitAttempt 学员主动交卷（幂等：若已交卷直接返回答卷结果）。
func (s *TheoryAttemptService) SubmitAttempt(ctx context.Context, principal port.Principal, attemptID string) (*AttemptDetailDTO, error) {
	attemptID = strings.TrimSpace(attemptID)
	if attemptID == "" {
		return nil, NewBizError("请提供答卷 ID")
	}
	attempt, err := s.attempts.GetByID(ctx, attemptID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("答卷不存在")
		}
		return nil, WrapBizError("查询答卷失败", err)
	}
	if err := s.verifyAttemptOwnership(ctx, *attempt, principal); err != nil {
		return nil, err
	}
	if attempt.Status == model.AttemptStatusVoided {
		return nil, NewBizError("该答卷已作废，无法交卷")
	}
	if attempt.Status == model.AttemptStatusRunning {
		if _, _, err := s.settleAttempt(ctx, attempt.AttemptID, model.SubmitTypeSelf); err != nil {
			return nil, err
		}
	}
	return s.GetAttemptInfo(ctx, principal, attempt.AttemptID)
}

// ---------- 后台超时自动交卷协程 ----------

// AutoSubmitTimeoutAttempts 扫描已超时的进行中答卷并逐份自动结算交卷，返回本次实际结算份数。
func (s *TheoryAttemptService) AutoSubmitTimeoutAttempts(ctx context.Context) (int, error) {
	return s.autoSubmitTimeoutAttempts(ctx, nil)
}

func (s *TheoryAttemptService) autoSubmitTimeoutAttempts(ctx context.Context, onItemErr func(error)) (int, error) {
	const (
		batchSize  = 100
		maxBatches = 10
	)
	submitted := 0
	var cursorDeadline *time.Time
	cursorID := ""

	for batch := 0; batch < maxBatches; batch++ {
		if ctx.Err() != nil {
			return submitted, ctx.Err()
		}
		items, err := s.attempts.ListDueTimeoutItemsAfter(ctx, cursorDeadline, cursorID, batchSize)
		if err != nil {
			return submitted, err
		}
		if len(items) == 0 {
			break
		}
		for _, item := range items {
			_, settled, err := s.settleAttempt(ctx, item.ID, model.SubmitTypeTimeout)
			if err != nil {
				if onItemErr != nil && ctx.Err() == nil {
					onItemErr(fmt.Errorf("超时自动交卷答卷 %s 失败: %w", item.ID, err))
				}
				continue
			}
			if settled {
				submitted++
			}
		}
		last := items[len(items)-1]
		dl := last.DeadlineAt
		cursorDeadline = &dl
		cursorID = last.ID
		if len(items) < batchSize {
			break
		}
	}
	return submitted, nil
}

// StartTimeoutSubmitLoop 启动后台定时协程，周期性扫描并自动交卷已超时的答卷，直到 ctx 取消。
func (s *TheoryAttemptService) StartTimeoutSubmitLoop(ctx context.Context, interval time.Duration, onError func(error), onSubmitted func(int)) {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	runOnce := func() {
		defer func() {
			if rec := recover(); rec != nil && onError != nil && ctx.Err() == nil {
				onError(fmt.Errorf("超时自动交卷扫描发生 panic: %v", rec))
			}
		}()
		runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		count, err := s.autoSubmitTimeoutAttempts(runCtx, onError)
		if err != nil {
			if onError != nil && ctx.Err() == nil {
				onError(err)
			}
			return
		}
		if count > 0 && onSubmitted != nil {
			onSubmitted(count)
		}
	}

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

// ---------- 核心判分结算引擎与纯辅助函数 ----------

// settleAttempt 事务内锁答卷 → 判分 → 批量更新题目对错与得分 → 写入总分与等级 → 事务外触发 ResultSink。
func (s *TheoryAttemptService) settleAttempt(ctx context.Context, attemptID string, submitType int16) (*port.AttemptResultEvent, bool, error) {
	var event *port.AttemptResultEvent
	var settled bool

	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		attempt, err := s.attempts.GetByIDForUpdate(txCtx, attemptID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("答卷不存在")
			}
			return WrapBizError("锁定答卷失败", err)
		}
		if attempt.Status == model.AttemptStatusVoided {
			if submitType == model.SubmitTypeSelf {
				return NewBizError("该答卷已作废，无法交卷")
			}
			return nil
		}
		if attempt.Status != model.AttemptStatusRunning {
			return nil
		}

		qRows, err := s.attempts.ListQuestions(txCtx, attempt.AttemptID)
		if err != nil {
			return WrapBizError("查询答卷题目失败", err)
		}
		patches, finalScore, _, err := gradeAttemptQuestions(qRows)
		if err != nil {
			return err
		}
		if err := s.attempts.BatchUpdateQuestionGrades(txCtx, patches); err != nil {
			return WrapBizError("批量写入判分结果失败", err)
		}

		var def theory.Paper
		if err := json.Unmarshal([]byte(attempt.PaperSnapshot), &def); err != nil {
			return WrapBizError("解析答卷试卷快照失败", err)
		}
		levelCode := theory.Level(def, finalScore)
		now := time.Now()
		actualSubmitType := submitType
		if actualSubmitType == model.SubmitTypeSelf && attempt.DeadlineAt != nil && !now.Before(*attempt.DeadlineAt) {
			actualSubmitType = model.SubmitTypeTimeout
		}

		affected, err := s.attempts.MarkSubmitted(txCtx, attempt.AttemptID, now, actualSubmitType, finalScore, levelCode)
		if err != nil {
			return WrapBizError("更新答卷交卷状态失败", err)
		}
		if affected == 0 {
			return nil
		}

		scoreCopy := finalScore
		submitAtCopy := now
		ev := &port.AttemptResultEvent{
			EventType:     "submitted",
			ExamID:        attempt.ExamID,
			AttemptID:     attempt.AttemptID,
			ParticipantID: attempt.ParticipantID,
			UserID:        attempt.UserID,
			Score:         &scoreCopy,
			TotalScore:    attempt.TotalScore,
			LevelCode:     levelCode,
			SubmitAt:      &submitAtCopy,
		}
		if exam, eErr := s.exams.GetByID(txCtx, attempt.ExamID); eErr == nil {
			ev.ExternalExamID = exam.ExternalExamID
			ev.CallbackURL = exam.CallbackURL
		}
		if pList, pErr := s.participants.ListByIDs(txCtx, attempt.ExamID, []string{attempt.ParticipantID}); pErr == nil && len(pList) > 0 {
			ev.IdentityNo = pList[0].IdentityNo
			ev.ExternalUserID = pList[0].ExternalUserID
		}
		event = ev
		settled = true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	if settled && event != nil && s.resultSink != nil {
		_ = s.resultSink.PublishAttemptResult(ctx, *event)
	}
	return event, settled, nil
}

// ensureParticipantForOpenExam 在 open 准入模式下通过极短事务锁 exam 并幂等创建参试记录（二次校验开放与时间窗）。
func (s *TheoryAttemptService) ensureParticipantForOpenExam(ctx context.Context, examID string, principal port.Principal) (*model.ExamParticipant, error) {
	var enrolled *model.ExamParticipant
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		lockedExam, err := s.exams.GetByIDForUpdate(txCtx, examID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("考核场次不存在或已删除")
			}
			return WrapBizError("锁定考核场次失败", err)
		}
		existing, err := s.participants.FindByExamAndPrincipalForUpdate(txCtx, lockedExam.ExamID, principal.UserID, principal.IdentityNo)
		if err == nil {
			if existing.UserID == "" && principal.UserID != "" {
				if bErr := s.participants.BindUserID(txCtx, existing.ParticipantID, principal.UserID); bErr != nil {
					return WrapBizError("绑定考生账号失败", bErr)
				}
				existing.UserID = principal.UserID
			}
			enrolled = existing
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return WrapBizError("校验考生名单失败", err)
		}
		if lockedExam.AccessMode != model.AccessModeOpen {
			return NewBizError("您不在本场考核名单中，请联系考务人员")
		}
		if msg := checkExamStartable(*lockedExam, time.Now()); msg != "" {
			return NewBizError(msg)
		}
		upperID := strings.ToUpper(strings.TrimSpace(principal.IdentityNo))
		userCode := upperID
		if userCode == "" {
			userCode = principal.UserID
		}
		newP := &model.ExamParticipant{
			ParticipantID:  idgen.New(),
			ExamID:         lockedExam.ExamID,
			UserID:         principal.UserID,
			IdentityNo:     upperID,
			UserName:       principal.Name,
			UserCode:       userCode,
			DeptName:       principal.DeptName,
			ExternalUserID: principal.ExternalID,
		}
		if err := s.participants.CreateOne(txCtx, newP); err != nil {
			return WrapBizError("自动加入考核名单失败", err)
		}
		enrolled = newP
		return nil
	})
	if err != nil {
		return nil, err
	}
	return enrolled, nil
}

// verifyAttemptOwnership 校验当前登录学员是否为该答卷的本人。
func (s *TheoryAttemptService) verifyAttemptOwnership(ctx context.Context, attempt model.Attempt, principal port.Principal) error {
	if attempt.UserID != "" && attempt.UserID == principal.UserID {
		return nil
	}
	pList, err := s.participants.ListByIDs(ctx, attempt.ExamID, []string{attempt.ParticipantID})
	if err != nil {
		return WrapBizError("校验答卷归属失败", err)
	}
	if len(pList) > 0 {
		p := pList[0]
		if (p.UserID != "" && p.UserID == principal.UserID) ||
			(p.IdentityNo != "" && strings.EqualFold(p.IdentityNo, strings.TrimSpace(principal.IdentityNo))) {
			return nil
		}
	}
	return NewBizError("无权访问他人答卷")
}

// buildCompactPaperSnapshot 仅保留答卷判分评级与成绩展示所需的试卷元数据，剥离大体积 FrozenQuestions/Questions/Rules，
// 避免每份答卷冗余复制整套冻结题池及成绩导出 OOM。
func buildCompactPaperSnapshot(def theory.Paper) (string, error) {
	compact := theory.Paper{
		PaperID:         def.PaperID,
		Name:            def.Name,
		BankID:          def.BankID,
		TotalScore:      def.TotalScore,
		GradeScale:      def.GradeScale,
		ExcellentScore:  def.ExcellentScore,
		GoodScore:       def.GoodScore,
		PassScore:       def.PassScore,
		DurationSeconds: def.DurationSeconds,
		Mode:            def.Mode,
	}
	raw, err := json.Marshal(compact)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// checkExamStartable 校验考核当前是否允许新开考，不可开考时返回中文原因。
func checkExamStartable(exam model.Exam, now time.Time) string {
	if !exam.IsOpen {
		return "本场考核暂未开放答题"
	}
	if exam.StartAt != nil && now.Before(*exam.StartAt) {
		return fmt.Sprintf("本场考核将于 %s 开始，请稍后再试", FormatTime(*exam.StartAt))
	}
	if exam.EndAt != nil && !now.Before(*exam.EndAt) {
		return "本场考核已过截止时间，无法开考"
	}
	return ""
}

// computeAttemptDeadline 计算答卷截止时间：受试卷限时与考核场次截止时间双重约束（取较早者）。
func computeAttemptDeadline(now time.Time, durationSeconds int, examEndAt *time.Time) *time.Time {
	var deadline *time.Time
	if durationSeconds > 0 {
		d := now.Add(time.Duration(durationSeconds) * time.Second)
		deadline = &d
	}
	if examEndAt != nil && !examEndAt.IsZero() {
		if deadline == nil || examEndAt.Before(*deadline) {
			d := *examEndAt
			deadline = &d
		}
	}
	return deadline
}

// drawAttemptQuestions 从考核冻结的 theory.Paper 快照中抽取并组装本次答卷题目列表。
func drawAttemptQuestions(def theory.Paper, attemptID string) ([]model.AttemptQuestion, error) {
	frozenByID := make(map[uuid.UUID]theory.FrozenQuestion, len(def.FrozenQuestions))
	for _, fq := range def.FrozenQuestions {
		frozenByID[fq.QuestionID] = fq
	}

	type picked struct {
		fq    theory.FrozenQuestion
		score float64
	}
	picks := make([]picked, 0, def.QuestionCount())

	if def.Mode == theory.ModeFixed {
		items := append([]theory.PaperQuestion(nil), def.Questions...)
		sort.SliceStable(items, func(i, j int) bool { return items[i].Sort < items[j].Sort })
		for i, item := range items {
			fq, ok := frozenByID[item.QuestionID]
			if !ok {
				return nil, NewBizError(fmt.Sprintf("考核冻结快照缺少第 %d 道试题，请联系考务人员", i+1))
			}
			picks = append(picks, picked{fq: fq, score: item.Score})
		}
	} else {
		pool := make([]theory.PoolQuestion, 0, len(def.FrozenQuestions))
		for _, fq := range def.FrozenQuestions {
			pool = append(pool, theory.PoolQuestion{
				ID:           fq.QuestionID,
				Type:         fq.Type,
				KnowledgeID:  fq.KnowledgeID,
				DefaultScore: fq.DefaultScore,
			})
		}
		drawn, err := theory.Draw(def.Rules, pool, newTheoryRand())
		if err != nil {
			return nil, NewBizError(fmt.Sprintf("从考核冻结题池抽题失败：%s", err.Error()))
		}
		order := make([]int, len(def.Rules))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(a, b int) bool { return def.Rules[order[a]].Sort < def.Rules[order[b]].Sort })
		for _, idx := range order {
			for _, qid := range drawn[idx] {
				fq, ok := frozenByID[qid]
				if !ok {
					return nil, NewBizError("冻结题池索引异常，请联系考务人员")
				}
				picks = append(picks, picked{fq: fq, score: def.Rules[idx].ScoreEach})
			}
		}
	}

	rows := make([]model.AttemptQuestion, 0, len(picks))
	for i, item := range picks {
		optBytes, err := json.Marshal(item.fq.Options)
		if err != nil {
			return nil, WrapBizError("序列化题目选项失败", err)
		}
		ansBytes, err := json.Marshal(item.fq.Answer)
		if err != nil {
			return nil, WrapBizError("序列化标准答案失败", err)
		}
		var imgFileID *string
		if item.fq.ImageFileID != nil && *item.fq.ImageFileID != uuid.Nil {
			s := item.fq.ImageFileID.String()
			imgFileID = &s
		}
		rows = append(rows, model.AttemptQuestion{
			ID:              idgen.New(),
			AttemptID:       attemptID,
			QuestionID:      item.fq.QuestionID.String(),
			QuestionSort:    i + 1,
			QuestionType:    int16(item.fq.Type),
			KnowledgeName:   item.fq.KnowledgeName,
			Stem:            item.fq.Stem,
			ImageFileID:     imgFileID,
			ImagePath:       item.fq.ImagePath,
			QuestionOptions: string(optBytes),
			QuestionAnswer:  string(ansBytes),
			Analysis:        item.fq.Analysis,
			Score:           theory.Round2(item.score),
		})
	}
	return rows, nil
}

// gradeAttemptQuestions 对整份答卷题目执行判分，返回批量更新补丁、总分（整数分累加）与答对题数。
func gradeAttemptQuestions(questions []model.AttemptQuestion) ([]repo.QuestionGradePatch, float64, int, error) {
	patches := make([]repo.QuestionGradePatch, 0, len(questions))
	var totalCents int64
	correctCount := 0

	for _, q := range questions {
		var ans theory.Answer
		if err := json.Unmarshal([]byte(q.QuestionAnswer), &ans); err != nil {
			return nil, 0, 0, WrapBizError(fmt.Sprintf("解析第 %d 题标准答案失败", q.QuestionSort), err)
		}

		var uAns theory.UserAnswer
		if q.UserAnswer != nil && strings.TrimSpace(*q.UserAnswer) != "" {
			if err := json.Unmarshal([]byte(*q.UserAnswer), &uAns); err != nil {
				return nil, 0, 0, WrapBizError(fmt.Sprintf("解析第 %d 题作答内容失败", q.QuestionSort), err)
			}
		}

		ok := theory.Grade(int(q.QuestionType), ans, uAns)
		gotScore := 0.0
		if ok {
			gotScore = theory.Round2(q.Score)
			totalCents += theory.Cents(q.Score)
			correctCount++
		}
		patches = append(patches, repo.QuestionGradePatch{
			ID:        q.ID,
			IsCorrect: ok,
			GotScore:  gotScore,
		})
	}
	return patches, float64(totalCents) / 100, correctCount, nil
}

// computeRemainingSeconds 计算剩余答题秒数（进行中不限时返回 -1，超时返回 0，已结束返回 0）。
func computeRemainingSeconds(status int16, deadlineAt *time.Time, now time.Time) int {
	if status != model.AttemptStatusRunning {
		return 0
	}
	if deadlineAt == nil || deadlineAt.IsZero() {
		return -1
	}
	diff := int(deadlineAt.Sub(now).Seconds())
	if diff < 0 {
		return 0
	}
	return diff
}

// submitTypeName 返回交卷方式的中文名称。
func submitTypeName(t int16) string {
	switch t {
	case model.SubmitTypeSelf:
		return "学员交卷"
	case model.SubmitTypeTimeout:
		return "超时自动交卷"
	case model.SubmitTypeCollect:
		return "监考收卷"
	default:
		return "未交卷"
	}
}

// buildStudentExamItem 组装学员端单场考核状态视图。
func buildStudentExamItem(exam model.Exam, p model.ExamParticipant, attempt *model.Attempt, now time.Time) StudentExamItemDTO {
	summary := parseExamPaperSummary(exam.PaperID, exam.PaperSnapshot)
	item := StudentExamItemDTO{
		ExamID:          exam.ExamID,
		Title:           exam.Title,
		Description:     exam.Description,
		EntryCode:       exam.EntryCode,
		AccessMode:      exam.AccessMode,
		ShowJudgeMode:   normalizeRevealMode(exam.ShowJudgeMode),
		ShowAnswerMode:  normalizeRevealMode(exam.ShowAnswerMode),
		StartAt:         formatOptionalTimePtr(exam.StartAt),
		EndAt:           formatOptionalTimePtr(exam.EndAt),
		IsOpen:          exam.IsOpen,
		PaperName:       summary.PaperName,
		PaperMode:       summary.PaperMode,
		PaperModeName:   summary.PaperModeName,
		GradeScale:      summary.GradeScale,
		GradeScaleName:  summary.GradeScaleName,
		TotalScore:      summary.TotalScore,
		PassScore:       summary.PassScore,
		DurationSeconds: summary.DurationSeconds,
		QuestionCount:   summary.QuestionCount,
		ParticipantID:   p.ParticipantID,
	}

	if attempt != nil {
		item.AttemptID = attempt.AttemptID
		item.AttemptStatus = int(attempt.Status)
		item.AttemptStartAt = FormatTime(attempt.StartAt)
		item.AttemptDeadlineAt = formatOptionalTimePtr(attempt.DeadlineAt)
		item.SubmitAt = formatOptionalTimePtr(attempt.SubmitAt)
		item.SubmitType = int(attempt.SubmitType)
		item.SubmitTypeName = submitTypeName(attempt.SubmitType)
		item.Score = attempt.Score
		item.LevelCode = attempt.LevelCode
		item.LevelName = theory.LevelLabel(attempt.LevelCode)

		if attempt.Status == model.AttemptStatusSubmitted {
			item.ExamState = "submitted"
			item.ExamStateName = "已交卷"
			item.StatusMessage = "您已完成本场考核"
			return item
		}
		if attempt.Status == model.AttemptStatusRunning {
			item.ExamState = "running"
			item.ExamStateName = "答题中"
			item.RemainingSeconds = computeRemainingSeconds(attempt.Status, attempt.DeadlineAt, now)
			item.StatusMessage = "存在进行中的答卷，可继续答题"
			return item
		}
	}

	if !exam.IsOpen {
		item.ExamState = "not_open"
		item.ExamStateName = "暂未开放"
		item.StatusMessage = "本场考核暂未开放答题"
		return item
	}
	if exam.StartAt != nil && now.Before(*exam.StartAt) {
		item.ExamState = "not_started"
		item.ExamStateName = "未开始"
		item.StatusMessage = fmt.Sprintf("本场考核将于 %s 开始", FormatTime(*exam.StartAt))
		return item
	}
	if exam.EndAt != nil && !now.Before(*exam.EndAt) {
		item.ExamState = "ended"
		item.ExamStateName = "已截止"
		item.StatusMessage = "本场考核已过截止时间"
		return item
	}
	item.ExamState = "ready"
	item.ExamStateName = "待开考"
	item.CanStart = true
	item.StatusMessage = "可开始考试"
	return item
}

// resolveAttemptRevealFlags 按答卷状态与考核场次配置，判定当前是否向学员展示逐题对错/得分与标准答案/解析。
// 仅已交卷（status=2）可能展示；进行中与已作废一律隐藏。考核关闭（!is_open）或已过截止时间（end_at <= now）视为考核结束。
func resolveAttemptRevealFlags(attemptStatus int16, exam *model.Exam, now time.Time) (showJudge bool, showAnswer bool) {
	if attemptStatus != model.AttemptStatusSubmitted {
		return false, false
	}
	if exam == nil {
		return true, true
	}
	examEnded := !exam.IsOpen || (exam.EndAt != nil && !now.Before(*exam.EndAt))
	return evalRevealMode(exam.ShowJudgeMode, examEnded), evalRevealMode(exam.ShowAnswerMode, examEnded)
}

// evalRevealMode 结合考核是否已结束，计算单个展示策略枚举对应的布尔结果。
func evalRevealMode(mode string, examEnded bool) bool {
	switch normalizeRevealMode(mode) {
	case model.RevealModeNever:
		return false
	case model.RevealModeImmediate:
		return true
	case model.RevealModeAfterEnd:
		return examEnded
	default:
		return examEnded
	}
}

// buildAttemptQuestionDTO 将答卷题目模型转换为 DTO；按 showJudge 与 showAnswer 分别控制逐题对错/得分与标准答案/解析的下发。
func buildAttemptQuestionDTO(q model.AttemptQuestion, showJudge, showAnswer bool) AttemptQuestionDTO {
	options := make([]theory.Option, 0)
	if strings.TrimSpace(q.QuestionOptions) != "" {
		_ = json.Unmarshal([]byte(q.QuestionOptions), &options)
	}
	qType := int(q.QuestionType)
	blankCount := 0
	if qType == theory.TypeFill {
		blankCount, _ = theory.BlankCount(q.Stem)
	}

	var uAnsPtr *theory.UserAnswer
	answered := false
	if q.UserAnswer != nil && strings.TrimSpace(*q.UserAnswer) != "" {
		var uAns theory.UserAnswer
		if err := json.Unmarshal([]byte(*q.UserAnswer), &uAns); err == nil {
			uAnsPtr = &uAns
			answered = theory.Answered(qType, uAns)
		}
	}

	dto := AttemptQuestionDTO{
		ID:               q.ID,
		QuestionID:       q.QuestionID,
		Sort:             q.QuestionSort,
		QuestionType:     qType,
		QuestionTypeName: theory.TypeName(qType),
		KnowledgeName:    q.KnowledgeName,
		Stem:             q.Stem,
		ImageFileID:      q.ImageFileID,
		ImagePath:        q.ImagePath,
		Options:          options,
		BlankCount:       blankCount,
		Score:            q.Score,
		UserAnswer:       uAnsPtr,
		Answered:         answered,
		AnswerAt:         formatOptionalTimePtr(q.AnswerAt),
	}
	if showJudge {
		dto.IsCorrect = q.IsCorrect
		dto.GotScore = q.GotScore
	}
	if showAnswer {
		var ans theory.Answer
		if strings.TrimSpace(q.QuestionAnswer) != "" {
			_ = json.Unmarshal([]byte(q.QuestionAnswer), &ans)
		}
		dto.Answer = &ans
		dto.AnswerText = theory.AnswerText(qType, ans)
		dto.Analysis = q.Analysis
	}
	return dto
}

// buildAttemptDetailDTO 组装答卷完整详情 DTO。
func buildAttemptDetailDTO(attempt model.Attempt, examTitle string, qRows []model.AttemptQuestion, showJudgeMode, showAnswerMode string, showJudge, showAnswer bool, now time.Time) *AttemptDetailDTO {
	summary := parseExamPaperSummary("", attempt.PaperSnapshot)
	questions := make([]AttemptQuestionDTO, 0, len(qRows))
	answeredCount := 0
	correctCount := 0
	for _, q := range qRows {
		dto := buildAttemptQuestionDTO(q, showJudge, showAnswer)
		if dto.Answered {
			answeredCount++
		}
		if showJudge && q.IsCorrect != nil && *q.IsCorrect {
			correctCount++
		}
		questions = append(questions, dto)
	}
	return &AttemptDetailDTO{
		AttemptID:        attempt.AttemptID,
		ExamID:           attempt.ExamID,
		ExamTitle:        examTitle,
		PaperName:        summary.PaperName,
		ParticipantID:    attempt.ParticipantID,
		Status:           int(attempt.Status),
		StatusName:       attemptStatusName(attempt.Status),
		TotalScore:       attempt.TotalScore,
		QuestionCount:    len(questions),
		AnsweredCount:    answeredCount,
		CorrectCount:     correctCount,
		ShowJudgeMode:    normalizeRevealMode(showJudgeMode),
		ShowAnswerMode:   normalizeRevealMode(showAnswerMode),
		ShowJudge:        showJudge,
		ShowAnswer:       showAnswer,
		DurationSeconds:  summary.DurationSeconds,
		StartAt:          FormatTime(attempt.StartAt),
		DeadlineAt:       formatOptionalTimePtr(attempt.DeadlineAt),
		RemainingSeconds: computeRemainingSeconds(attempt.Status, attempt.DeadlineAt, now),
		SubmitAt:         formatOptionalTimePtr(attempt.SubmitAt),
		SubmitType:       int(attempt.SubmitType),
		SubmitTypeName:   submitTypeName(attempt.SubmitType),
		Score:            attempt.Score,
		LevelCode:        attempt.LevelCode,
		LevelName:        theory.LevelLabel(attempt.LevelCode),
		VoidReason:       attempt.VoidReason,
		Questions:        questions,
	}
}
