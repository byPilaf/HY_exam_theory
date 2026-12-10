package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"exam-theory/internal/db"
	"exam-theory/internal/idgen"
	"exam-theory/internal/model"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TheoryPaperService 理论试卷模板管理与预览业务服务。
// 试抽预览、试卷定义组装、题池加载与规则解码拆分在同包的 theory_paper_preview.go。
type TheoryPaperService struct {
	tx         db.TxManager        // 统一事务管理器
	papers     *repo.PaperRepo     // 试卷仓储
	banks      *repo.BankRepo      // 题库仓储
	knowledges *repo.KnowledgeRepo // 知识点仓储
	questions  *repo.QuestionRepo  // 试题仓储
	files      *repo.FileRepo      // 文件元数据仓储
}

// NewTheoryPaperService 创建试卷管理业务服务实例。
func NewTheoryPaperService(
	tx db.TxManager,
	papers *repo.PaperRepo,
	banks *repo.BankRepo,
	knowledges *repo.KnowledgeRepo,
	questions *repo.QuestionRepo,
	files *repo.FileRepo,
) *TheoryPaperService {
	return &TheoryPaperService{
		tx:         tx,
		papers:     papers,
		banks:      banks,
		knowledges: knowledges,
		questions:  questions,
		files:      files,
	}
}

// ---------- 请求入参 ----------

// PaperQuestionInput 固定卷保存时的单道试题配置。
type PaperQuestionInput struct {
	QuestionID string  `json:"question_id"` // 试题 ID（UUID）
	Score      float64 `json:"score"`       // 该题在本试卷中的分值
	Sort       int     `json:"sort"`        // 排序号（可选，未传时按数组顺序编排）
}

// PaperRuleInput 随机卷保存时的单条抽题规则配置。
type PaperRuleInput struct {
	QuestionType  *int      `json:"question_type"`  // 限定题型（为空表示不限）
	KnowledgeIDs  []string  `json:"knowledge_ids"`  // 限定知识点 ID 列表（全零 UUID 表示未分类，空数组表示不限）
	DefaultScores []float64 `json:"default_scores"` // 限定默认分值列表（空数组表示不限）
	PickCount     int       `json:"pick_count"`     // 本规则抽取题量
	ScoreEach     float64   `json:"score_each"`     // 本规则每题分值
	Sort          int       `json:"sort"`           // 规则排序号（可选，未传时按数组顺序编排）
}

// PaperSaveInput 新增或编辑试卷请求入参。
type PaperSaveInput struct {
	PaperID         string               `json:"paper_id"`         // 试卷 ID（编辑时必填）
	PaperName       string               `json:"paper_name"`       // 试卷名称（必填，不超过 50 字）
	PaperDetail     string               `json:"paper_detail"`     // 试卷说明（选填，不超过 500 字）
	BankID          string               `json:"bank_id"`          // 来源题库 ID（必填）
	TotalScore      float64              `json:"total_score"`      // 试卷满分分值
	GradeScale      int                  `json:"grade_scale"`      // 评定制：4 四级制 / 2 两级制
	ExcellentScore  float64              `json:"excellent_score"`  // 优秀分数线（四级制必填）
	GoodScore       float64              `json:"good_score"`       // 良好分数线（四级制必填）
	PassScore       float64              `json:"pass_score"`       // 及格/合格分数线
	DurationSeconds int                  `json:"duration_seconds"` // 答题时长（秒，0 表示不限时）
	PaperMode       int                  `json:"paper_mode"`       // 组卷模式：1 固定试题 / 2 随机试题
	Questions       []PaperQuestionInput `json:"questions"`        // 固定卷试题列表（固定卷必填）
	Rules           []PaperRuleInput     `json:"rules"`            // 随机卷抽题规则列表（随机卷必填）
}

// PaperListInput 试卷分页查询请求入参。
type PaperListInput struct {
	Keyword    string `json:"keyword"`     // 关键字（匹配试卷名称或说明）
	BankID     string `json:"bank_id"`     // 来源题库 ID 筛选
	PaperMode  int    `json:"paper_mode"`  // 组卷模式筛选（0 不限 / 1 固定卷 / 2 随机卷）
	GradeScale int    `json:"grade_scale"` // 评定制筛选（0 不限 / 4 四级制 / 2 两级制）
	Page       int    `json:"page"`        // 页码（从 1 开始）
	PageSize   int    `json:"page_size"`   // 每页条数
}

