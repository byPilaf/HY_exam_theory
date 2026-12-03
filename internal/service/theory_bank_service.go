package service

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"exam-theory/internal/db"
	"exam-theory/internal/model"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
)

// theoryImageExts 试题配图允许的文件扩展名集合。
var theoryImageExts = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".bmp":  true,
}

// TheoryBankService 题库、知识点、试题与 Excel 批量导入业务服务。
type TheoryBankService struct {
	tx          db.TxManager        // 统一事务管理器
	banks       *repo.BankRepo      // 题库仓储
	knowledges  *repo.KnowledgeRepo // 知识点仓储
	questions   *repo.QuestionRepo  // 试题仓储
	files       *repo.FileRepo      // 文件元数据仓储
	fileService *FileService        // 文件上传去重服务（导入图片复用）
}

// NewTheoryBankService 创建题库内容管理业务服务实例。
func NewTheoryBankService(
	tx db.TxManager,
	banks *repo.BankRepo,
	knowledges *repo.KnowledgeRepo,
	questions *repo.QuestionRepo,
	files *repo.FileRepo,
	fileService *FileService,
) *TheoryBankService {
	return &TheoryBankService{
		tx:          tx,
		banks:       banks,
		knowledges:  knowledges,
		questions:   questions,
		files:       files,
		fileService: fileService,
	}
}

// ---------- 题库 DTO 与入参 ----------

// BankDTO 题库列表与基础详情返回结构。
type BankDTO struct {
	BankID        string `json:"bank_id"`        // 题库主键 UUID
	BankName      string `json:"bank_name"`      // 题库名称
	BankDetail    string `json:"bank_detail"`    // 题库说明
	QuestionCount int    `json:"question_count"` // 题库内未删除试题数
	PaperCount    int    `json:"paper_count"`    // 关联未删除试卷数
	CreateAt      string `json:"create_at"`      // 创建时间（YYYY-MM-DD HH:mm:ss）
	UpdateAt      string `json:"update_at"`      // 更新时间（YYYY-MM-DD HH:mm:ss）
}

// TheoryCountItem 题库统计项（按题型、知识点或默认分值统计题量）。
type TheoryCountItem struct {
	QuestionType int     `json:"question_type,omitempty"` // 题型（题型统计项非空）
	KnowledgeID  *string `json:"knowledge_id,omitempty"`  // 知识点 ID（为空表示未分类）
	Name         string  `json:"name"`                    // 维度名称
	Score        float64 `json:"score,omitempty"`         // 默认分值（分值统计项非空）
	Count        int     `json:"count"`                   // 试题数量
}

// TheoryTypeScoreCount 按题型与默认分值组合的题量统计项。
type TheoryTypeScoreCount struct {
	QuestionType int     `json:"question_type"` // 题型
	Score        float64 `json:"score"`         // 默认分值
	Count        int     `json:"count"`         // 试题数量
}

// BankInfoDTO 题库详情返回结构（附带组卷所需的多维题量统计）。
type BankInfoDTO struct {
	BankDTO
	TypeCounts      []TheoryCountItem      `json:"type_counts"`       // 各题型题量统计
	KnowledgeCounts []TheoryCountItem      `json:"knowledge_counts"`  // 各知识点题量统计（含未分类）
	ScoreCounts     []TheoryCountItem      `json:"score_counts"`      // 各默认分值题量统计
	TypeScoreCounts []TheoryTypeScoreCount `json:"type_score_counts"` // 题型+默认分值组合题量统计
}

// BankSaveInput 新增或编辑题库入参。
type BankSaveInput struct {
	BankID     string `json:"bank_id"`     // 题库 ID（编辑时必填）
	BankName   string `json:"bank_name"`   // 题库名称（必填，不超过 50 字）
	BankDetail string `json:"bank_detail"` // 题库说明（选填，不超过 500 字）
}

// BankListInput 题库分页查询入参。
type BankListInput struct {
	Keyword  string `json:"keyword"`   // 关键字（匹配题库名称或说明）
	Page     int    `json:"page"`      // 页码（从 1 开始）
	PageSize int    `json:"page_size"` // 每页条数
}

// ---------- 知识点 DTO 与入参 ----------

// KnowledgeDTO 知识点返回结构。
type KnowledgeDTO struct {
	KnowledgeID   string `json:"knowledge_id"`   // 知识点主键 UUID
	BankID        string `json:"bank_id"`        // 所属题库 ID
	KnowledgeName string `json:"knowledge_name"` // 知识点名称
	KnowledgeSort int    `json:"knowledge_sort"` // 排序号（升序）
	QuestionCount int    `json:"question_count"` // 该知识点下的试题数
	CreateAt      string `json:"create_at"`      // 创建时间
	UpdateAt      string `json:"update_at"`      // 更新时间
}

// KnowledgeSaveInput 新增或编辑知识点入参。
type KnowledgeSaveInput struct {
	KnowledgeID   string `json:"knowledge_id"`             // 知识点 ID（编辑时必填）
	BankID        string `json:"bank_id"`                  // 所属题库 ID（新增时必填）
	KnowledgeName string `json:"knowledge_name"`           // 知识点名称（必填，不超过 30 字，不可为“未分类”）
	KnowledgeSort *int   `json:"knowledge_sort,omitempty"` // 可选排序号
}

