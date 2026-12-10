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
	"exam-theory/internal/model"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"exam-theory/internal/idgen"
	"gorm.io/gorm"
)

const (
	// PracticeOrderRandom 题库练习固定采用随机出题顺序。
	PracticeOrderRandom = "random"
	// PracticeMaxQuestions 单场题库练习最大题量上限（0 表示按上限抽取全部）。
	PracticeMaxQuestions = 2000
)

// errPracticeExpired 内部哨兵错误：模拟练习已超过截止时间，需在独立事务中触发超时自动结算。
var errPracticeExpired = errors.New("practice_expired")

// TheoryPracticeService 学员端理论练习（题库刷题 + 模拟练习）业务服务，与正式考核完全隔离。
type TheoryPracticeService struct {
	tx           db.TxManager        // 统一事务管理器
	practices    *repo.PracticeRepo  // 理论练习仓储
	banks        *repo.BankRepo      // 题库仓储
	knowledges   *repo.KnowledgeRepo // 知识点仓储
	questions    *repo.QuestionRepo  // 试题仓储
	papers       *repo.PaperRepo     // 试卷仓储
	files        *repo.FileRepo      // 文件仓储
	paperService *TheoryPaperService // 试卷定义构建与抽题辅助
}

// NewTheoryPracticeService 创建理论练习业务服务实例。
func NewTheoryPracticeService(
	tx db.TxManager,
	practices *repo.PracticeRepo,
	banks *repo.BankRepo,
	knowledges *repo.KnowledgeRepo,
	questions *repo.QuestionRepo,
	papers *repo.PaperRepo,
	files *repo.FileRepo,
	paperService *TheoryPaperService,
) *TheoryPracticeService {
	return &TheoryPracticeService{
		tx:           tx,
		practices:    practices,
		banks:        banks,
		knowledges:   knowledges,
		questions:    questions,
		papers:       papers,
		files:        files,
		paperService: paperService,
	}
}

// ---------- 请求入参 ----------

// StartBankPracticeInput 发起题库练习请求入参（固定随机出题；同人同题库同筛选条件默认复用进行中的练习）。
type StartBankPracticeInput struct {
	BankID        string   `json:"bank_id"`        // 来源题库 ID（必填）
	QuestionTypes []int    `json:"question_types"` // 题型筛选（空表示不限）
	KnowledgeIDs  []string `json:"knowledge_ids"`  // 知识点 ID 集合（空表示不限；含全零 UUID 表示未分类）
	QuestionCount int      `json:"question_count"` // 抽题数量（0 表示全部，最多 2000 题）
	Restart       bool     `json:"restart"`        // 是否放弃同条件进行中的旧练习并重新开启一场（默认 false，复用旧进度）
}

// StartMockPracticeInput 发起模拟练习请求入参。
type StartMockPracticeInput struct {
	PaperID string `json:"paper_id"` // 来源试卷模板 ID（必填）
}

// PracticeAnswerInput 练习单题提交作答请求入参。
type PracticeAnswerInput struct {
	PracticeID string            `json:"practice_id"` // 练习主键 UUID（必填）
	ID         string            `json:"id"`          // 练习题目记录 ID（与 question_id 二选一）
	QuestionID string            `json:"question_id"` // 来源试题 ID（兼容传入）
	UserAnswer theory.UserAnswer `json:"user_answer"` // 学员作答（题库练习不可为空；模拟练习传空表示清空作答）
}

// PracticeListInput 练习历史列表查询入参。
type PracticeListInput struct {
	Page         int `json:"page"`          // 页码（默认 1）
	PageSize     int `json:"page_size"`     // 每页条数（默认 20）
	PracticeType int `json:"practice_type"` // 练习类型筛选（0 不限 / 1 题库练习 / 2 模拟练习）
	Status       int `json:"status"`        // 练习状态筛选（0 不限 / 1 进行中 / 2 已完成）
}

// ---------- 内部配置 JSON ----------

// practiceConfigJSON 持久化到 exam_theory_practice.config 的筛选/模式快照。
type practiceConfigJSON struct {
	QuestionTypes []int    `json:"question_types,omitempty"`
	KnowledgeIDs  []string `json:"knowledge_ids,omitempty"`
	Order         string   `json:"order,omitempty"`
	QuestionCount int      `json:"question_count,omitempty"`
	PaperMode     int      `json:"paper_mode,omitempty"`
}

// ---------- 响应 DTO ----------

// PracticeBankOptionDTO 练习选项页的可选题库摘要。
type PracticeBankOptionDTO struct {
	BankID        string `json:"bank_id"`        // 题库 ID
	BankName      string `json:"bank_name"`      // 题库名称
	BankDetail    string `json:"bank_detail"`    // 题库说明
	QuestionCount int    `json:"question_count"` // 题库当前可用试题数
}

// PracticePaperOptionDTO 练习选项页的可选模拟试卷摘要。
type PracticePaperOptionDTO struct {
	PaperID         string  `json:"paper_id"`         // 试卷 ID
	PaperName       string  `json:"paper_name"`       // 试卷名称
	PaperDetail     string  `json:"paper_detail"`     // 试卷说明
	BankID          string  `json:"bank_id"`          // 来源题库 ID
	BankName        string  `json:"bank_name"`        // 来源题库名称
	PaperMode       int     `json:"paper_mode"`       // 组卷模式：1 固定卷 / 2 随机卷
	PaperModeName   string  `json:"paper_mode_name"`  // 组卷模式中文名称
	GradeScale      int     `json:"grade_scale"`      // 评定制：4 四级制 / 2 两级制
	GradeScaleName  string  `json:"grade_scale_name"` // 评定制中文名称
	TotalScore      float64 `json:"total_score"`      // 试卷满分
	PassScore       float64 `json:"pass_score"`       // 及格/合格分数线
	GoodScore       float64 `json:"good_score"`       // 良好分数线
	ExcellentScore  float64 `json:"excellent_score"`  // 优秀分数线
	DurationSeconds int     `json:"duration_seconds"` // 答题时长（秒，0 表示不限时）
	QuestionCount   int     `json:"question_count"`   // 题目总数
}

// PracticeOptionsDTO 学员端练习入口可选题库、模拟试卷与字典集合。
type PracticeOptionsDTO struct {
	Banks  []PracticeBankOptionDTO  `json:"banks"`  // 可刷题题库列表（仅返回有题的题库）
	Papers []PracticePaperOptionDTO `json:"papers"` // 可模拟考试卷列表（仅返回有题的试卷）
	Meta   TheoryMeta               `json:"meta"`   // 固定字典
}

// PracticeKnowledgeOptionDTO 题库练习可选知识点与题量。
type PracticeKnowledgeOptionDTO struct {
	KnowledgeID   string `json:"knowledge_id"`   // 知识点 ID（未分类为全零 UUID）
	BankID        string `json:"bank_id"`        // 所属题库 ID
	KnowledgeName string `json:"knowledge_name"` // 知识点名称
	KnowledgeSort int    `json:"knowledge_sort"` // 排序号
	QuestionCount int    `json:"question_count"` // 该知识点下试题数
}