// ---------- 响应 DTO ----------

// PaperDTO 试卷列表与基础详情返回结构。
type PaperDTO struct {
	PaperID         string  `json:"paper_id"`         // 试卷主键 UUID
	PaperName       string  `json:"paper_name"`       // 试卷名称
	PaperDetail     string  `json:"paper_detail"`     // 试卷说明
	BankID          string  `json:"bank_id"`          // 来源题库 ID
	BankName        string  `json:"bank_name"`        // 来源题库名称
	TotalScore      float64 `json:"total_score"`      // 试卷满分分值
	GradeScale      int     `json:"grade_scale"`      // 评定制代码（4 四级制 / 2 两级制）
	GradeScaleName  string  `json:"grade_scale_name"` // 评定制中文名称
	ExcellentScore  float64 `json:"excellent_score"`  // 优秀分数线
	GoodScore       float64 `json:"good_score"`       // 良好分数线
	PassScore       float64 `json:"pass_score"`       // 及格/合格分数线
	DurationSeconds int     `json:"duration_seconds"` // 答题时长（秒，0 表示不限时）
	PaperMode       int     `json:"paper_mode"`       // 组卷模式代码（1 固定试题 / 2 随机试题）
	PaperModeName   string  `json:"paper_mode_name"`  // 组卷模式中文名称
	QuestionCount   int     `json:"question_count"`   // 试卷题量
	HasSurplus      bool    `json:"has_surplus"`      // 随机卷是否留有题量余量（false 且为随机卷表示每次抽题相同）
	ExamCount       int     `json:"exam_count"`       // 关联未删除考核场次数
	CreateAt        string  `json:"create_at"`        // 创建时间（YYYY-MM-DD HH:mm:ss）
	UpdateAt        string  `json:"update_at"`        // 更新时间（YYYY-MM-DD HH:mm:ss）
}

// PaperQuestionItemDTO 固定卷详情中的单道试题摘要。
type PaperQuestionItemDTO struct {
	ID               string  `json:"id"`                 // 明细主键 UUID
	QuestionID       string  `json:"question_id"`        // 试题主键 UUID
	Score            float64 `json:"score"`              // 本试卷中设定的分值
	Sort             int     `json:"sort"`               // 试卷内排序号
	QuestionType     int     `json:"question_type"`      // 题型代码
	QuestionTypeName string  `json:"question_type_name"` // 题型中文名称
	KnowledgeID      *string `json:"knowledge_id"`       // 知识点 ID（为空表示未分类）
	KnowledgeName    string  `json:"knowledge_name"`     // 知识点名称
	DefaultScore     float64 `json:"default_score"`      // 试题默认分值
	Stem             string  `json:"stem"`               // 题干内容
	Deleted          bool    `json:"deleted"`            // 原试题是否已软删除或不存在
}

// PaperRuleItemDTO 随机卷详情中的单条抽题规则明细。
type PaperRuleItemDTO struct {
	RuleID           string    `json:"rule_id"`            // 规则主键 UUID
	QuestionType     *int      `json:"question_type"`      // 限定题型（为空表示不限）
	QuestionTypeName string    `json:"question_type_name"` // 限定题型中文名称（不限时为“全部题型”）
	KnowledgeIDs     []string  `json:"knowledge_ids"`      // 限定知识点 ID 列表（全零 UUID 表示未分类）
	KnowledgeNames   []string  `json:"knowledge_names"`    // 限定知识点名称列表（与 knowledge_ids 一一对应）
	DefaultScores    []float64 `json:"default_scores"`     // 限定默认分值列表
	PickCount        int       `json:"pick_count"`         // 抽取题量
	ScoreEach        float64   `json:"score_each"`         // 每题分值
	Sort             int       `json:"sort"`               // 规则排序号
	CandidateCount   int       `json:"candidate_count"`    // 当前题库中符合本规则的候选试题数量
}

// PaperInfoDTO 试卷完整详情返回结构。
type PaperInfoDTO struct {
	PaperDTO
	Questions []PaperQuestionItemDTO `json:"questions"` // 固定卷试题明细（随机卷为空数组）
	Rules     []PaperRuleItemDTO     `json:"rules"`     // 随机卷抽题规则明细（固定卷为空数组）
}