// ---------- 试题 DTO 与入参 ----------

// QuestionDTO 试题对外返回结构（已解码选项与答案）。
type QuestionDTO struct {
	QuestionID       string          `json:"question_id"`        // 试题主键 UUID
	BankID           string          `json:"bank_id"`            // 所属题库 ID
	QuestionType     int             `json:"question_type"`      // 题型：1 判断 / 2 单选 / 3 多选 / 4 填空
	QuestionTypeName string          `json:"question_type_name"` // 题型中文名
	KnowledgeID      *string         `json:"knowledge_id"`       // 所属知识点 ID（为空表示未分类）
	KnowledgeName    string          `json:"knowledge_name"`     // 所属知识点名称（未分类时为空串）
	DefaultScore     float64         `json:"default_score"`      // 默认分值
	Stem             string          `json:"stem"`               // 题干内容
	ImageFileID      *string         `json:"image_file_id"`      // 配图文件 ID
	ImagePath        string          `json:"image_path"`         // 配图相对访问路径
	Options          []theory.Option `json:"options"`            // 选项列表
	Answer           theory.Answer   `json:"answer"`             // 结构化标准答案
	AnswerText       string          `json:"answer_text"`        // 文本形式标准答案
	Analysis         string          `json:"analysis"`           // 题目解析
	CreateAt         string          `json:"create_at"`          // 创建时间
	UpdateAt         string          `json:"update_at"`          // 更新时间
}

// QuestionSaveInput 新增或编辑试题入参。
type QuestionSaveInput struct {
	QuestionID    string          `json:"question_id"`    // 试题 ID（编辑时必填）
	BankID        string          `json:"bank_id"`        // 所属题库 ID（新增时必填）
	QuestionType  int             `json:"question_type"`  // 题型：1 判断 / 2 单选 / 3 多选 / 4 填空
	KnowledgeID   *string         `json:"knowledge_id"`   // 知识点 ID（可选，空串或全零 UUID 视为未分类）
	KnowledgeName string          `json:"knowledge_name"` // 知识点名称（可选；当 knowledge_id 为空且非空时，同题库内自动查找或新建并关联）
	DefaultScore  float64         `json:"default_score"`  // 默认分值（>0，最多两位小数）
	Stem          string          `json:"stem"`           // 题干
	ImageFileID   *string         `json:"image_file_id"`  // 配图文件 ID（可选）
	Options       []theory.Option `json:"options"`        // 选项列表（单选/多选必填）
	Answer        theory.Answer   `json:"answer"`         // 标准答案
	Analysis      string          `json:"analysis"`       // 解析说明（可选，不超过 2000 字）
}

// QuestionListInput 试题分页查询入参。
type QuestionListInput struct {
	BankID        string    `json:"bank_id"`        // 所属题库 ID（必填）
	QuestionType  int       `json:"question_type"`  // 题型筛选（0 表示不限）
	DefaultScores []float64 `json:"default_scores"` // 默认分值筛选（需配合 question_type 使用）
	KnowledgeIDs  []string  `json:"knowledge_ids"`  // 知识点 ID 筛选（全零 UUID 表示未分类）
	Keyword       string    `json:"keyword"`        // 关键字（匹配题干与解析）
	Page          int       `json:"page"`           // 页码
	PageSize      int       `json:"page_size"`      // 每页条数
}

// QuestionDeleteInput 删除试题入参（支持单删与批量删）。
type QuestionDeleteInput struct {
	QuestionID  string   `json:"question_id"`  // 单个试题 ID
	QuestionIDs []string `json:"question_ids"` // 批量试题 ID 列表
}

// ---------- 题库业务方法 ----------

// ListBanks 分页查询题库列表并附带题量与试卷数统计。
func (s *TheoryBankService) ListBanks(ctx context.Context, in BankListInput) (*repo.PageResult[BankDTO], error) {
	pageRes, err := s.banks.List(ctx, repo.BankListFilter{
		PageQuery: repo.PageQuery{Page: in.Page, PageSize: in.PageSize},
		Keyword:   in.Keyword,
	})
	if err != nil {
		return nil, WrapBizError("查询题库列表失败", err)
	}

	bankIDs := make([]string, 0, len(pageRes.List))
	for _, b := range pageRes.List {
		bankIDs = append(bankIDs, b.BankID)
	}
	qCounts, pCounts, err := s.banks.CountByBanks(ctx, bankIDs)
	if err != nil {
		return nil, WrapBizError("统计题库题量失败", err)
	}

	list := make([]BankDTO, 0, len(pageRes.List))
	for _, b := range pageRes.List {
		list = append(list, toBankDTO(b, qCounts[b.BankID], pCounts[b.BankID]))
	}
	return &repo.PageResult[BankDTO]{
		List:     list,
		Total:    pageRes.Total,
		Page:     pageRes.Page,
		PageSize: pageRes.PageSize,
	}, nil
}

