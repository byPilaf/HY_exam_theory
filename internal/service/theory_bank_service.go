package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"exam-theory/internal/db"
	"exam-theory/internal/model"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
)

// TheoryBankService 题库、知识点、试题与 Excel 批量导入业务服务。
// 知识点、试题与导入方法分别拆分在同包的 theory_knowledge_service.go、theory_question_service.go 与 theory_import_service.go。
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

// ---------- 题库统计与包内共享辅助 ----------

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