// ---------- 业务方法 ----------

// CreatePaper 新增试卷模板（支持固定卷与随机卷），校验题库、规则与抽题可行性后事务写入。
func (s *TheoryPaperService) CreatePaper(ctx context.Context, in PaperSaveInput) (*PaperInfoDTO, error) {
	in.PaperID = ""
	return s.savePaper(ctx, in, false)
}

// UpdatePaper 编辑已有试卷模板（重写固定卷题目明细或随机卷规则，不影响已冻结到考核中的试卷快照）。
func (s *TheoryPaperService) UpdatePaper(ctx context.Context, in PaperSaveInput) (*PaperInfoDTO, error) {
	in.PaperID = strings.TrimSpace(in.PaperID)
	if in.PaperID == "" {
		return nil, NewBizError("请提供试卷 ID")
	}
	return s.savePaper(ctx, in, true)
}

// savePaper 统一处理试卷新增与编辑逻辑。
func (s *TheoryPaperService) savePaper(ctx context.Context, in PaperSaveInput, isEdit bool) (*PaperInfoDTO, error) {
	paperDef, err := buildValidatedPaperInput(in, isEdit)
	if err != nil {
		return nil, err
	}

	var savedPaperID string
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if isEdit {
			if _, err := s.papers.GetByIDForUpdate(ctx, paperDef.PaperID.String()); err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return NewBizError("试卷不存在或已删除")
				}
				return WrapBizError("查询试卷失败", err)
			}
		}

		// 同名校验（未软删除范围内唯一）
		excludeID := ""
		if isEdit {
			excludeID = paperDef.PaperID.String()
		}
		exists, err := s.papers.ExistsByName(ctx, paperDef.Name, excludeID)
		if err != nil {
			return WrapBizError("检查试卷名称失败", err)
		}
		if exists {
			return NewBizError("试卷名称已存在")
		}

		// 锁定来源题库并验证存在性
		bankIDStr := paperDef.BankID.String()
		if _, err := s.banks.GetByIDForUpdate(ctx, bankIDStr); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("所选题库不存在或已删除")
			}
			return WrapBizError("查询题库失败", err)
		}

		// 校验试题归属或随机抽题可行性
		if err := s.validatePaperFeasibleTx(ctx, paperDef); err != nil {
			return err
		}

		row := &model.Paper{
			PaperID:         paperDef.PaperID.String(),
			BankID:          bankIDStr,
			PaperName:       paperDef.Name,
			PaperDetail:     paperDef.Detail,
			TotalScore:      paperDef.TotalScore,
			GradeScale:      int16(paperDef.GradeScale),
			ExcellentScore:  paperDef.ExcellentScore,
			GoodScore:       paperDef.GoodScore,
			PassScore:       paperDef.PassScore,
			DurationSeconds: paperDef.DurationSeconds,
			PaperMode:       int16(paperDef.Mode),
		}

		if !isEdit {
			row.PaperID = idgen.New()
			if err := s.papers.Create(ctx, row); err != nil {
				return WrapBizError("创建试卷失败", err)
			}
			savedPaperID = row.PaperID
		} else {
			if err := s.papers.Update(ctx, row); err != nil {
				return WrapBizError("更新试卷失败", err)
			}
			if err := s.papers.ClearItems(ctx, row.PaperID); err != nil {
				return WrapBizError("清理旧试卷明细失败", err)
			}
			savedPaperID = row.PaperID
		}

		if paperDef.Mode == theory.ModeFixed {
			items := make([]model.PaperQuestion, 0, len(paperDef.Questions))
			for _, item := range paperDef.Questions {
				items = append(items, model.PaperQuestion{
					PaperID:      savedPaperID,
					QuestionID:   item.QuestionID.String(),
					Score:        item.Score,
					QuestionSort: item.Sort,
				})
			}
			if err := s.papers.CreateQuestionsBatch(ctx, items); err != nil {
				return WrapBizError("保存固定卷试题明细失败", err)
			}
		} else {
			rules := make([]model.PaperRule, 0, len(paperDef.Rules))
			for _, rule := range paperDef.Rules {
				kJSON, err := json.Marshal(rule.KnowledgeIDs)
				if err != nil {
					return WrapBizError("序列化规则知识点失败", err)
				}
				sJSON, err := json.Marshal(rule.DefaultScores)
				if err != nil {
					return WrapBizError("序列化规则分值失败", err)
				}
				var qType *int16
				if rule.QuestionType != nil {
					v := int16(*rule.QuestionType)
					qType = &v
				}
				rules = append(rules, model.PaperRule{
					PaperID:       savedPaperID,
					QuestionType:  qType,
					KnowledgeIDs:  string(kJSON),
					DefaultScores: string(sJSON),
					PickCount:     rule.PickCount,
					ScoreEach:     rule.ScoreEach,
					RuleSort:      rule.Sort,
				})
			}
			if err := s.papers.CreateRulesBatch(ctx, rules); err != nil {
				return WrapBizError("保存随机卷抽题规则失败", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.PaperInfo(ctx, savedPaperID)
}

// DeletePaper 软删除试卷；若仍被未删除考核引用则拒绝并给出引用考核名称。
func (s *TheoryPaperService) DeletePaper(ctx context.Context, paperID string) error {
	paperID = strings.TrimSpace(paperID)
	if paperID == "" {
		return NewBizError("请提供试卷 ID")
	}
	return s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, err := s.papers.GetByIDForUpdate(ctx, paperID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("试卷不存在或已删除")
			}
			return WrapBizError("查询试卷失败", err)
		}
		examTitles, err := s.papers.ListReferencingExamTitles(ctx, paperID)
		if err != nil {
			return WrapBizError("检查试卷引用关系失败", err)
		}
		if len(examTitles) > 0 {
			return NewBizError(fmt.Sprintf("试卷已被考核%s引用，无法删除", formatQuotedNames(examTitles)))
		}
		if err := s.papers.SoftDelete(ctx, paperID); err != nil {
			return WrapBizError("删除试卷失败", err)
		}
		return nil
	})
}