// PracticeQuestionDTO 练习详情中的单道题目结构。
// 进行中的模拟练习、以及题库练习尚未作答的题目，绝不返回标准答案、解析与判分字段。
type PracticeQuestionDTO struct {
	ID               string             `json:"id"`                    // 练习题目主键 UUID
	QuestionID       string             `json:"question_id"`           // 来源试题 ID
	Sort             int                `json:"sort"`                  // 题号顺序（从 1 开始）
	QuestionType     int                `json:"question_type"`         // 题型代码
	QuestionTypeName string             `json:"question_type_name"`    // 题型中文名称
	KnowledgeName    string             `json:"knowledge_name"`        // 知识点名称
	Stem             string             `json:"stem"`                  // 题干内容
	ImageFileID      *string            `json:"image_file_id"`         // 题图文件 ID
	ImagePath        string             `json:"image_path"`            // 题图访问路径
	Options          []theory.Option    `json:"options"`               // 选项列表
	BlankCount       int                `json:"blank_count"`           // 填空题空格数量
	Score            float64            `json:"score"`                 // 本题分值
	UserAnswer       *theory.UserAnswer `json:"user_answer"`           // 学员作答（未作答为 null）
	Answered         bool               `json:"answered"`              // 是否已作答
	AnswerAt         string             `json:"answer_at"`             // 最后作答时间
	Answer           *theory.Answer     `json:"answer,omitempty"`      // 标准答案（已揭晓时返回）
	AnswerText       string             `json:"answer_text,omitempty"` // 标准答案易读文本（已揭晓时返回）
	Analysis         string             `json:"analysis,omitempty"`    // 题目解析（已揭晓时返回）
	IsCorrect        *bool              `json:"is_correct,omitempty"`  // 是否答对（已揭晓时返回）
	GotScore         *float64           `json:"got_score,omitempty"`   // 本题实得分（已揭晓时返回）
}

// PracticeDetailDTO 练习完整详情（含倒计时、正确率、进度统计与全部题目）。
type PracticeDetailDTO struct {
	PracticeID       string                `json:"practice_id"`        // 练习主键 UUID
	PracticeType     int                   `json:"practice_type"`      // 练习类型：1 题库练习 / 2 模拟练习
	PracticeTypeName string                `json:"practice_type_name"` // 练习类型中文名称
	Status           int                   `json:"status"`             // 练习状态：1 进行中 / 2 已完成
	StatusName       string                `json:"status_name"`        // 练习状态中文名称
	BankID           string                `json:"bank_id"`            // 来源题库 ID
	BankName         string                `json:"bank_name"`          // 来源题库名称
	PaperID          *string               `json:"paper_id,omitempty"` // 来源试卷 ID（模拟练习有效）
	PaperName        string                `json:"paper_name"`         // 来源试卷名称（模拟练习有效）
	Order            string                `json:"order,omitempty"`    // 出题顺序（题库练习固定为 random）
	Reused           bool                  `json:"reused,omitempty"`   // 是否复用了同条件进行中的题库练习（仅 bank/start 命中复用时为 true）
	GradeScale       int                   `json:"grade_scale"`        // 评定制（模拟练习有效）
	GradeScaleName   string                `json:"grade_scale_name"`   // 评定制中文名称
	PassScore        float64               `json:"pass_score"`         // 及格/合格分数线
	GoodScore        float64               `json:"good_score"`         // 良好分数线
	ExcellentScore   float64               `json:"excellent_score"`    // 优秀分数线
	TotalScore       float64               `json:"total_score"`        // 本次练习满分
	DurationSeconds  int                   `json:"duration_seconds"`   // 限时（秒，0 表示不限时）
	QuestionCount    int                   `json:"question_count"`     // 实际题目总数
	AnsweredCount    int                   `json:"answered_count"`     // 已作答题数
	CorrectCount     int                   `json:"correct_count"`      // 答对题数
	RequestedCount   int                   `json:"requested_count"`    // 请求抽题数（题库练习有效）
	Score            *float64              `json:"score"`              // 最终得分（模拟练习结束后有值）
	LevelCode        string                `json:"level_code"`         // 评定等级代码
	LevelName        string                `json:"level_name"`         // 评定等级中文名称
	CorrectRate      float64               `json:"correct_rate"`       // 正确率百分比（0~100，保留两位小数）
	StartAt          string                `json:"start_at"`           // 开始时间
	DeadlineAt       string                `json:"deadline_at"`        // 截止时间（空表示不限时）
	FinishAt         string                `json:"finish_at"`          // 结束时间
	ServerNow        string                `json:"server_now"`         // 服务端当前时间
	RemainingSeconds int                   `json:"remaining_seconds"`  // 剩余秒数（进行中且限时时 >= 0；不限时为 -1；已结束为 0）
	Questions        []PracticeQuestionDTO `json:"questions"`          // 练习题目列表（按题号升序）
}

// PracticeAnswerResult 单题提交作答返回结构。
// 题库练习提交后立即返回判分、标准答案、解析与下一道未答题 ID；模拟练习仅返回已保存状态与进度。
type PracticeAnswerResult struct {
	ID               string            `json:"id"`                    // 练习题目主键 UUID
	Answered         bool              `json:"answered"`              // 是否已作答
	UserAnswer       theory.UserAnswer `json:"user_answer"`           // 规范化后的作答内容
	IsCorrect        *bool             `json:"is_correct,omitempty"`  // 是否答对（仅题库练习即时返回）
	GotScore         *float64          `json:"got_score,omitempty"`   // 本题实得分（仅题库练习即时返回）
	Answer           *theory.Answer    `json:"answer,omitempty"`      // 标准答案（仅题库练习即时返回）
	AnswerText       string            `json:"answer_text,omitempty"` // 标准答案易读文本（仅题库练习即时返回）
	Analysis         string            `json:"analysis,omitempty"`    // 题目解析（仅题库练习即时返回）
	AnsweredCount    int               `json:"answered_count"`        // 当前累计已作答题数
	CorrectCount     int               `json:"correct_count"`         // 当前累计答对题数（模拟练习进行中恒为 0）
	NextID           *string           `json:"next_id,omitempty"`     // 下一道未作答题目 ID（仅题库练习返回）
	ServerNow        string            `json:"server_now"`            // 服务端当前时间
	RemainingSeconds int               `json:"remaining_seconds"`     // 剩余秒数
}

