package repo

import (
	"context"
	"strings"
	"time"

	"exam-theory/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// UnclassifiedKnowledgeID 全零 UUID，用于筛选或规则中表示“未分类”知识点。
const UnclassifiedKnowledgeID = "00000000-0000-0000-0000-000000000000"

// QuestionRepo 理论试题数据访问层（操作 exam_theory_question）。
type QuestionRepo struct {
	BaseRepo
}

// NewQuestionRepo 创建试题 Repository 实例。
func NewQuestionRepo(base *gorm.DB) *QuestionRepo {
	return &QuestionRepo{BaseRepo: NewBaseRepo(base)}
}

// QuestionListFilter 试题列表筛选与分页条件。
type QuestionListFilter struct {
	PageQuery
	BankID        string    // 所属题库 ID（必填）
	QuestionType  int       // 题型筛选（0 表示不限）
	DefaultScores []float64 // 默认分值筛选（空数组表示不限）
	KnowledgeIDs  []string  // 知识点 ID 集合（含全零 UUID 表示包含未分类）
	Keyword       string    // 关键字（匹配题干与解析）
}

// QuestionStemBrief 试题题型与题干摘要（用于导入去重）。
type QuestionStemBrief struct {
	QuestionType int16  `gorm:"column:question_type"` // 题型
	Stem         string `gorm:"column:stem"`          // 题干
}

// QuestionStatRow 试题统计轻量行（用于题库详情多维汇总）。
type QuestionStatRow struct {
	QuestionType int16   `gorm:"column:question_type"` // 题型
	KnowledgeID  *string `gorm:"column:knowledge_id"`  // 知识点 ID
	DefaultScore float64 `gorm:"column:default_score"` // 默认分值
}

// QuestionPoolRow 抽题题池轻量行（用于随机卷可行性校验与抽题）。
type QuestionPoolRow struct {
	QuestionID   string  `gorm:"column:question_id"`   // 试题主键 UUID
	QuestionType int16   `gorm:"column:question_type"` // 题型
	KnowledgeID  *string `gorm:"column:knowledge_id"`  // 知识点 ID
	DefaultScore float64 `gorm:"column:default_score"` // 默认分值
}

// GetByID 按主键查询未软删试题。
func (r *QuestionRepo) GetByID(ctx context.Context, questionID string) (*model.Question, error) {
	var q model.Question
	if err := r.DB(ctx).Where("question_id = ? AND delete_at IS NULL", questionID).First(&q).Error; err != nil {
		return nil, err
	}
	return &q, nil
}

// ListByIDs 批量查询未软删试题列表。
func (r *QuestionRepo) ListByIDs(ctx context.Context, ids []string) ([]model.Question, error) {
	list := make([]model.Question, 0)
	if len(ids) == 0 {
		return list, nil
	}
	if err := r.DB(ctx).Where("question_id IN ? AND delete_at IS NULL", ids).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// ListByIDsIncludeDeleted 批量查询试题列表（包含已软删除记录，用于固定卷详情展示与删除标记）。
func (r *QuestionRepo) ListByIDsIncludeDeleted(ctx context.Context, ids []string) ([]model.Question, error) {
	list := make([]model.Question, 0)
	if len(ids) == 0 {
		return list, nil
	}
	if err := r.DB(ctx).Where("question_id IN ?", ids).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// ListPoolByBank 查询指定题库内全部未软删试题的轻量题池（按创建时间升序，保证确定性校验顺序一致）。
func (r *QuestionRepo) ListPoolByBank(ctx context.Context, bankID string) ([]QuestionPoolRow, error) {
	rows := make([]QuestionPoolRow, 0)
	if err := r.DB(ctx).Model(&model.Question{}).
		Select("question_id, question_type, knowledge_id, default_score").
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Order("create_at ASC, question_id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListByBank 查询指定题库内全部未软删试题完整记录（按创建时间升序，用于考核冻结随机卷题池）。
func (r *QuestionRepo) ListByBank(ctx context.Context, bankID string) ([]model.Question, error) {
	rows := make([]model.Question, 0)
	if err := r.DB(ctx).
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Order("create_at ASC, question_id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// List 按筛选条件分页查询未软删试题列表。
func (r *QuestionRepo) List(ctx context.Context, filter QuestionListFilter) (*PageResult[model.Question], error) {
	page, size, offset := filter.PageQuery.Normalize()
	q := r.DB(ctx).Model(&model.Question{}).Where("bank_id = ? AND delete_at IS NULL", filter.BankID)

	if filter.QuestionType > 0 {
		q = q.Where("question_type = ?", filter.QuestionType)
	}
	if len(filter.DefaultScores) > 0 {
		q = q.Where("default_score IN ?", filter.DefaultScores)
	}
	if len(filter.KnowledgeIDs) > 0 {
		includeUnclassified := false
		normalIDs := make([]string, 0, len(filter.KnowledgeIDs))
		for _, id := range filter.KnowledgeIDs {
			trimmed := strings.TrimSpace(id)
			if trimmed == "" || trimmed == UnclassifiedKnowledgeID {
				includeUnclassified = true
			} else {
				normalIDs = append(normalIDs, trimmed)
			}
		}
		switch {
		case includeUnclassified && len(normalIDs) > 0:
			q = q.Where("(knowledge_id IS NULL OR knowledge_id = '' OR knowledge_id IN ?)", normalIDs)
		case includeUnclassified:
			q = q.Where("(knowledge_id IS NULL OR knowledge_id = '')")
		case len(normalIDs) > 0:
			q = q.Where("knowledge_id IN ?", normalIDs)
		}
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := LikePattern(kw)
		q = q.Where("LOWER(stem) LIKE ? ESCAPE '!' OR LOWER(analysis) LIKE ? ESCAPE '!'", like, like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}

	list := make([]model.Question, 0)
	if total > 0 {
		if err := q.Order("create_at DESC, question_id ASC").Offset(offset).Limit(size).Find(&list).Error; err != nil {
			return nil, err
		}
	}
	return &PageResult[model.Question]{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: size,
	}, nil
}

// Create 新增单条试题记录。
func (r *QuestionRepo) Create(ctx context.Context, q *model.Question) error {
	now := time.Now()
	if q.QuestionID == "" {
		q.QuestionID = uuid.NewString()
	}
	if q.CreateAt.IsZero() {
		q.CreateAt = now
	}
	if q.UpdateAt.IsZero() {
		q.UpdateAt = now
	}
	return r.DB(ctx).Create(q).Error
}

// CreateBatch 批量新增试题记录（每批 100 条）。
func (r *QuestionRepo) CreateBatch(ctx context.Context, list []model.Question) error {
	if len(list) == 0 {
		return nil
	}
	now := time.Now()
	for i := range list {
		if list[i].QuestionID == "" {
			list[i].QuestionID = uuid.NewString()
		}
		if list[i].CreateAt.IsZero() {
			list[i].CreateAt = now
		}
		if list[i].UpdateAt.IsZero() {
			list[i].UpdateAt = now
		}
	}
	return r.DB(ctx).CreateInBatches(list, 100).Error
}

// Update 全字段显式更新试题内容（支持将 knowledge_id / image_file_id 清空为 NULL）。
func (r *QuestionRepo) Update(ctx context.Context, q *model.Question) error {
	return r.DB(ctx).Model(&model.Question{}).
		Where("question_id = ? AND delete_at IS NULL", q.QuestionID).
		Updates(map[string]any{
			"question_type":    q.QuestionType,
			"knowledge_id":     q.KnowledgeID,
			"default_score":    q.DefaultScore,
			"stem":             q.Stem,
			"image_file_id":    q.ImageFileID,
			"question_options": q.QuestionOptions,
			"question_answer":  q.QuestionAnswer,
			"analysis":         q.Analysis,
			"update_at":        time.Now(),
		}).Error
}

// SoftDeleteByIDs 批量软删除指定试题。
func (r *QuestionRepo) SoftDeleteByIDs(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	now := time.Now()
	return r.DB(ctx).Model(&model.Question{}).
		Where("question_id IN ? AND delete_at IS NULL", ids).
		Updates(map[string]any{
			"delete_at": now,
			"update_at": now,
		}).Error
}

// SoftDeleteByBank 软删除指定题库下的全部试题。
func (r *QuestionRepo) SoftDeleteByBank(ctx context.Context, bankID string) error {
	now := time.Now()
	return r.DB(ctx).Model(&model.Question{}).
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Updates(map[string]any{
			"delete_at": now,
			"update_at": now,
		}).Error
}

// ClearKnowledge 将归属于指定知识点的未软删试题重置为未分类（knowledge_id = NULL）。
func (r *QuestionRepo) ClearKnowledge(ctx context.Context, knowledgeID string) error {
	return r.DB(ctx).Model(&model.Question{}).
		Where("knowledge_id = ? AND delete_at IS NULL", knowledgeID).
		Updates(map[string]any{
			"knowledge_id": nil,
			"update_at":    time.Now(),
		}).Error
}

// ListStemsByBank 查询指定题库内全部未软删试题的题型与题干（用于导入去重）。
func (r *QuestionRepo) ListStemsByBank(ctx context.Context, bankID string) ([]QuestionStemBrief, error) {
	rows := make([]QuestionStemBrief, 0)
	if err := r.DB(ctx).Model(&model.Question{}).
		Select("question_type, stem").
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListStatRowsByBank 查询指定题库内全部未软删试题的统计维度列。
func (r *QuestionRepo) ListStatRowsByBank(ctx context.Context, bankID string) ([]QuestionStatRow, error) {
	rows := make([]QuestionStatRow, 0)
	if err := r.DB(ctx).Model(&model.Question{}).
		Select("question_type, knowledge_id, default_score").
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListReferencingPaperNames 查询固定卷明细中引用了指定试题集合的未软删试卷名称列表（去重）。
func (r *QuestionRepo) ListReferencingPaperNames(ctx context.Context, questionIDs []string) ([]string, error) {
	if len(questionIDs) == 0 {
		return nil, nil
	}
	var rows []struct {
		PaperID   string `gorm:"column:paper_id"`
		PaperName string `gorm:"column:paper_name"`
	}
	if err := r.DB(ctx).
		Table("exam_theory_paper_question pq").
		Select("DISTINCT p.paper_id, p.paper_name").
		Joins("JOIN exam_theory_paper p ON p.paper_id = pq.paper_id").
		Where("pq.question_id IN ? AND p.delete_at IS NULL", questionIDs).
		Order("p.paper_name ASC, p.paper_id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.PaperName)
	}
	return names, nil
}

// RandomPaperWithRules 描述一张未软删随机试卷及其全部抽题规则（用于删题前可行性校验）。
type RandomPaperWithRules struct {
	PaperID   string            // 试卷 ID
	PaperName string            // 试卷名称
	Rules     []model.PaperRule // 抽题规则列表
}

// ListRandomPapersWithRulesByBank 查询指定题库下全部未软删的随机试卷及其抽题规则。
func (r *QuestionRepo) ListRandomPapersWithRulesByBank(ctx context.Context, bankID string) ([]RandomPaperWithRules, error) {
	var papers []model.Paper
	if err := r.DB(ctx).
		Select("paper_id, paper_name").
		Where("bank_id = ? AND paper_mode = ? AND delete_at IS NULL", bankID, 2).
		Order("paper_name ASC, paper_id ASC").
		Find(&papers).Error; err != nil {
		return nil, err
	}
	if len(papers) == 0 {
		return nil, nil
	}
	paperIDs := make([]string, 0, len(papers))
	for _, p := range papers {
		paperIDs = append(paperIDs, p.PaperID)
	}
	var rules []model.PaperRule
	if err := r.DB(ctx).
		Where("paper_id IN ?", paperIDs).
		Order("paper_id ASC, rule_sort ASC, rule_id ASC").
		Find(&rules).Error; err != nil {
		return nil, err
	}
	rulesByPaper := make(map[string][]model.PaperRule, len(papers))
	for _, rule := range rules {
		rulesByPaper[rule.PaperID] = append(rulesByPaper[rule.PaperID], rule)
	}
	res := make([]RandomPaperWithRules, 0, len(papers))
	for _, p := range papers {
		if len(rulesByPaper[p.PaperID]) == 0 {
			continue
		}
		res = append(res, RandomPaperWithRules{
			PaperID:   p.PaperID,
			PaperName: p.PaperName,
			Rules:     rulesByPaper[p.PaperID],
		})
	}
	return res, nil
}

// ListPoolRowsByBank 查询指定题库全部未软删试题的轻量抽题属性（含主键、题型、知识点、默认分值）。
func (r *QuestionRepo) ListPoolRowsByBank(ctx context.Context, bankID string) ([]model.Question, error) {
	rows := make([]model.Question, 0)
	if err := r.DB(ctx).
		Select("question_id, bank_id, question_type, knowledge_id, default_score").
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}