// ListPapers 分页查询试卷列表，附带题库名称、题量、考核引用数与随机卷余量标识。
func (s *TheoryPaperService) ListPapers(ctx context.Context, in PaperListInput) (*repo.PageResult[PaperDTO], error) {
	pageRes, err := s.papers.List(ctx, repo.PaperListFilter{
		PageQuery:  repo.PageQuery{Page: in.Page, PageSize: in.PageSize},
		Keyword:    in.Keyword,
		BankID:     in.BankID,
		PaperMode:  in.PaperMode,
		GradeScale: in.GradeScale,
	})
	if err != nil {
		return nil, WrapBizError("查询试卷列表失败", err)
	}
	if len(pageRes.List) == 0 {
		return &repo.PageResult[PaperDTO]{
			List:     []PaperDTO{},
			Total:    pageRes.Total,
			Page:     pageRes.Page,
			PageSize: pageRes.PageSize,
		}, nil
	}

	paperIDs := make([]string, 0, len(pageRes.List))
	bankIDSet := make(map[string]struct{})
	randomPaperIDs := make([]string, 0)
	for _, p := range pageRes.List {
		paperIDs = append(paperIDs, p.PaperID)
		bankIDSet[p.BankID] = struct{}{}
		if int(p.PaperMode) == theory.ModeRandom {
			randomPaperIDs = append(randomPaperIDs, p.PaperID)
		}
	}
	bankIDs := make([]string, 0, len(bankIDSet))
	for id := range bankIDSet {
		bankIDs = append(bankIDs, id)
	}

	bankNames, err := s.banks.MapNamesByIDs(ctx, bankIDs)
	if err != nil {
		return nil, WrapBizError("查询题库名称失败", err)
	}
	qCounts, err := s.papers.CountQuestionsByPapers(ctx, pageRes.List)
	if err != nil {
		return nil, WrapBizError("统计试卷题量失败", err)
	}
	examCounts, err := s.papers.CountExamsByPapers(ctx, paperIDs)
	if err != nil {
		return nil, WrapBizError("统计考核引用数失败", err)
	}

	// 计算随机卷是否留有题目余量
	surplusByPaper := make(map[string]bool, len(randomPaperIDs))
	if len(randomPaperIDs) > 0 {
		rulesByPaper, err := s.papers.ListRulesByPaperIDs(ctx, randomPaperIDs)
		if err != nil {
			return nil, WrapBizError("查询随机卷规则失败", err)
		}
		poolCache := make(map[string][]theory.PoolQuestion)
		for _, p := range pageRes.List {
			if int(p.PaperMode) != theory.ModeRandom {
				continue
			}
			pool, ok := poolCache[p.BankID]
			if !ok {
				pool, err = s.loadPoolQuestions(ctx, p.BankID)
				if err != nil {
					return nil, err
				}
				poolCache[p.BankID] = pool
			}
			rules, err := decodeModelRules(rulesByPaper[p.PaperID])
			if err != nil {
				return nil, WrapBizError("解析随机卷规则失败", err)
			}
			surplusByPaper[p.PaperID] = computePaperHasSurplus(int(p.PaperMode), rules, pool)
		}
	}

	items := make([]PaperDTO, 0, len(pageRes.List))
	for _, p := range pageRes.List {
		items = append(items, toPaperDTO(
			p,
			bankNames[p.BankID],
			qCounts[p.PaperID],
			surplusByPaper[p.PaperID],
			examCounts[p.PaperID],
		))
	}
	return &repo.PageResult[PaperDTO]{
		List:     items,
		Total:    pageRes.Total,
		Page:     pageRes.Page,
		PageSize: pageRes.PageSize,
	}, nil
}