// BankInfo 查询题库详情及题型/知识点/分值多维统计。
func (s *TheoryBankService) BankInfo(ctx context.Context, bankID string) (*BankInfoDTO, error) {
	bankID = strings.TrimSpace(bankID)
	if bankID == "" {
		return nil, NewBizError("请传入题库 bank_id")
	}
	bank, err := s.banks.GetByID(ctx, bankID)
	if err != nil {
		if repo.IsNotFound(err) {
			return nil, NewBizError("题库不存在或已删除")
		}
		return nil, WrapBizError("查询题库详情失败", err)
	}

	qCounts, pCounts, err := s.banks.CountByBanks(ctx, []string{bankID})
	if err != nil {
		return nil, WrapBizError("统计题库关联数量失败", err)
	}
	knowledges, err := s.knowledges.ListByBank(ctx, bankID)
	if err != nil {
		return nil, WrapBizError("查询题库知识点失败", err)
	}
	statRows, err := s.questions.ListStatRowsByBank(ctx, bankID)
	if err != nil {
		return nil, WrapBizError("查询题库统计数据失败", err)
	}

	typeCounts, knowledgeCounts, scoreCounts, typeScoreCounts := aggregateBankStats(statRows, knowledges)
	return &BankInfoDTO{
		BankDTO:         toBankDTO(*bank, qCounts[bankID], pCounts[bankID]),
		TypeCounts:      typeCounts,
		KnowledgeCounts: knowledgeCounts,
		ScoreCounts:     scoreCounts,
		TypeScoreCounts: typeScoreCounts,
	}, nil
}