// PracticeListItemDTO 学员端练习历史分页列表项。
type PracticeListItemDTO struct {
	PracticeID       string   `json:"practice_id"`        // 练习主键 UUID
	PracticeType     int      `json:"practice_type"`      // 练习类型：1 题库练习 / 2 模拟练习
	PracticeTypeName string   `json:"practice_type_name"` // 练习类型中文名称
	Status           int      `json:"status"`             // 练习状态：1 进行中 / 2 已完成
	StatusName       string   `json:"status_name"`        // 练习状态中文名称
	BankID           string   `json:"bank_id"`            // 来源题库 ID
	BankName         string   `json:"bank_name"`          // 来源题库名称
	PaperID          *string  `json:"paper_id,omitempty"` // 来源试卷 ID
	PaperName        string   `json:"paper_name"`         // 来源试卷名称
	GradeScale       int      `json:"grade_scale"`        // 评定制
	GradeScaleName   string   `json:"grade_scale_name"`   // 评定制中文名称
	TotalScore       float64  `json:"total_score"`        // 本次练习满分
	DurationSeconds  int      `json:"duration_seconds"`   // 限时（秒，0 表示不限时）
	QuestionCount    int      `json:"question_count"`     // 实际题目总数
	AnsweredCount    int      `json:"answered_count"`     // 已作答题数
	CorrectCount     int      `json:"correct_count"`      // 答对题数
	Score            *float64 `json:"score"`              // 最终得分（模拟练习结束后有值）
	LevelCode        string   `json:"level_code"`         // 评定等级代码
	LevelName        string   `json:"level_name"`         // 评定等级中文名称
	CorrectRate      float64  `json:"correct_rate"`       // 正确率百分比
	StartAt          string   `json:"start_at"`           // 开始时间
	DeadlineAt       string   `json:"deadline_at"`        // 截止时间
	FinishAt         string   `json:"finish_at"`          // 结束时间
	RemainingSeconds int      `json:"remaining_seconds"`  // 剩余秒数
}

// ---------- 核心业务方法 ----------

// GetOptions 返回练习入口可选题库列表、模拟试卷列表与固定字典。
func (s *TheoryPracticeService) GetOptions(ctx context.Context) (*PracticeOptionsDTO, error) {
	banks, err := s.practices.ListAllBanks(ctx)
	if err != nil {
		return nil, WrapBizError("查询可选题库失败", err)
	}
	bankIDs := make([]string, 0, len(banks))
	bankNameByID := make(map[string]string, len(banks))
	for _, b := range banks {
		bankIDs = append(bankIDs, b.BankID)
		bankNameByID[b.BankID] = b.BankName
	}
	qCounts, _, err := s.banks.CountByBanks(ctx, bankIDs)
	if err != nil {
		return nil, WrapBizError("统计题库题量失败", err)
	}

	bankOptions := make([]PracticeBankOptionDTO, 0, len(banks))
	for _, b := range banks {
		cnt := qCounts[b.BankID]
		if cnt <= 0 {
			continue
		}
		bankOptions = append(bankOptions, PracticeBankOptionDTO{
			BankID:        b.BankID,
			BankName:      b.BankName,
			BankDetail:    b.BankDetail,
			QuestionCount: cnt,
		})
	}

	papers, err := s.practices.ListAllPapers(ctx)
	if err != nil {
		return nil, WrapBizError("查询可选模拟试卷失败", err)
	}
	paperQCounts, err := s.papers.CountQuestionsByPapers(ctx, papers)
	if err != nil {
		return nil, WrapBizError("统计模拟试卷题量失败", err)
	}

	paperOptions := make([]PracticePaperOptionDTO, 0, len(papers))
	for _, p := range papers {
		cnt := paperQCounts[p.PaperID]
		if cnt <= 0 {
			continue
		}
		// 仅展示所属题库未删除的试卷
		bankName, ok := bankNameByID[p.BankID]
		if !ok {
			continue
		}
		paperOptions = append(paperOptions, PracticePaperOptionDTO{
			PaperID:         p.PaperID,
			PaperName:       p.PaperName,
			PaperDetail:     p.PaperDetail,
			BankID:          p.BankID,
			BankName:        bankName,
			PaperMode:       int(p.PaperMode),
			PaperModeName:   paperModeLabel(int(p.PaperMode)),
			GradeScale:      int(p.GradeScale),
			GradeScaleName:  gradeScaleLabel(int(p.GradeScale)),
			TotalScore:      p.TotalScore,
			PassScore:       p.PassScore,
			GoodScore:       p.GoodScore,
			ExcellentScore:  p.ExcellentScore,
			DurationSeconds: p.DurationSeconds,
			QuestionCount:   cnt,
		})
	}

	return &PracticeOptionsDTO{
		Banks:  bankOptions,
		Papers: paperOptions,
		Meta:   GetTheoryMeta(),
	}, nil
}

// ListKnowledge 返回指定题库的知识点列表及各知识点题量；若存在未分类试题则追加“未分类”项。
func (s *TheoryPracticeService) ListKnowledge(ctx context.Context, bankID string) ([]PracticeKnowledgeOptionDTO, error) {
	bankID = strings.TrimSpace(bankID)
	if bankID == "" {
		return nil, NewBizError("请选择题库")
	}
	if _, err := s.banks.GetByID(ctx, bankID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("题库不存在或已删除")
		}
		return nil, WrapBizError("查询题库失败", err)
	}

	kList, err := s.knowledges.ListByBank(ctx, bankID)
	if err != nil {
		return nil, WrapBizError("查询题库知识点失败", err)
	}
	kCounts, err := s.knowledges.CountQuestionsByBank(ctx, bankID)
	if err != nil {
		return nil, WrapBizError("统计知识点题量失败", err)
	}
	uncategorized, err := s.practices.CountUncategorizedQuestions(ctx, bankID)
	if err != nil {
		return nil, WrapBizError("统计未分类试题数失败", err)
	}

	result := make([]PracticeKnowledgeOptionDTO, 0, len(kList)+1)
	for _, k := range kList {
		result = append(result, PracticeKnowledgeOptionDTO{
			KnowledgeID:   k.KnowledgeID,
			BankID:        k.BankID,
			KnowledgeName: k.KnowledgeName,
			KnowledgeSort: k.KnowledgeSort,
			QuestionCount: kCounts[k.KnowledgeID],
		})
	}
	if uncategorized > 0 {
		result = append(result, PracticeKnowledgeOptionDTO{
			KnowledgeID:   repo.UnclassifiedKnowledgeID,
			BankID:        bankID,
			KnowledgeName: "未分类",
			KnowledgeSort: 2147483647,
			QuestionCount: uncategorized,
		})
	}
	return result, nil
}