// PaperInfo 查询试卷完整详情（固定卷返回有序试题摘要，随机卷返回规则明细与实时候选数）。
func (s *TheoryPaperService) PaperInfo(ctx context.Context, paperID string) (*PaperInfoDTO, error) {
	paperID = strings.TrimSpace(paperID)
	if paperID == "" {
		return nil, NewBizError("请提供试卷 ID")
	}
	paper, err := s.papers.GetByID(ctx, paperID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("试卷不存在或已删除")
		}
		return nil, WrapBizError("查询试卷失败", err)
	}

	bankNames, err := s.banks.MapNamesByIDs(ctx, []string{paper.BankID})
	if err != nil {
		return nil, WrapBizError("查询题库名称失败", err)
	}
	examCounts, err := s.papers.CountExamsByPapers(ctx, []string{paper.PaperID})
	if err != nil {
		return nil, WrapBizError("统计考核引用数失败", err)
	}

	info := &PaperInfoDTO{
		Questions: make([]PaperQuestionItemDTO, 0),
		Rules:     make([]PaperRuleItemDTO, 0),
	}

	questionCount := 0
	hasSurplus := false

	if int(paper.PaperMode) == theory.ModeFixed {
		pqRows, err := s.papers.ListQuestions(ctx, paper.PaperID)
		if err != nil {
			return nil, WrapBizError("查询固定卷试题失败", err)
		}
		questionCount = len(pqRows)
		qIDs := make([]string, 0, len(pqRows))
		for _, item := range pqRows {
			qIDs = append(qIDs, item.QuestionID)
		}
		qRows, err := s.questions.ListByIDsIncludeDeleted(ctx, qIDs)
		if err != nil {
			return nil, WrapBizError("查询试题内容失败", err)
		}
		qByID := make(map[string]model.Question, len(qRows))
		kIDs := make([]string, 0)
		for _, q := range qRows {
			qByID[q.QuestionID] = q
			if q.KnowledgeID != nil && strings.TrimSpace(*q.KnowledgeID) != "" {
				kIDs = append(kIDs, *q.KnowledgeID)
			}
		}
		kNames, err := s.knowledges.MapNamesByIDs(ctx, kIDs)
		if err != nil {
			return nil, WrapBizError("查询知识点名称失败", err)
		}

		for _, item := range pqRows {
			q, ok := qByID[item.QuestionID]
			dto := PaperQuestionItemDTO{
				ID:         item.ID,
				QuestionID: item.QuestionID,
				Score:      item.Score,
				Sort:       item.QuestionSort,
				Deleted:    !ok || q.DeleteAt != nil,
			}
			if ok {
				dto.QuestionType = int(q.QuestionType)
				dto.QuestionTypeName = theory.TypeName(int(q.QuestionType))
				dto.KnowledgeID = q.KnowledgeID
				if q.KnowledgeID != nil && strings.TrimSpace(*q.KnowledgeID) != "" {
					dto.KnowledgeName = kNames[*q.KnowledgeID]
				}
				if dto.KnowledgeName == "" {
					dto.KnowledgeName = "未分类"
				}
				dto.DefaultScore = q.DefaultScore
				dto.Stem = q.Stem
			}
			info.Questions = append(info.Questions, dto)
		}
	} else {
		ruleRows, err := s.papers.ListRules(ctx, paper.PaperID)
		if err != nil {
			return nil, WrapBizError("查询随机卷规则失败", err)
		}
		rules, err := decodeModelRules(ruleRows)
		if err != nil {
			return nil, WrapBizError("解析随机卷规则失败", err)
		}
		pool, err := s.loadPoolQuestions(ctx, paper.BankID)
		if err != nil {
			return nil, err
		}

		// 收集所有涉及到的非全零知识点 ID 以翻译名称
		kIDSet := make(map[string]struct{})
		for _, rule := range rules {
			for _, kid := range rule.KnowledgeIDs {
				if kid != uuid.Nil {
					kIDSet[kid.String()] = struct{}{}
				}
			}
		}
		kIDs := make([]string, 0, len(kIDSet))
		for id := range kIDSet {
			kIDs = append(kIDs, id)
		}
		kNames, err := s.knowledges.MapNamesByIDs(ctx, kIDs)
		if err != nil {
			return nil, WrapBizError("查询知识点名称失败", err)
		}

		hasSurplus = computePaperHasSurplus(int(paper.PaperMode), rules, pool)
		for i, row := range ruleRows {
			rule := rules[i]
			questionCount += rule.PickCount
			candidates := rule.Candidates(pool)
			kStrIDs := make([]string, 0, len(rule.KnowledgeIDs))
			kStrNames := make([]string, 0, len(rule.KnowledgeIDs))
			for _, kid := range rule.KnowledgeIDs {
				kStrIDs = append(kStrIDs, kid.String())
				if kid == uuid.Nil {
					kStrNames = append(kStrNames, "未分类")
				} else if name := kNames[kid.String()]; name != "" {
					kStrNames = append(kStrNames, name)
				} else {
					kStrNames = append(kStrNames, "未知知识点")
				}
			}
			qTypeName := "全部题型"
			if rule.QuestionType != nil {
				qTypeName = theory.TypeName(*rule.QuestionType)
			}
			scores := rule.DefaultScores
			if scores == nil {
				scores = []float64{}
			}
			info.Rules = append(info.Rules, PaperRuleItemDTO{
				RuleID:           row.RuleID,
				QuestionType:     rule.QuestionType,
				QuestionTypeName: qTypeName,
				KnowledgeIDs:     kStrIDs,
				KnowledgeNames:   kStrNames,
				DefaultScores:    scores,
				PickCount:        rule.PickCount,
				ScoreEach:        rule.ScoreEach,
				Sort:             rule.Sort,
				CandidateCount:   candidates,
			})
		}
	}

	info.PaperDTO = toPaperDTO(*paper, bankNames[paper.BankID], questionCount, hasSurplus, examCounts[paper.PaperID])
	return info, nil
}