// CreateBank 新增题库（未删除范围内名称唯一）。
func (s *TheoryBankService) CreateBank(ctx context.Context, in BankSaveInput) (*BankDTO, error) {
	name, err := validateText(in.BankName, "题库名称", 50, true)
	if err != nil {
		return nil, err
	}
	detail, err := validateText(in.BankDetail, "题库说明", 500, false)
	if err != nil {
		return nil, err
	}

	var created model.Bank
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		exists, e := s.banks.ExistsByName(ctx, name, "")
		if e != nil {
			return WrapBizError("校验题库名称失败", e)
		}
		if exists {
			return NewBizError("题库名称已存在")
		}
		created = model.Bank{
			BankID:     uuid.NewString(),
			BankName:   name,
			BankDetail: detail,
		}
		if e := s.banks.Create(ctx, &created); e != nil {
			return WrapBizError("创建题库失败", e)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dto := toBankDTO(created, 0, 0)
	return &dto, nil
}

// UpdateBank 编辑题库名称与说明。
func (s *TheoryBankService) UpdateBank(ctx context.Context, in BankSaveInput) (*BankDTO, error) {
	bankID := strings.TrimSpace(in.BankID)
	if bankID == "" {
		return nil, NewBizError("请传入题库 bank_id")
	}
	name, err := validateText(in.BankName, "题库名称", 50, true)
	if err != nil {
		return nil, err
	}
	detail, err := validateText(in.BankDetail, "题库说明", 500, false)
	if err != nil {
		return nil, err
	}

	var updated *model.Bank
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.banks.GetByIDForUpdate(ctx, bankID); e != nil {
			if repo.IsNotFound(e) {
				return NewBizError("题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", e)
		}
		exists, e := s.banks.ExistsByName(ctx, name, bankID)
		if e != nil {
			return WrapBizError("校验题库名称失败", e)
		}
		if exists {
			return NewBizError("题库名称已存在")
		}
		if e := s.banks.Update(ctx, bankID, name, detail); e != nil {
			return WrapBizError("更新题库失败", e)
		}
		updated, e = s.banks.GetByID(ctx, bankID)
		if e != nil {
			return WrapBizError("读取更新后的题库失败", e)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	qCounts, pCounts, _ := s.banks.CountByBanks(ctx, []string{bankID})
	dto := toBankDTO(*updated, qCounts[bankID], pCounts[bankID])
	return &dto, nil
}

// DeleteBank 软删除题库及其下知识点与试题；被未删除试卷引用时禁止删除。
func (s *TheoryBankService) DeleteBank(ctx context.Context, bankID string) error {
	bankID = strings.TrimSpace(bankID)
	if bankID == "" {
		return NewBizError("请传入题库 bank_id")
	}
	return s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, err := s.banks.GetByIDForUpdate(ctx, bankID); err != nil {
			if repo.IsNotFound(err) {
				return NewBizError("题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", err)
		}
		paperNames, err := s.banks.ListPaperNames(ctx, bankID)
		if err != nil {
			return WrapBizError("检查题库引用关系失败", err)
		}
		if len(paperNames) > 0 {
			return NewBizError(fmt.Sprintf("题库正被试卷%s使用，请先删除这些试卷", formatQuotedNames(paperNames)))
		}
		if err := s.questions.SoftDeleteByBank(ctx, bankID); err != nil {
			return WrapBizError("删除题库试题失败", err)
		}
		if err := s.knowledges.SoftDeleteByBank(ctx, bankID); err != nil {
			return WrapBizError("删除题库知识点失败", err)
		}
		if err := s.banks.SoftDelete(ctx, bankID); err != nil {
			return WrapBizError("删除题库失败", err)
		}
		return nil
	})
}

// ---------- 知识点业务方法 ----------

// ListKnowledges 查询指定题库下全部知识点（附带各知识点题量）。
func (s *TheoryBankService) ListKnowledges(ctx context.Context, bankID string) ([]KnowledgeDTO, error) {
	bankID = strings.TrimSpace(bankID)
	if bankID == "" {
		return nil, NewBizError("请选择题库")
	}
	if _, err := s.banks.GetByID(ctx, bankID); err != nil {
		if repo.IsNotFound(err) {
			return nil, NewBizError("题库不存在或已删除")
		}
		return nil, WrapBizError("查询题库失败", err)
	}
	list, err := s.knowledges.ListByBank(ctx, bankID)
	if err != nil {
		return nil, WrapBizError("查询知识点列表失败", err)
	}
	qCounts, err := s.knowledges.CountQuestionsByBank(ctx, bankID)
	if err != nil {
		return nil, WrapBizError("统计知识点题量失败", err)
	}
	res := make([]KnowledgeDTO, 0, len(list))
	for _, k := range list {
		res = append(res, toKnowledgeDTO(k, qCounts[k.KnowledgeID]))
	}
	return res, nil
}

// CreateKnowledge 新增知识点（同题库内名称唯一，禁止使用保留词“未分类”）。
func (s *TheoryBankService) CreateKnowledge(ctx context.Context, in KnowledgeSaveInput) (*KnowledgeDTO, error) {
	bankID := strings.TrimSpace(in.BankID)
	if bankID == "" {
		return nil, NewBizError("请传入题库 bank_id")
	}
	name, err := validateKnowledgeName(in.KnowledgeName)
	if err != nil {
		return nil, err
	}

	var created model.Knowledge
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.banks.GetByIDForUpdate(ctx, bankID); e != nil {
			if repo.IsNotFound(e) {
				return NewBizError("题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", e)
		}
		exists, e := s.knowledges.ExistsByName(ctx, bankID, name, "")
		if e != nil {
			return WrapBizError("校验知识点名称失败", e)
		}
		if exists {
			return NewBizError("知识点名称已存在")
		}
		sortVal := 0
		if in.KnowledgeSort != nil && *in.KnowledgeSort > 0 {
			sortVal = *in.KnowledgeSort
		} else {
			sortVal, e = s.knowledges.NextSort(ctx, bankID)
			if e != nil {
				return WrapBizError("计算知识点排序号失败", e)
			}
		}
		created = model.Knowledge{
			KnowledgeID:   uuid.NewString(),
			BankID:        bankID,
			KnowledgeName: name,
			KnowledgeSort: sortVal,
		}
		if e := s.knowledges.Create(ctx, &created); e != nil {
			return WrapBizError("创建知识点失败", e)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dto := toKnowledgeDTO(created, 0)
	return &dto, nil
}

// UpdateKnowledge 编辑知识点名称（及可选排序号）。
func (s *TheoryBankService) UpdateKnowledge(ctx context.Context, in KnowledgeSaveInput) (*KnowledgeDTO, error) {
	knowledgeID := strings.TrimSpace(in.KnowledgeID)
	if knowledgeID == "" {
		return nil, NewBizError("请传入知识点 knowledge_id")
	}
	name, err := validateKnowledgeName(in.KnowledgeName)
	if err != nil {
		return nil, err
	}

	current, err := s.knowledges.GetByID(ctx, knowledgeID)
	if err != nil {
		if repo.IsNotFound(err) {
			return nil, NewBizError("知识点不存在或已删除")
		}
		return nil, WrapBizError("查询知识点失败", err)
	}

	var updated *model.Knowledge
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.banks.GetByIDForUpdate(ctx, current.BankID); e != nil {
			if repo.IsNotFound(e) {
				return NewBizError("所属题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", e)
		}
		exists, e := s.knowledges.ExistsByName(ctx, current.BankID, name, knowledgeID)
		if e != nil {
			return WrapBizError("校验知识点名称失败", e)
		}
		if exists {
			return NewBizError("知识点名称已存在")
		}
		if e := s.knowledges.Update(ctx, knowledgeID, name, in.KnowledgeSort); e != nil {
			return WrapBizError("更新知识点失败", e)
		}
		updated, e = s.knowledges.GetByID(ctx, knowledgeID)
		if e != nil {
			return WrapBizError("读取更新后的知识点失败", e)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	qCounts, _ := s.knowledges.CountQuestionsByBank(ctx, updated.BankID)
	dto := toKnowledgeDTO(*updated, qCounts[updated.KnowledgeID])
	return &dto, nil
}

// DeleteKnowledge 软删除知识点并将归属试题重置为未分类；被随机卷抽题规则引用时拒绝删除。
func (s *TheoryBankService) DeleteKnowledge(ctx context.Context, knowledgeID string) error {
	knowledgeID = strings.TrimSpace(knowledgeID)
	if knowledgeID == "" {
		return NewBizError("请传入知识点 knowledge_id")
	}
	current, err := s.knowledges.GetByID(ctx, knowledgeID)
	if err != nil {
		if repo.IsNotFound(err) {
			return NewBizError("知识点不存在或已删除")
		}
		return WrapBizError("查询知识点失败", err)
	}

	return s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.banks.GetByIDForUpdate(ctx, current.BankID); e != nil {
			if repo.IsNotFound(e) {
				return NewBizError("所属题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", e)
		}
		paperNames, e := s.knowledges.ListReferencingPaperNames(ctx, current.BankID, knowledgeID)
		if e != nil {
			return WrapBizError("检查知识点引用关系失败", e)
		}
		if len(paperNames) > 0 {
			return NewBizError(fmt.Sprintf("知识点正被试卷%s的抽题规则使用，请先修改这些试卷", formatQuotedNames(paperNames)))
		}
		if e := s.questions.ClearKnowledge(ctx, knowledgeID); e != nil {
			return WrapBizError("清理试题知识点引用失败", e)
		}
		if e := s.knowledges.SoftDelete(ctx, knowledgeID); e != nil {
			return WrapBizError("删除知识点失败", e)
		}
		return nil
	})
}

// ---------- 试题业务方法 ----------

// ListQuestions 按筛选条件分页查询试题列表并回填知识点名称与配图路径。
func (s *TheoryBankService) ListQuestions(ctx context.Context, in QuestionListInput) (*repo.PageResult[QuestionDTO], error) {
	bankID := strings.TrimSpace(in.BankID)
	if bankID == "" {
		return nil, NewBizError("请选择题库")
	}
	if _, err := s.banks.GetByID(ctx, bankID); err != nil {
		if repo.IsNotFound(err) {
			return nil, NewBizError("题库不存在或已删除")
		}
		return nil, WrapBizError("查询题库失败", err)
	}
	if len(in.DefaultScores) > 0 && in.QuestionType <= 0 {
		return nil, NewBizError("请先选择题型，再按默认分值筛选")
	}

	pageRes, err := s.questions.List(ctx, repo.QuestionListFilter{
		PageQuery:     repo.PageQuery{Page: in.Page, PageSize: in.PageSize},
		BankID:        bankID,
		QuestionType:  in.QuestionType,
		DefaultScores: in.DefaultScores,
		KnowledgeIDs:  in.KnowledgeIDs,
		Keyword:       in.Keyword,
	})
	if err != nil {
		return nil, WrapBizError("查询试题列表失败", err)
	}

	dtos, err := s.enrichQuestionDTOs(ctx, pageRes.List)
	if err != nil {
		return nil, err
	}
	return &repo.PageResult[QuestionDTO]{
		List:     dtos,
		Total:    pageRes.Total,
		Page:     pageRes.Page,
		PageSize: pageRes.PageSize,
	}, nil
}

// QuestionInfo 查询单道试题详情。
func (s *TheoryBankService) QuestionInfo(ctx context.Context, questionID string) (*QuestionDTO, error) {
	questionID = strings.TrimSpace(questionID)
	if questionID == "" {
		return nil, NewBizError("请传入试题 question_id")
	}
	q, err := s.questions.GetByID(ctx, questionID)
	if err != nil {
		if repo.IsNotFound(err) {
			return nil, NewBizError("试题不存在或已删除")
		}
		return nil, WrapBizError("查询试题详情失败", err)
	}
	dtos, err := s.enrichQuestionDTOs(ctx, []model.Question{*q})
	if err != nil {
		return nil, err
	}
	return &dtos[0], nil
}

// CreateQuestion 新增试题。
func (s *TheoryBankService) CreateQuestion(ctx context.Context, in QuestionSaveInput) (*QuestionDTO, error) {
	in.QuestionID = ""
	if strings.TrimSpace(in.BankID) == "" {
		return nil, NewBizError("请选择题库")
	}
	return s.saveQuestion(ctx, in)
}

// UpdateQuestion 编辑试题（不允许更换所属题库，修改不影响已生成的答卷快照）。
func (s *TheoryBankService) UpdateQuestion(ctx context.Context, in QuestionSaveInput) (*QuestionDTO, error) {
	if strings.TrimSpace(in.QuestionID) == "" {
		return nil, NewBizError("请传入试题 question_id")
	}
	return s.saveQuestion(ctx, in)
}

func (s *TheoryBankService) saveQuestion(ctx context.Context, in QuestionSaveInput) (*QuestionDTO, error) {
	questionID := strings.TrimSpace(in.QuestionID)
	bankID := strings.TrimSpace(in.BankID)

	if questionID != "" {
		current, err := s.questions.GetByID(ctx, questionID)
		if err != nil {
			if repo.IsNotFound(err) {
				return nil, NewBizError("试题不存在或已删除")
			}
			return nil, WrapBizError("查询试题失败", err)
		}
		if bankID != "" && bankID != current.BankID {
			return nil, NewBizError("试题不能更换所属题库")
		}
		bankID = current.BankID
	}

	if theory.TypeName(in.QuestionType) == "" {
		return nil, NewBizError("请选择试题类型")
	}
	if !theory.ValidScore(in.DefaultScore) {
		return nil, NewBizError("默认分值需大于 0，最多两位小数")
	}
	stem, options, answer, err := theory.NormalizeQuestion(in.QuestionType, in.Stem, in.Options, in.Answer)
	if err != nil {
		return nil, NewBizError(err.Error())
	}
	analysis, err := validateText(in.Analysis, "题目解析", 2000, false)
	if err != nil {
		return nil, err
	}
	optionsJSON, err := json.Marshal(options)
	if err != nil {
		return nil, WrapBizError("序列化试题选项失败", err)
	}
	answerJSON, err := json.Marshal(answer)
	if err != nil {
		return nil, WrapBizError("序列化试题答案失败", err)
	}

	knowledgeID := normalizeOptionalUUID(in.KnowledgeID)
	knowledgeName := strings.TrimSpace(in.KnowledgeName)
	if knowledgeID == nil && knowledgeName != "" {
		if knowledgeName == "未分类" {
			knowledgeName = ""
		} else if utf8.RuneCountInString(knowledgeName) > 30 {
			return nil, NewBizError("知识点名称不能超过 30 字")
		}
	}
	imageFileID := normalizeOptionalUUID(in.ImageFileID)

	var savedID string
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.banks.GetByIDForUpdate(ctx, bankID); e != nil {
			if repo.IsNotFound(e) {
				return NewBizError("题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", e)
		}
		if knowledgeID != nil {
			k, e := s.knowledges.GetByID(ctx, *knowledgeID)
			if e != nil {
				if repo.IsNotFound(e) {
					return NewBizError("知识点不存在或已删除")
				}
				return WrapBizError("校验知识点失败", e)
			}
			if k.BankID != bankID {
				return NewBizError("知识点不属于该题库")
			}
		} else if knowledgeName != "" {
			// 未传 knowledge_id 但传入了 knowledge_name：同题库内已存在则复用，否则原子新建并关联。
			existing, e := s.knowledges.GetByBankAndName(ctx, bankID, knowledgeName)
			if e == nil {
				id := existing.KnowledgeID
				knowledgeID = &id
			} else if repo.IsNotFound(e) {
				nextSort, sortErr := s.knowledges.NextSort(ctx, bankID)
				if sortErr != nil {
					return WrapBizError("计算知识点排序号失败", sortErr)
				}
				newK := &model.Knowledge{
					KnowledgeID:   uuid.NewString(),
					BankID:        bankID,
					KnowledgeName: knowledgeName,
					KnowledgeSort: nextSort,
				}
				if createErr := s.knowledges.Create(ctx, newK); createErr != nil {
					return WrapBizError("自动创建知识点失败", createErr)
				}
				id := newK.KnowledgeID
				knowledgeID = &id
			} else {
				return WrapBizError("查询知识点失败", e)
			}
		}
		if imageFileID != nil {
			f, e := s.files.GetByID(ctx, *imageFileID)
			if e != nil {
				if repo.IsNotFound(e) {
					return NewBizError("图片文件不存在，请重新上传")
				}
				return WrapBizError("校验图片文件失败", e)
			}
			ext := strings.ToLower(filepath.Ext(f.FilePath))
			if ext == "" && f.FileType != "" {
				ext = "." + strings.ToLower(strings.TrimPrefix(f.FileType, "."))
			}
			if !theoryImageExts[ext] {
				return NewBizError("题目图片只支持 png、jpg、gif、bmp 格式")
			}
		}

		row := &model.Question{
			QuestionID:      questionID,
			BankID:          bankID,
			QuestionType:    int16(in.QuestionType),
			KnowledgeID:     knowledgeID,
			DefaultScore:    theory.Round2(in.DefaultScore),
			Stem:            stem,
			ImageFileID:     imageFileID,
			QuestionOptions: string(optionsJSON),
			QuestionAnswer:  string(answerJSON),
			Analysis:        analysis,
		}
		if questionID == "" {
			row.QuestionID = uuid.NewString()
			if e := s.questions.Create(ctx, row); e != nil {
				return WrapBizError("新增试题失败", e)
			}
			savedID = row.QuestionID
			return nil
		}
		if e := s.questions.Update(ctx, row); e != nil {
			return WrapBizError("更新试题失败", e)
		}
		savedID = questionID
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.QuestionInfo(ctx, savedID)
}

// DeleteQuestions 删除单道或批量试题；被固定试卷引用时拒绝删除。
func (s *TheoryBankService) DeleteQuestions(ctx context.Context, in QuestionDeleteInput) error {
	idSet := make(map[string]bool)
	ids := make([]string, 0, len(in.QuestionIDs)+1)
	if id := strings.TrimSpace(in.QuestionID); id != "" {
		idSet[id] = true
		ids = append(ids, id)
	}
	for _, raw := range in.QuestionIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !idSet[id] {
			idSet[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return NewBizError("请选择要删除的试题")
	}

	return s.tx.InTx(ctx, func(ctx context.Context) error {
		rows, err := s.questions.ListByIDs(ctx, ids)
		if err != nil {
			return WrapBizError("查询待删除试题失败", err)
		}
		if len(rows) == 0 {
			return NewBizError("试题不存在或已删除")
		}
		// 按 bank_id 升序固定顺序加行锁，防止跨题库并发删除死锁。
		bankSet := make(map[string]bool)
		bankIDs := make([]string, 0)
		for _, row := range rows {
			if !bankSet[row.BankID] {
				bankSet[row.BankID] = true
				bankIDs = append(bankIDs, row.BankID)
			}
		}
		sort.Strings(bankIDs)
		for _, bID := range bankIDs {
			if _, err := s.banks.GetByIDForUpdate(ctx, bID); err != nil && !repo.IsNotFound(err) {
				return WrapBizError("锁定所属题库失败", err)
			}
		}

		paperNames, err := s.questions.ListReferencingPaperNames(ctx, ids)
		if err != nil {
			return WrapBizError("检查试题试卷引用失败", err)
		}
		if len(paperNames) > 0 {
			return NewBizError(fmt.Sprintf("试题已被固定试卷%s选用，请先从试卷中移除", formatQuotedNames(paperNames)))
		}
		if err := s.questions.SoftDeleteByIDs(ctx, ids); err != nil {
			return WrapBizError("删除试题失败", err)
		}
		return nil
	})
}

// ---------- 辅助转换与统计 ----------

func (s *TheoryBankService) enrichQuestionDTOs(ctx context.Context, list []model.Question) ([]QuestionDTO, error) {
	if len(list) == 0 {
		return []QuestionDTO{}, nil
	}
	kIDs := make([]string, 0)
	kSeen := make(map[string]bool)
	fIDs := make([]string, 0)
	fSeen := make(map[string]bool)
	for _, q := range list {
		if q.KnowledgeID != nil && *q.KnowledgeID != "" && !kSeen[*q.KnowledgeID] {
			kSeen[*q.KnowledgeID] = true
			kIDs = append(kIDs, *q.KnowledgeID)
		}
		if q.ImageFileID != nil && *q.ImageFileID != "" && !fSeen[*q.ImageFileID] {
			fSeen[*q.ImageFileID] = true
			fIDs = append(fIDs, *q.ImageFileID)
		}
	}

	kNames, err := s.knowledges.MapNamesByIDs(ctx, kIDs)
	if err != nil {
		return nil, WrapBizError("查询知识点名称失败", err)
	}
	fPaths, err := s.files.MapPathsByIDs(ctx, fIDs)
	if err != nil {
		return nil, WrapBizError("查询试题图片路径失败", err)
	}

	res := make([]QuestionDTO, 0, len(list))
	for _, q := range list {
		dto, err := toQuestionDTO(q, kNames, fPaths)
		if err != nil {
			return nil, WrapBizError("解析试题结构失败", err)
		}
		res = append(res, dto)
	}
	return res, nil
}

func toBankDTO(b model.Bank, questionCount, paperCount int) BankDTO {
	return BankDTO{
		BankID:        b.BankID,
		BankName:      b.BankName,
		BankDetail:    b.BankDetail,
		QuestionCount: questionCount,
		PaperCount:    paperCount,
		CreateAt:      FormatTime(b.CreateAt),
		UpdateAt:      FormatTime(b.UpdateAt),
	}
}

func toKnowledgeDTO(k model.Knowledge, questionCount int) KnowledgeDTO {
	return KnowledgeDTO{
		KnowledgeID:   k.KnowledgeID,
		BankID:        k.BankID,
		KnowledgeName: k.KnowledgeName,
		KnowledgeSort: k.KnowledgeSort,
		QuestionCount: questionCount,
		CreateAt:      FormatTime(k.CreateAt),
		UpdateAt:      FormatTime(k.UpdateAt),
	}
}

func toQuestionDTO(q model.Question, kNames, fPaths map[string]string) (QuestionDTO, error) {
	options := []theory.Option{}
	if strings.TrimSpace(q.QuestionOptions) != "" {
		if err := json.Unmarshal([]byte(q.QuestionOptions), &options); err != nil {
			return QuestionDTO{}, err
		}
	}
	var answer theory.Answer
	if strings.TrimSpace(q.QuestionAnswer) != "" {
		if err := json.Unmarshal([]byte(q.QuestionAnswer), &answer); err != nil {
			return QuestionDTO{}, err
		}
	}
	kName := ""
	if q.KnowledgeID != nil && *q.KnowledgeID != "" {
		kName = kNames[*q.KnowledgeID]
	}
	imgPath := ""
	if q.ImageFileID != nil && *q.ImageFileID != "" {
		imgPath = fPaths[*q.ImageFileID]
	}
	qType := int(q.QuestionType)
	return QuestionDTO{
		QuestionID:       q.QuestionID,
		BankID:           q.BankID,
		QuestionType:     qType,
		QuestionTypeName: theory.TypeName(qType),
		KnowledgeID:      q.KnowledgeID,
		KnowledgeName:    kName,
		DefaultScore:     q.DefaultScore,
		Stem:             q.Stem,
		ImageFileID:      q.ImageFileID,
		ImagePath:        imgPath,
		Options:          options,
		Answer:           answer,
		AnswerText:       theory.AnswerText(qType, answer),
		Analysis:         q.Analysis,
		CreateAt:         FormatTime(q.CreateAt),
		UpdateAt:         FormatTime(q.UpdateAt),
	}, nil
}

// aggregateBankStats 在应用层汇总题库的题型、知识点、分值与题型分值组合题量（跨库无方言差异）。
func aggregateBankStats(rows []repo.QuestionStatRow, knowledges []model.Knowledge) (
	typeCounts []TheoryCountItem,
	knowledgeCounts []TheoryCountItem,
	scoreCounts []TheoryCountItem,
	typeScoreCounts []TheoryTypeScoreCount,
) {
	typeMap := make(map[int]int)
	kMap := make(map[string]int)
	unclassifiedCount := 0
	scoreMap := make(map[int64]int)
	typeScoreMap := make(map[int]map[int64]int)

	for _, row := range rows {
		qt := int(row.QuestionType)
		typeMap[qt]++

		if row.KnowledgeID == nil || strings.TrimSpace(*row.KnowledgeID) == "" {
			unclassifiedCount++
		} else {
			kMap[*row.KnowledgeID]++
		}

		sc := theory.Cents(row.DefaultScore)
		scoreMap[sc]++

		if typeScoreMap[qt] == nil {
			typeScoreMap[qt] = make(map[int64]int)
		}
		typeScoreMap[qt][sc]++
	}

	typeCounts = make([]TheoryCountItem, 0, len(typeMap))
	for _, qt := range []int{theory.TypeJudge, theory.TypeSingle, theory.TypeMulti, theory.TypeFill} {
		if cnt := typeMap[qt]; cnt > 0 {
			typeCounts = append(typeCounts, TheoryCountItem{
				QuestionType: qt,
				Name:         theory.TypeName(qt),
				Count:        cnt,
			})
		}
	}

	knowledgeCounts = make([]TheoryCountItem, 0, len(knowledges)+1)
	for _, k := range knowledges {
		if cnt := kMap[k.KnowledgeID]; cnt > 0 {
			id := k.KnowledgeID
			knowledgeCounts = append(knowledgeCounts, TheoryCountItem{
				KnowledgeID: &id,
				Name:        k.KnowledgeName,
				Count:       cnt,
			})
		}
	}
	if unclassifiedCount > 0 {
		knowledgeCounts = append(knowledgeCounts, TheoryCountItem{
			KnowledgeID: nil,
			Name:        "未分类",
			Count:       unclassifiedCount,
		})
	}

	scoreKeys := make([]int64, 0, len(scoreMap))
	for sc := range scoreMap {
		scoreKeys = append(scoreKeys, sc)
	}
	sort.Slice(scoreKeys, func(i, j int) bool { return scoreKeys[i] < scoreKeys[j] })
	scoreCounts = make([]TheoryCountItem, 0, len(scoreKeys))
	for _, sc := range scoreKeys {
		val := float64(sc) / 100
		scoreCounts = append(scoreCounts, TheoryCountItem{
			Score: val,
			Name:  theory.FormatScore(val) + "分",
			Count: scoreMap[sc],
		})
	}

	typeScoreCounts = make([]TheoryTypeScoreCount, 0)
	for _, qt := range []int{theory.TypeJudge, theory.TypeSingle, theory.TypeMulti, theory.TypeFill} {
		m := typeScoreMap[qt]
		if len(m) == 0 {
			continue
		}
		ks := make([]int64, 0, len(m))
		for sc := range m {
			ks = append(ks, sc)
		}
		sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
		for _, sc := range ks {
			typeScoreCounts = append(typeScoreCounts, TheoryTypeScoreCount{
				QuestionType: qt,
				Score:        float64(sc) / 100,
				Count:        m[sc],
			})
		}
	}
	return typeCounts, knowledgeCounts, scoreCounts, typeScoreCounts
}

func validateText(value, label string, maxLen int, required bool) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" && required {
		return "", NewBizError(fmt.Sprintf("请输入%s", label))
	}
	if utf8.RuneCountInString(value) > maxLen {
		return "", NewBizError(fmt.Sprintf("%s不能超过 %d 字", label, maxLen))
	}
	return value, nil
}

func validateKnowledgeName(value string) (string, error) {
	name, err := validateText(value, "知识点名称", 30, true)
	if err != nil {
		return "", err
	}
	if name == "未分类" {
		return "", NewBizError("“未分类”是系统保留名称，请更换知识点名称")
	}
	return name, nil
}

func normalizeOptionalUUID(ptr *string) *string {
	if ptr == nil {
		return nil
	}
	v := strings.TrimSpace(*ptr)
	if v == "" || v == repo.UnclassifiedKnowledgeID {
		return nil
	}
	return &v
}

func formatQuotedNames(names []string) string {
	shown := names
	if len(shown) > 3 {
		shown = shown[:3]
	}
	text := "「" + strings.Join(shown, "」「") + "」"
	if len(names) > len(shown) {
		text += fmt.Sprintf("等 %d 项", len(names))
	}
	return text
}