// StartBankPractice 按题库、题型、知识点与题量发起一场随机题库练习。
// 同人、同题库、同筛选条件（题型+知识点+抽题数量）下，若已存在进行中的练习则默认直接复用；
// 传入 restart=true 时自动结束旧的进行中练习并重新抽取一套。
func (s *TheoryPracticeService) StartBankPractice(ctx context.Context, principal port.Principal, in StartBankPracticeInput) (*PracticeDetailDTO, error) {
	bankID := strings.TrimSpace(in.BankID)
	if bankID == "" {
		return nil, NewBizError("请选择题库")
	}
	if in.QuestionCount < 0 || in.QuestionCount > PracticeMaxQuestions {
		return nil, NewBizError(fmt.Sprintf("单场练习最多 %d 题，0 表示全部", PracticeMaxQuestions))
	}

	qTypes, err := normalizePracticeQuestionTypes(in.QuestionTypes)
	if err != nil {
		return nil, err
	}
	kIDs := normalizePracticeKnowledgeIDs(in.KnowledgeIDs)

	// 事务外完成题库与知识点合法性校验。
	bank, err := s.banks.GetByID(ctx, bankID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("题库不存在或已删除")
		}
		return nil, WrapBizError("查询题库失败", err)
	}

	if len(kIDs) > 0 {
		kRows, err := s.knowledges.ListByBank(ctx, bankID)
		if err != nil {
			return nil, WrapBizError("查询题库知识点失败", err)
		}
		validK := make(map[string]bool, len(kRows))
		for _, k := range kRows {
			validK[k.KnowledgeID] = true
		}
		for _, kid := range kIDs {
			if kid != repo.UnclassifiedKnowledgeID && !validK[kid] {
				return nil, NewBizError("所选知识点不存在或不属于该题库")
			}
		}
	}

	// 快速路径：非强制重开时先检查是否已有同条件进行中的练习，命中则直接复用，免去重复抽题。
	if !in.Restart {
		runningList, err := s.practices.ListRunningBankPractices(ctx, principal.UserID, bankID, in.QuestionCount, false)
		if err != nil {
			return nil, WrapBizError("查询进行中的题库练习失败", err)
		}
		if matched := findMatchingBankPractices(runningList, qTypes, kIDs); len(matched) > 0 {
			detail, err := s.GetPracticeInfo(ctx, principal, matched[0].PracticeID)
			if err != nil {
				return nil, err
			}
			detail.Reused = true
			return detail, nil
		}
	}

	// 事务外完成抽题与快照组装，缩短事务持锁时间。
	candidates, err := s.practices.ListBankQuestionsForPractice(ctx, bankID, qTypes, kIDs)
	if err != nil {
		return nil, WrapBizError("查询符合条件的试题失败", err)
	}
	if len(candidates) == 0 {
		return nil, NewBizError("没有符合条件的题目")
	}

	selected := selectPracticeBankQuestions(candidates, in.QuestionCount)
	kNames, filePaths, err := s.loadQuestionMetaMaps(ctx, selected)
	if err != nil {
		return nil, err
	}

	practiceID := idgen.New()
	now := time.Now()
	pQuestions := make([]model.PracticeQuestion, 0, len(selected))
	var totalCents int64
	for i, q := range selected {
		totalCents += theory.Cents(q.DefaultScore)
		pQuestions = append(pQuestions, buildPracticeQuestionRow(practiceID, i+1, q, q.DefaultScore, kNames, filePaths))
	}

	cfgBytes, err := json.Marshal(practiceConfigJSON{
		QuestionTypes: qTypes,
		KnowledgeIDs:  kIDs,
		Order:         PracticeOrderRandom,
		QuestionCount: in.QuestionCount,
	})
	if err != nil {
		return nil, WrapBizError("序列化练习配置失败", err)
	}

	practice := &model.Practice{
		PracticeID:      practiceID,
		UserID:          principal.UserID,
		PracticeType:    model.PracticeTypeBank,
		Status:          model.PracticeStatusRunning,
		BankID:          bank.BankID,
		BankName:        bank.BankName,
		TotalScore:      float64(totalCents) / 100,
		DurationSeconds: 0,
		QuestionCount:   len(pQuestions),
		RequestedCount:  in.QuestionCount,
		Config:          string(cfgBytes),
		StartAt:         now,
		CreateAt:        now,
		UpdateAt:        now,
	}

	var reusedID string
	if err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		// 对当前用户加行锁并二次检查，防止快速连点并发创建多场同条件练习。
		if err := s.practices.LockUserRow(txCtx, principal.UserID); err != nil {
			return WrapBizError("锁定用户练习状态失败", err)
		}
		runningList, err := s.practices.ListRunningBankPractices(txCtx, principal.UserID, bankID, in.QuestionCount, true)
		if err != nil {
			return WrapBizError("查询进行中的题库练习失败", err)
		}
		matched := findMatchingBankPractices(runningList, qTypes, kIDs)
		if len(matched) > 0 {
			if !in.Restart {
				reusedID = matched[0].PracticeID
				return nil
			}
			// 强制重开：将同条件旧的进行中练习结算为已结束，保留历史记录。
			for _, old := range matched {
				counts, err := s.practices.CountQuestionProgress(txCtx, old.PracticeID)
				if err != nil {
					return WrapBizError("统计旧练习进度失败", err)
				}
				if _, err := s.practices.MarkFinished(txCtx, old.PracticeID, now, counts.AnsweredCount, counts.CorrectCount, nil, ""); err != nil {
					return WrapBizError("结束旧题库练习失败", err)
				}
			}
		}

		if err := s.practices.Create(txCtx, practice); err != nil {
			return WrapBizError("创建题库练习失败", err)
		}
		if err := s.practices.CreateQuestionsBatch(txCtx, pQuestions, 100); err != nil {
			return WrapBizError("写入题库练习试题快照失败", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	targetID := practiceID
	if reusedID != "" {
		targetID = reusedID
	}
	detail, err := s.GetPracticeInfo(ctx, principal, targetID)
	if err != nil {
		return nil, err
	}
	if reusedID != "" {
		detail.Reused = true
	}
	return detail, nil
}

// StartMockPractice 按指定试卷模板当前定义抽题发起一场模拟练习（独立于正式考核）。
func (s *TheoryPracticeService) StartMockPractice(ctx context.Context, principal port.Principal, in StartMockPracticeInput) (*PracticeDetailDTO, error) {
	paperID := strings.TrimSpace(in.PaperID)
	if paperID == "" {
		return nil, NewBizError("请选择试卷")
	}

	paper, err := s.papers.GetByID(ctx, paperID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("试卷不存在或已删除")
		}
		return nil, WrapBizError("查询试卷失败", err)
	}
	paperDef, err := s.paperService.BuildPaperDefinition(ctx, *paper)
	if err != nil {
		return nil, err
	}

	type pickedItem struct {
		questionID string
		score      float64
	}
	picks := make([]pickedItem, 0, paperDef.QuestionCount())
	if paperDef.Mode == theory.ModeFixed {
		items := append([]theory.PaperQuestion(nil), paperDef.Questions...)
		sort.SliceStable(items, func(i, j int) bool { return items[i].Sort < items[j].Sort })
		for _, item := range items {
			picks = append(picks, pickedItem{
				questionID: item.QuestionID.String(),
				score:      item.Score,
			})
		}
	} else {
		pool, err := s.paperService.loadPoolQuestions(ctx, paper.BankID)
		if err != nil {
			return nil, err
		}
		drawn, err := theory.Draw(paperDef.Rules, pool, newTheoryRand())
		if err != nil {
			return nil, NewBizError(fmt.Sprintf("题库题量不足以按试卷规则抽题（%s）", err.Error()))
		}
		order := make([]int, len(paperDef.Rules))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(a, b int) bool { return paperDef.Rules[order[a]].Sort < paperDef.Rules[order[b]].Sort })
		for _, idx := range order {
			for _, qid := range drawn[idx] {
				picks = append(picks, pickedItem{
					questionID: qid.String(),
					score:      paperDef.Rules[idx].ScoreEach,
				})
			}
		}
	}

	if len(picks) == 0 {
		return nil, NewBizError("试卷当前没有可抽取的题目")
	}

	qIDs := make([]string, 0, len(picks))
	for _, p := range picks {
		qIDs = append(qIDs, p.questionID)
	}
	qRows, err := s.questions.ListByIDs(ctx, qIDs)
	if err != nil {
		return nil, WrapBizError("查询模拟练习试题失败", err)
	}
	qByID := make(map[string]model.Question, len(qRows))
	for _, q := range qRows {
		qByID[q.QuestionID] = q
	}
	kNames, filePaths, err := s.loadQuestionMetaMaps(ctx, qRows)
	if err != nil {
		return nil, err
	}

	practiceID := idgen.New()
	pQuestions := make([]model.PracticeQuestion, 0, len(picks))
	for i, item := range picks {
		q, ok := qByID[item.questionID]
		if !ok {
			return nil, NewBizError(fmt.Sprintf("试卷中的第 %d 道试题不存在或已删除，请调整试卷后再模拟", i+1))
		}
		pQuestions = append(pQuestions, buildPracticeQuestionRow(practiceID, i+1, q, item.score, kNames, filePaths))
	}

	bankName := ""
	if bankNames, err := s.banks.MapNamesByIDs(ctx, []string{paper.BankID}); err == nil {
		bankName = bankNames[paper.BankID]
	}

	cfgBytes, err := json.Marshal(practiceConfigJSON{PaperMode: paperDef.Mode})
	if err != nil {
		return nil, WrapBizError("序列化模拟练习配置失败", err)
	}

	now := time.Now()
	var deadlineAt *time.Time
	if paper.DurationSeconds > 0 {
		d := now.Add(time.Duration(paper.DurationSeconds) * time.Second)
		deadlineAt = &d
	}
	paperIDCopy := paper.PaperID
	practice := &model.Practice{
		PracticeID:      practiceID,
		UserID:          principal.UserID,
		PracticeType:    model.PracticeTypeMock,
		Status:          model.PracticeStatusRunning,
		BankID:          paper.BankID,
		BankName:        bankName,
		PaperID:         &paperIDCopy,
		PaperName:       paper.PaperName,
		GradeScale:      paper.GradeScale,
		PassScore:       paper.PassScore,
		GoodScore:       paper.GoodScore,
		ExcellentScore:  paper.ExcellentScore,
		TotalScore:      paper.TotalScore,
		DurationSeconds: paper.DurationSeconds,
		QuestionCount:   len(pQuestions),
		Config:          string(cfgBytes),
		StartAt:         now,
		DeadlineAt:      deadlineAt,
		CreateAt:        now,
		UpdateAt:        now,
	}

	if err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		if err := s.practices.Create(txCtx, practice); err != nil {
			return WrapBizError("创建模拟练习失败", err)
		}
		if err := s.practices.CreateQuestionsBatch(txCtx, pQuestions, 100); err != nil {
			return WrapBizError("写入模拟练习试题快照失败", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return s.GetPracticeInfo(ctx, principal, practiceID)
}

// GetPracticeInfo 查询当前登录人的练习详情；若模拟练习已过截止时间则惰性触发自动结算。
func (s *TheoryPracticeService) GetPracticeInfo(ctx context.Context, principal port.Principal, practiceID string) (*PracticeDetailDTO, error) {
	practiceID = strings.TrimSpace(practiceID)
	if practiceID == "" {
		return nil, NewBizError("请传入练习 practice_id")
	}

	practice, err := s.practices.GetByID(ctx, practiceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("练习不存在或已删除")
		}
		return nil, WrapBizError("查询练习失败", err)
	}
	if practice.UserID != principal.UserID {
		return nil, NewBizError("无权查看该练习")
	}

	now := time.Now()
	if practice.Status == model.PracticeStatusRunning && practice.DeadlineAt != nil && !now.Before(*practice.DeadlineAt) {
		if _, err := s.settlePractice(ctx, practice.PracticeID); err != nil {
			return nil, err
		}
		if refreshed, rErr := s.practices.GetByID(ctx, practice.PracticeID); rErr == nil {
			practice = refreshed
		}
		now = time.Now()
	}

	qRows, err := s.practices.ListQuestions(ctx, practice.PracticeID)
	if err != nil {
		return nil, WrapBizError("查询练习题目失败", err)
	}
	return buildPracticeDetailDTO(*practice, qRows, now), nil
}