// ---------- 内部校验与转换辅助 ----------

// buildValidatedPaperInput 将保存请求入参规范化为 theory.Paper 并执行纯结构校验。
func buildValidatedPaperInput(in PaperSaveInput, isEdit bool) (theory.Paper, error) {
	var paperUUID uuid.UUID
	if isEdit {
		parsed, err := uuid.Parse(strings.TrimSpace(in.PaperID))
		if err != nil || parsed == uuid.Nil {
			return theory.Paper{}, NewBizError("试卷 ID 格式不正确")
		}
		paperUUID = parsed
	}
	bankUUID, err := uuid.Parse(strings.TrimSpace(in.BankID))
	if err != nil || bankUUID == uuid.Nil {
		return theory.Paper{}, NewBizError("请选择有效的题库")
	}
	detail, err := validateText(in.PaperDetail, "试卷说明", 500, false)
	if err != nil {
		return theory.Paper{}, err
	}

	paper := theory.Paper{
		PaperID:         paperUUID,
		Name:            strings.TrimSpace(in.PaperName),
		Detail:          detail,
		BankID:          bankUUID,
		TotalScore:      in.TotalScore,
		GradeScale:      in.GradeScale,
		PassScore:       in.PassScore,
		DurationSeconds: in.DurationSeconds,
		Mode:            in.PaperMode,
		Questions:       make([]theory.PaperQuestion, 0),
		Rules:           make([]theory.Rule, 0),
	}
	if in.GradeScale == theory.ScaleFour {
		paper.ExcellentScore = in.ExcellentScore
		paper.GoodScore = in.GoodScore
	}

	if in.PaperMode == theory.ModeFixed {
		for i, item := range in.Questions {
			qid, err := uuid.Parse(strings.TrimSpace(item.QuestionID))
			if err != nil || qid == uuid.Nil {
				return theory.Paper{}, NewBizError(fmt.Sprintf("第 %d 道试题 ID 格式无效", i+1))
			}
			sortNo := item.Sort
			if sortNo <= 0 {
				sortNo = i + 1
			}
			paper.Questions = append(paper.Questions, theory.PaperQuestion{
				QuestionID: qid,
				Score:      item.Score,
				Sort:       sortNo,
			})
		}
	} else if in.PaperMode == theory.ModeRandom {
		for i, r := range in.Rules {
			kIDs, err := parseRuleKnowledgeIDs(r.KnowledgeIDs, i+1)
			if err != nil {
				return theory.Paper{}, err
			}
			scores, err := normalizeRuleDefaultScores(r.DefaultScores, i+1)
			if err != nil {
				return theory.Paper{}, err
			}
			var qType *int
			if r.QuestionType != nil {
				v := *r.QuestionType
				qType = &v
			}
			sortNo := r.Sort
			if sortNo <= 0 {
				sortNo = i + 1
			}
			paper.Rules = append(paper.Rules, theory.Rule{
				QuestionType:  qType,
				KnowledgeIDs:  kIDs,
				DefaultScores: scores,
				PickCount:     r.PickCount,
				ScoreEach:     r.ScoreEach,
				Sort:          sortNo,
			})
		}
	}

	// 先使用原始分值执行严格校验（防止如 100.123 或 0.006 在校验前被静默四舍五入放行），通过后再规范化两位小数。
	if err := theory.ValidatePaper(paper); err != nil {
		return theory.Paper{}, NewBizError(err.Error())
	}
	paper.TotalScore = theory.Round2(paper.TotalScore)
	paper.PassScore = theory.Round2(paper.PassScore)
	if paper.GradeScale == theory.ScaleFour {
		paper.ExcellentScore = theory.Round2(paper.ExcellentScore)
		paper.GoodScore = theory.Round2(paper.GoodScore)
	}
	for i := range paper.Questions {
		paper.Questions[i].Score = theory.Round2(paper.Questions[i].Score)
	}
	for i := range paper.Rules {
		paper.Rules[i].ScoreEach = theory.Round2(paper.Rules[i].ScoreEach)
	}
	return paper, nil
}

// validatePaperFeasibleTx 在事务内校验试卷题目归属、知识点归属与随机卷可抽取性。
func (s *TheoryPaperService) validatePaperFeasibleTx(ctx context.Context, paper theory.Paper) error {
	bankID := paper.BankID.String()
	if paper.Mode == theory.ModeFixed {
		ids := make([]string, 0, len(paper.Questions))
		for _, item := range paper.Questions {
			ids = append(ids, item.QuestionID.String())
		}
		rows, err := s.questions.ListByIDs(ctx, ids)
		if err != nil {
			return WrapBizError("校验固定卷试题失败", err)
		}
		found := make(map[string]bool, len(rows))
		for _, row := range rows {
			if row.BankID != bankID {
				return NewBizError("试卷中有试题不属于所选题库")
			}
			found[row.QuestionID] = true
		}
		for i, item := range paper.Questions {
			if !found[item.QuestionID.String()] {
				return NewBizError(fmt.Sprintf("第 %d 道试题不存在或已删除", i+1))
			}
		}
		return nil
	}

	// 随机卷：校验所有非全零知识点均存在且属于该题库
	knowledges, err := s.knowledges.ListByBank(ctx, bankID)
	if err != nil {
		return WrapBizError("查询题库知识点失败", err)
	}
	validKnowledge := make(map[uuid.UUID]bool, len(knowledges)+1)
	validKnowledge[uuid.Nil] = true
	for _, k := range knowledges {
		if parsed, err := uuid.Parse(k.KnowledgeID); err == nil {
			validKnowledge[parsed] = true
		}
	}
	for i, rule := range paper.Rules {
		for _, kid := range rule.KnowledgeIDs {
			if !validKnowledge[kid] {
				return NewBizError(fmt.Sprintf("第 %d 条抽题规则选择的知识点不存在或不属于该题库", i+1))
			}
		}
	}

	// 调用确定性 Draw 校验所有规则在互不重复前提下均可抽出
	pool, err := s.loadPoolQuestions(ctx, bankID)
	if err != nil {
		return err
	}
	if _, err := theory.Draw(paper.Rules, pool, nil); err != nil {
		return NewBizError(err.Error())
	}
	return nil
}