// SavePracticeAnswer 保存单题作答：
// - 题库练习：每题仅可提交一次，提交后即时判分并返回标准答案、解析与下一题 ID；
// - 模拟练习：支持修改与清空作答，不提前暴露答案与解析；若已超时则在独立事务自动结算。
func (s *TheoryPracticeService) SavePracticeAnswer(ctx context.Context, principal port.Principal, in PracticeAnswerInput) (*PracticeAnswerResult, error) {
	practiceID := strings.TrimSpace(in.PracticeID)
	qKey := strings.TrimSpace(in.ID)
	if qKey == "" {
		qKey = strings.TrimSpace(in.QuestionID)
	}
	if practiceID == "" || qKey == "" {
		return nil, NewBizError("请传入练习 practice_id 和试题 id")
	}

	var result *PracticeAnswerResult
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		practice, err := s.practices.GetByIDForUpdate(txCtx, practiceID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("练习不存在或已删除")
			}
			return WrapBizError("锁定练习失败", err)
		}
		if practice.UserID != principal.UserID {
			return NewBizError("无权操作该练习")
		}
		if practice.Status != model.PracticeStatusRunning {
			return NewBizError("练习已结束，不能继续作答")
		}
		now := time.Now()
		if practice.DeadlineAt != nil && !now.Before(*practice.DeadlineAt) {
			return errPracticeExpired
		}

		q, err := s.practices.GetQuestion(txCtx, practice.PracticeID, qKey)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("练习试题不存在")
			}
			return WrapBizError("查询练习试题失败", err)
		}

		options := make([]theory.Option, 0)
		if strings.TrimSpace(q.QuestionOptions) != "" {
			if err := json.Unmarshal([]byte(q.QuestionOptions), &options); err != nil {
				return WrapBizError("解析题目选项失败", err)
			}
		}
		qType := int(q.QuestionType)
		normAns, err := theory.NormalizeUserAnswer(qType, q.Stem, options, in.UserAnswer)
		if err != nil {
			return NewBizError(err.Error())
		}
		answered := theory.Answered(qType, normAns)

		switch practice.PracticeType {
		case model.PracticeTypeBank:
			if !answered {
				return NewBizError("请作答后再提交")
			}
			if q.Answered {
				return NewBizError("本题已作答，如需重做请重新开始一场练习")
			}
			var stdAns theory.Answer
			if strings.TrimSpace(q.QuestionAnswer) != "" {
				if err := json.Unmarshal([]byte(q.QuestionAnswer), &stdAns); err != nil {
					return WrapBizError("解析标准答案失败", err)
				}
			}
			isCorrect := theory.Grade(qType, stdAns, normAns)
			gotScore := 0.0
			if isCorrect {
				gotScore = theory.Round2(q.Score)
			}
			rawAns, err := json.Marshal(normAns)
			if err != nil {
				return WrapBizError("序列化作答内容失败", err)
			}
			affected, err := s.practices.UpdateBankQuestionAnswer(txCtx, q.ID, string(rawAns), isCorrect, gotScore, now)
			if err != nil {
				return WrapBizError("保存题库练习作答失败", err)
			}
			if affected == 0 {
				return NewBizError("本题已作答或练习已结束，如需重做请重新开始一场练习")
			}
			counts, err := s.practices.CountQuestionProgress(txCtx, practice.PracticeID)
			if err != nil {
				return WrapBizError("统计练习进度失败", err)
			}
			if err := s.practices.UpdateCounts(txCtx, practice.PracticeID, counts.AnsweredCount, counts.CorrectCount); err != nil {
				return WrapBizError("更新练习进度失败", err)
			}
			nextIDStr, err := s.practices.FindFirstUnansweredID(txCtx, practice.PracticeID)
			if err != nil {
				return WrapBizError("查询下一题失败", err)
			}
			var nextID *string
			if nextIDStr != "" {
				nextID = &nextIDStr
			}
			result = &PracticeAnswerResult{
				ID:               q.ID,
				Answered:         true,
				UserAnswer:       normAns,
				IsCorrect:        &isCorrect,
				GotScore:         &gotScore,
				Answer:           &stdAns,
				AnswerText:       theory.AnswerText(qType, stdAns),
				Analysis:         q.Analysis,
				AnsweredCount:    counts.AnsweredCount,
				CorrectCount:     counts.CorrectCount,
				NextID:           nextID,
				ServerNow:        FormatTime(now),
				RemainingSeconds: computePracticeRemainingSeconds(practice.Status, practice.DeadlineAt, now),
			}
			return nil

		case model.PracticeTypeMock:
			var savePtr *string
			var answerAt *time.Time
			if answered {
				rawAns, err := json.Marshal(normAns)
				if err != nil {
					return WrapBizError("序列化作答内容失败", err)
				}
				s := string(rawAns)
				savePtr = &s
				t := now
				answerAt = &t
			}
			if err := s.practices.UpdateMockQuestionAnswer(txCtx, q.ID, savePtr, answered, answerAt); err != nil {
				return WrapBizError("保存模拟练习作答失败", err)
			}
			counts, err := s.practices.CountQuestionProgress(txCtx, practice.PracticeID)
			if err != nil {
				return WrapBizError("统计模拟练习进度失败", err)
			}
			if err := s.practices.UpdateCounts(txCtx, practice.PracticeID, counts.AnsweredCount, counts.CorrectCount); err != nil {
				return WrapBizError("更新模拟练习进度失败", err)
			}
			result = &PracticeAnswerResult{
				ID:               q.ID,
				Answered:         answered,
				UserAnswer:       normAns,
				AnsweredCount:    counts.AnsweredCount,
				CorrectCount:     0,
				ServerNow:        FormatTime(now),
				RemainingSeconds: computePracticeRemainingSeconds(practice.Status, practice.DeadlineAt, now),
			}
			return nil

		default:
			return NewBizError("练习类型无效")
		}
	})

	if errors.Is(err, errPracticeExpired) {
		if _, sErr := s.settlePractice(ctx, practiceID); sErr != nil {
			return nil, sErr
		}
		return nil, NewBizError("练习时间已到，系统已自动交卷")
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

// FinishPractice 结束当前练习并结算成绩（重复调用幂等，结束后返回完整解析与成绩）。
func (s *TheoryPracticeService) FinishPractice(ctx context.Context, principal port.Principal, practiceID string) (*PracticeDetailDTO, error) {
	practiceID = strings.TrimSpace(practiceID)
	if practiceID == "" {
		return nil, NewBizError("请传入练习 practice_id")
	}
	practice, err := s.practices.GetByID(ctx, practiceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("练习不存在或已删除")
		}
		return nil, WrapBizError("查询练习失败", err)
	}
	if practice.UserID != principal.UserID {
		return nil, NewBizError("无权操作该练习")
	}
	if practice.Status == model.PracticeStatusRunning {
		if _, err := s.settlePractice(ctx, practice.PracticeID); err != nil {
			return nil, err
		}
	}
	return s.GetPracticeInfo(ctx, principal, practice.PracticeID)
}