// parseRuleKnowledgeIDs 规范化并去重抽题规则中的知识点 ID 列表（空串或全零 UUID 表示未分类）。
func parseRuleKnowledgeIDs(raw []string, ruleIndex int) ([]uuid.UUID, error) {
	if len(raw) == 0 {
		return []uuid.UUID{}, nil
	}
	seen := make(map[uuid.UUID]bool, len(raw))
	out := make([]uuid.UUID, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		var parsed uuid.UUID
		if trimmed == "" || trimmed == repo.UnclassifiedKnowledgeID {
			parsed = uuid.Nil
		} else {
			u, err := uuid.Parse(trimmed)
			if err != nil {
				return nil, NewBizError(fmt.Sprintf("第 %d 条抽题规则知识点 ID 格式无效", ruleIndex))
			}
			parsed = u
		}
		if !seen[parsed] {
			seen[parsed] = true
			out = append(out, parsed)
		}
	}
	return out, nil
}

// normalizeRuleDefaultScores 校验并去重抽题规则中的限定分值列表。
func normalizeRuleDefaultScores(raw []float64, ruleIndex int) ([]float64, error) {
	if len(raw) == 0 {
		return []float64{}, nil
	}
	seen := make(map[int64]bool, len(raw))
	out := make([]float64, 0, len(raw))
	for _, v := range raw {
		if !theory.ValidScore(v) {
			return nil, NewBizError(fmt.Sprintf("第 %d 条抽题规则的限定默认分值 %v 不合法（须为 0.01~9999.99 且最多两位小数）", ruleIndex, v))
		}
		rounded := theory.Round2(v)
		cents := theory.Cents(rounded)
		if !seen[cents] {
			seen[cents] = true
			out = append(out, rounded)
		}
	}
	return out, nil
}

// toPaperDTO 将试卷主表 Model 转换为对外 DTO。
func toPaperDTO(p model.Paper, bankName string, questionCount int, hasSurplus bool, examCount int) PaperDTO {
	return PaperDTO{
		PaperID:         p.PaperID,
		PaperName:       p.PaperName,
		PaperDetail:     p.PaperDetail,
		BankID:          p.BankID,
		BankName:        bankName,
		TotalScore:      p.TotalScore,
		GradeScale:      int(p.GradeScale),
		GradeScaleName:  gradeScaleLabel(int(p.GradeScale)),
		ExcellentScore:  p.ExcellentScore,
		GoodScore:       p.GoodScore,
		PassScore:       p.PassScore,
		DurationSeconds: p.DurationSeconds,
		PaperMode:       int(p.PaperMode),
		PaperModeName:   paperModeLabel(int(p.PaperMode)),
		QuestionCount:   questionCount,
		HasSurplus:      hasSurplus,
		ExamCount:       examCount,
		CreateAt:        FormatTime(p.CreateAt),
		UpdateAt:        FormatTime(p.UpdateAt),
	}
}

func gradeScaleLabel(scale int) string {
	switch scale {
	case theory.ScaleFour:
		return "四级制"
	case theory.ScaleTwo:
		return "两级制"
	default:
		return ""
	}
}

func paperModeLabel(mode int) string {
	switch mode {
	case theory.ModeFixed:
		return "固定试题"
	case theory.ModeRandom:
		return "随机试题"
	default:
		return ""
	}
}