// ListPractices 分页查询当前登录人的理论练习历史（先惰性结算本人已超时的模拟练习）。
func (s *TheoryPracticeService) ListPractices(ctx context.Context, principal port.Principal, in PracticeListInput) (*repo.PageResult[PracticeListItemDTO], error) {
	if dueIDs, err := s.practices.ListDueTimeoutIDsByUser(ctx, principal.UserID, 100); err == nil {
		for _, id := range dueIDs {
			_, _ = s.settlePractice(ctx, id)
		}
	}

	pageRes, err := s.practices.ListByUser(ctx, repo.PracticeListFilter{
		PageQuery:    repo.PageQuery{Page: in.Page, PageSize: in.PageSize},
		UserID:       principal.UserID,
		PracticeType: in.PracticeType,
		Status:       in.Status,
	})
	if err != nil {
		return nil, WrapBizError("查询练习历史失败", err)
	}

	now := time.Now()
	items := make([]PracticeListItemDTO, 0, len(pageRes.List))
	for _, p := range pageRes.List {
		items = append(items, PracticeListItemDTO{
			PracticeID:       p.PracticeID,
			PracticeType:     int(p.PracticeType),
			PracticeTypeName: practiceTypeName(p.PracticeType),
			Status:           int(p.Status),
			StatusName:       practiceStatusName(p.Status),
			BankID:           p.BankID,
			BankName:         p.BankName,
			PaperID:          p.PaperID,
			PaperName:        p.PaperName,
			GradeScale:       int(p.GradeScale),
			GradeScaleName:   gradeScaleLabel(int(p.GradeScale)),
			TotalScore:       p.TotalScore,
			DurationSeconds:  p.DurationSeconds,
			QuestionCount:    p.QuestionCount,
			AnsweredCount:    p.AnsweredCount,
			CorrectCount:     p.CorrectCount,
			Score:            p.Score,
			LevelCode:        p.LevelCode,
			LevelName:        theory.LevelLabel(p.LevelCode),
			CorrectRate:      computePracticeCorrectRate(p.CorrectCount, p.AnsweredCount),
			StartAt:          FormatTime(p.StartAt),
			DeadlineAt:       formatOptionalTimePtr(p.DeadlineAt),
			FinishAt:         formatOptionalTimePtr(p.FinishAt),
			RemainingSeconds: computePracticeRemainingSeconds(p.Status, p.DeadlineAt, now),
		})
	}

	return &repo.PageResult[PracticeListItemDTO]{
		List:     items,
		Total:    pageRes.Total,
		Page:     pageRes.Page,
		PageSize: pageRes.PageSize,
	}, nil
}

// ---------- 后台超时自动结算协程 ----------

// SettleExpiredPractices 扫描并自动结算所有已过截止时间的进行中模拟练习，返回本次实际结算条数。
func (s *TheoryPracticeService) SettleExpiredPractices(ctx context.Context, limit int) (int, error) {
	return s.settleExpiredPractices(ctx, limit, nil)
}

func (s *TheoryPracticeService) settleExpiredPractices(ctx context.Context, batchSize int, onItemErr func(error)) (int, error) {
	if batchSize <= 0 {
		batchSize = 100
	}
	const maxBatches = 10
	settledTotal := 0
	var cursorDeadline *time.Time
	cursorID := ""

	for batch := 0; batch < maxBatches; batch++ {
		if ctx.Err() != nil {
			return settledTotal, ctx.Err()
		}
		items, err := s.practices.ListDueTimeoutItemsAfter(ctx, cursorDeadline, cursorID, batchSize)
		if err != nil {
			return settledTotal, err
		}
		if len(items) == 0 {
			break
		}
		for _, item := range items {
			settled, err := s.settlePractice(ctx, item.ID)
			if err != nil {
				if onItemErr != nil && ctx.Err() == nil {
					onItemErr(fmt.Errorf("超时自动结算练习 %s 失败: %w", item.ID, err))
				}
				continue
			}
			if settled {
				settledTotal++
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
	return settledTotal, nil
}

// StartTimeoutFinishLoop 启动后台定时协程，周期性自动结算已超时的模拟练习（启动时立即补偿一次）。
func (s *TheoryPracticeService) StartTimeoutFinishLoop(ctx context.Context, interval time.Duration, onError func(error), onSettled func(int)) {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	runOnce := func() {
		defer func() {
			if rec := recover(); rec != nil && onError != nil && ctx.Err() == nil {
				onError(fmt.Errorf("模拟练习超时自动结算发生 panic: %v", rec))
			}
		}()
		runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		n, err := s.settleExpiredPractices(runCtx, 100, onError)
		if err != nil {
			if onError != nil && ctx.Err() == nil {
				onError(err)
			}
			return
		}
		if n > 0 && onSettled != nil {
			onSettled(n)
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

// ---------- 内部结算与辅助函数 ----------

// settlePractice 在独立事务内对进行中练习执行幂等结算：
// 题库练习汇总已答/答对数；模拟练习按整数分统一判分、分桶批量写回并换算等级；返回本次是否实际完成结算。
func (s *TheoryPracticeService) settlePractice(ctx context.Context, practiceID string) (bool, error) {
	settled := false
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		practice, err := s.practices.GetByIDForUpdate(txCtx, practiceID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("练习不存在或已删除")
			}
			return WrapBizError("锁定练习失败", err)
		}
		if practice.Status != model.PracticeStatusRunning {
			return nil
		}
		qRows, err := s.practices.ListQuestions(txCtx, practice.PracticeID)
		if err != nil {
			return WrapBizError("查询练习题目失败", err)
		}
		now := time.Now()
		switch practice.PracticeType {
		case model.PracticeTypeBank:
			answered, correct := 0, 0
			for _, row := range qRows {
				if row.Answered {
					answered++
				}
				if row.IsCorrect != nil && *row.IsCorrect {
					correct++
				}
			}
			affected, err := s.practices.MarkFinished(txCtx, practice.PracticeID, now, answered, correct, nil, "")
			if err != nil {
				return err
			}
			settled = affected > 0
			return nil

		case model.PracticeTypeMock:
			patches, totalScore, answeredCount, correctCount, err := gradePracticeQuestions(qRows)
			if err != nil {
				return err
			}
			if err := s.practices.BatchUpdateQuestionGrades(txCtx, patches); err != nil {
				return WrapBizError("写回模拟练习判分结果失败", err)
			}
			level := theory.Level(theory.Paper{
				GradeScale:     int(practice.GradeScale),
				PassScore:      practice.PassScore,
				GoodScore:      practice.GoodScore,
				ExcellentScore: practice.ExcellentScore,
				TotalScore:     practice.TotalScore,
			}, totalScore)
			affected, err := s.practices.MarkFinished(txCtx, practice.PracticeID, now, answeredCount, correctCount, &totalScore, level)
			if err != nil {
				return err
			}
			settled = affected > 0
			return nil

		default:
			return NewBizError("练习类型无效")
		}
	})
	return settled, err
}

// loadQuestionMetaMaps 批量加载试题关联的知识点名称与配图路径映射。
func (s *TheoryPracticeService) loadQuestionMetaMaps(ctx context.Context, questions []model.Question) (map[string]string, map[string]string, error) {
	kIDs := make([]string, 0)
	fIDs := make([]string, 0)
	for _, q := range questions {
		if q.KnowledgeID != nil && strings.TrimSpace(*q.KnowledgeID) != "" {
			kIDs = append(kIDs, *q.KnowledgeID)
		}
		if q.ImageFileID != nil && strings.TrimSpace(*q.ImageFileID) != "" {
			fIDs = append(fIDs, *q.ImageFileID)
		}
	}
	kNames, err := s.knowledges.MapNamesByIDs(ctx, kIDs)
	if err != nil {
		return nil, nil, WrapBizError("查询知识点名称失败", err)
	}
	filePaths, err := s.files.MapPathsByIDs(ctx, fIDs)
	if err != nil {
		return nil, nil, WrapBizError("查询试题配图失败", err)
	}
	return kNames, filePaths, nil
}

// buildPracticeQuestionRow 将题库原题转换为练习题目快照行。
func buildPracticeQuestionRow(practiceID string, sortNo int, q model.Question, score float64, kNames, filePaths map[string]string) model.PracticeQuestion {
	kName := "未分类"
	if q.KnowledgeID != nil && strings.TrimSpace(*q.KnowledgeID) != "" {
		if name := kNames[*q.KnowledgeID]; name != "" {
			kName = name
		}
	}
	imgPath := ""
	if q.ImageFileID != nil && strings.TrimSpace(*q.ImageFileID) != "" {
		imgPath = filePaths[*q.ImageFileID]
	}
	return model.PracticeQuestion{
		ID:              idgen.New(),
		PracticeID:      practiceID,
		QuestionID:      q.QuestionID,
		QuestionSort:    sortNo,
		QuestionType:    q.QuestionType,
		KnowledgeName:   kName,
		Stem:            q.Stem,
		ImageFileID:     q.ImageFileID,
		ImagePath:       imgPath,
		QuestionOptions: q.QuestionOptions,
		QuestionAnswer:  q.QuestionAnswer,
		Analysis:        q.Analysis,
		Score:           theory.Round2(score),
		Answered:        false,
	}
}

// selectPracticeBankQuestions 随机打乱候选试题并按题量上限截取题库练习试题。
func selectPracticeBankQuestions(candidates []model.Question, requestedCount int) []model.Question {
	selected := append([]model.Question(nil), candidates...)
	rng := newTheoryRand()
	rng.Shuffle(len(selected), func(i, j int) {
		selected[i], selected[j] = selected[j], selected[i]
	})
	limit := requestedCount
	if limit <= 0 || limit > PracticeMaxQuestions {
		limit = PracticeMaxQuestions
	}
	if len(selected) > limit {
		selected = selected[:limit]
	}
	return selected
}

// findMatchingBankPractices 从进行中的题库练习列表中筛出筛选条件（题型 + 知识点）完全一致的记录。
func findMatchingBankPractices(list []model.Practice, qTypes []int, kIDs []string) []model.Practice {
	matched := make([]model.Practice, 0)
	for _, p := range list {
		if matchBankPracticeConfig(p.Config, qTypes, kIDs) {
			matched = append(matched, p)
		}
	}
	return matched
}

// matchBankPracticeConfig 对比已落库练习配置与规范化后的题型、知识点筛选条件是否一致。
func matchBankPracticeConfig(rawConfig string, qTypes []int, kIDs []string) bool {
	var cfg practiceConfigJSON
	if strings.TrimSpace(rawConfig) != "" {
		if err := json.Unmarshal([]byte(rawConfig), &cfg); err != nil {
			return false
		}
	}
	cfgTypes, err := normalizePracticeQuestionTypes(cfg.QuestionTypes)
	if err != nil {
		return false
	}
	cfgKIDs := normalizePracticeKnowledgeIDs(cfg.KnowledgeIDs)
	if len(cfgTypes) != len(qTypes) || len(cfgKIDs) != len(kIDs) {
		return false
	}
	for i := range qTypes {
		if cfgTypes[i] != qTypes[i] {
			return false
		}
	}
	for i := range kIDs {
		if cfgKIDs[i] != kIDs[i] {
			return false
		}
	}
	return true
}

// gradePracticeQuestions 对模拟练习整套题目执行判分，返回分桶补丁、总分（整数分累加）、已答题数与答对题数。
func gradePracticeQuestions(questions []model.PracticeQuestion) ([]repo.QuestionGradePatch, float64, int, int, error) {
	patches := make([]repo.QuestionGradePatch, 0, len(questions))
	var totalCents int64
	answeredCount := 0
	correctCount := 0

	for _, q := range questions {
		var ans theory.Answer
		if err := json.Unmarshal([]byte(q.QuestionAnswer), &ans); err != nil {
			return nil, 0, 0, 0, WrapBizError(fmt.Sprintf("解析第 %d 题标准答案失败", q.QuestionSort), err)
		}

		var uAns theory.UserAnswer
		if q.UserAnswer != nil && strings.TrimSpace(*q.UserAnswer) != "" {
			if err := json.Unmarshal([]byte(*q.UserAnswer), &uAns); err != nil {
				return nil, 0, 0, 0, WrapBizError(fmt.Sprintf("解析第 %d 题作答内容失败", q.QuestionSort), err)
			}
		}
		qType := int(q.QuestionType)
		if theory.Answered(qType, uAns) {
			answeredCount++
		}
		ok := theory.Grade(qType, ans, uAns)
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
	return patches, float64(totalCents) / 100, answeredCount, correctCount, nil
}

// buildPracticeQuestionDTO 将练习题目模型转换为 DTO；reveal=false 时隐藏标准答案、解析与判分。
func buildPracticeQuestionDTO(q model.PracticeQuestion, reveal bool) PracticeQuestionDTO {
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
	if q.UserAnswer != nil && strings.TrimSpace(*q.UserAnswer) != "" {
		var uAns theory.UserAnswer
		if err := json.Unmarshal([]byte(*q.UserAnswer), &uAns); err == nil {
			uAnsPtr = &uAns
		}
	}

	dto := PracticeQuestionDTO{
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
		Answered:         q.Answered,
		AnswerAt:         formatOptionalTimePtr(q.AnswerAt),
	}
	if reveal {
		var ans theory.Answer
		if strings.TrimSpace(q.QuestionAnswer) != "" {
			_ = json.Unmarshal([]byte(q.QuestionAnswer), &ans)
		}
		dto.Answer = &ans
		dto.AnswerText = theory.AnswerText(qType, ans)
		dto.Analysis = q.Analysis
		dto.IsCorrect = q.IsCorrect
		dto.GotScore = q.GotScore
	}
	return dto
}

// buildPracticeDetailDTO 组装练习完整详情 DTO。
func buildPracticeDetailDTO(p model.Practice, qRows []model.PracticeQuestion, now time.Time) *PracticeDetailDTO {
	revealAll := p.Status != model.PracticeStatusRunning
	questions := make([]PracticeQuestionDTO, 0, len(qRows))
	for _, q := range qRows {
		reveal := revealAll || (p.PracticeType == model.PracticeTypeBank && q.Answered)
		questions = append(questions, buildPracticeQuestionDTO(q, reveal))
	}

	order := ""
	if p.PracticeType == model.PracticeTypeBank {
		order = PracticeOrderRandom
	}

	return &PracticeDetailDTO{
		PracticeID:       p.PracticeID,
		PracticeType:     int(p.PracticeType),
		PracticeTypeName: practiceTypeName(p.PracticeType),
		Status:           int(p.Status),
		StatusName:       practiceStatusName(p.Status),
		BankID:           p.BankID,
		BankName:         p.BankName,
		PaperID:          p.PaperID,
		PaperName:        p.PaperName,
		Order:            order,
		GradeScale:       int(p.GradeScale),
		GradeScaleName:   gradeScaleLabel(int(p.GradeScale)),
		PassScore:        p.PassScore,
		GoodScore:        p.GoodScore,
		ExcellentScore:   p.ExcellentScore,
		TotalScore:       p.TotalScore,
		DurationSeconds:  p.DurationSeconds,
		QuestionCount:    p.QuestionCount,
		AnsweredCount:    p.AnsweredCount,
		CorrectCount:     p.CorrectCount,
		RequestedCount:   p.RequestedCount,
		Score:            p.Score,
		LevelCode:        p.LevelCode,
		LevelName:        theory.LevelLabel(p.LevelCode),
		CorrectRate:      computePracticeCorrectRate(p.CorrectCount, p.AnsweredCount),
		StartAt:          FormatTime(p.StartAt),
		DeadlineAt:       formatOptionalTimePtr(p.DeadlineAt),
		FinishAt:         formatOptionalTimePtr(p.FinishAt),
		ServerNow:        FormatTime(now),
		RemainingSeconds: computePracticeRemainingSeconds(p.Status, p.DeadlineAt, now),
		Questions:        questions,
	}
}

func normalizePracticeQuestionTypes(values []int) ([]int, error) {
	out := make([]int, 0, len(values))
	seen := make(map[int]bool, len(values))
	for _, v := range values {
		if theory.TypeName(v) == "" {
			return nil, NewBizError("题型参数无效")
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Ints(out)
	return out, nil
}

func normalizePracticeKnowledgeIDs(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			trimmed = repo.UnclassifiedKnowledgeID
		}
		if !seen[trimmed] {
			seen[trimmed] = true
			out = append(out, trimmed)
		}
	}
	sort.Strings(out)
	return out
}

func practiceTypeName(t int16) string {
	switch t {
	case model.PracticeTypeBank:
		return "题库练习"
	case model.PracticeTypeMock:
		return "模拟练习"
	default:
		return "未知"
	}
}

func practiceStatusName(s int16) string {
	switch s {
	case model.PracticeStatusRunning:
		return "进行中"
	case model.PracticeStatusFinished:
		return "已完成"
	default:
		return "未知"
	}
}

func computePracticeCorrectRate(correct, answered int) float64 {
	if answered <= 0 {
		return 0
	}
	return theory.Round2(float64(correct) / float64(answered) * 100)
}

func computePracticeRemainingSeconds(status int16, deadlineAt *time.Time, now time.Time) int {
	if status != model.PracticeStatusRunning {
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
