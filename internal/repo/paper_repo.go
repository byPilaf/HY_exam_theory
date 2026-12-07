package repo

import (
	"context"
	"strings"
	"time"

	"exam-theory/internal/model"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PaperRepo 理论试卷模板数据访问层（操作 exam_theory_paper / paper_question / paper_rule）。
type PaperRepo struct {
	BaseRepo
}

// NewPaperRepo 创建试卷 Repository 实例。
func NewPaperRepo(base *gorm.DB) *PaperRepo {
	return &PaperRepo{BaseRepo: NewBaseRepo(base)}
}

// PaperListFilter 试卷列表筛选与分页条件。
type PaperListFilter struct {
	PageQuery
	Keyword    string // 关键字（匹配试卷名称与说明）
	BankID     string // 来源题库 ID（为空表示不限）
	PaperMode  int    // 组卷模式筛选（0 表示不限，1 固定卷，2 随机卷）
	GradeScale int    // 评定制筛选（0 表示不限，4 四级制，2 两级制）
}

// GetByID 按主键查询未软删试卷。
func (r *PaperRepo) GetByID(ctx context.Context, paperID string) (*model.Paper, error) {
	var paper model.Paper
	if err := r.DB(ctx).Where("paper_id = ? AND delete_at IS NULL", paperID).First(&paper).Error; err != nil {
		return nil, err
	}
	return &paper, nil
}

// GetByIDForUpdate 加行锁查询未软删试卷（用于并发编辑、删除互斥）。
func (r *PaperRepo) GetByIDForUpdate(ctx context.Context, paperID string) (*model.Paper, error) {
	var paper model.Paper
	if err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("paper_id = ? AND delete_at IS NULL", paperID).
		First(&paper).Error; err != nil {
		return nil, err
	}
	return &paper, nil
}

// ExistsByName 检查未软删试卷中是否存在同名试卷（可排除指定 paperID）。
func (r *PaperRepo) ExistsByName(ctx context.Context, name, excludePaperID string) (bool, error) {
	q := r.DB(ctx).Model(&model.Paper{}).Where("delete_at IS NULL AND paper_name = ?", strings.TrimSpace(name))
	if excludePaperID != "" {
		q = q.Where("paper_id <> ?", excludePaperID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// List 按筛选条件分页查询未软删试卷列表。
func (r *PaperRepo) List(ctx context.Context, filter PaperListFilter) (*PageResult[model.Paper], error) {
	page, size, offset := filter.PageQuery.Normalize()
	q := r.DB(ctx).Model(&model.Paper{}).Where("delete_at IS NULL")

	if bankID := strings.TrimSpace(filter.BankID); bankID != "" {
		q = q.Where("bank_id = ?", bankID)
	}
	if filter.PaperMode > 0 {
		q = q.Where("paper_mode = ?", filter.PaperMode)
	}
	if filter.GradeScale > 0 {
		q = q.Where("grade_scale = ?", filter.GradeScale)
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := LikePattern(kw)
		q = q.Where("LOWER(paper_name) LIKE ? ESCAPE '!' OR LOWER(paper_detail) LIKE ? ESCAPE '!'", like, like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}

	list := make([]model.Paper, 0)
	if total > 0 {
		if err := q.Order("create_at DESC, paper_id ASC").Offset(offset).Limit(size).Find(&list).Error; err != nil {
			return nil, err
		}
	}
	return &PageResult[model.Paper]{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: size,
	}, nil
}

// Create 新增试卷主记录，自动补全 UUID 与时间戳。
func (r *PaperRepo) Create(ctx context.Context, paper *model.Paper) error {
	now := time.Now()
	if paper.PaperID == "" {
		paper.PaperID = uuid.NewString()
	}
	if paper.CreateAt.IsZero() {
		paper.CreateAt = now
	}
	if paper.UpdateAt.IsZero() {
		paper.UpdateAt = now
	}
	return r.DB(ctx).Create(paper).Error
}

// Update 显式更新试卷主表字段（使用 map 避免零值如 duration_seconds=0 被忽略）。
func (r *PaperRepo) Update(ctx context.Context, paper *model.Paper) error {
	return r.DB(ctx).Model(&model.Paper{}).
		Where("paper_id = ? AND delete_at IS NULL", paper.PaperID).
		Updates(map[string]any{
			"bank_id":          paper.BankID,
			"paper_name":       paper.PaperName,
			"paper_detail":     paper.PaperDetail,
			"total_score":      paper.TotalScore,
			"grade_scale":      paper.GradeScale,
			"excellent_score":  paper.ExcellentScore,
			"good_score":       paper.GoodScore,
			"pass_score":       paper.PassScore,
			"duration_seconds": paper.DurationSeconds,
			"paper_mode":       paper.PaperMode,
			"update_at":        time.Now(),
		}).Error
}

// SoftDelete 软删除指定试卷。
func (r *PaperRepo) SoftDelete(ctx context.Context, paperID string) error {
	now := time.Now()
	return r.DB(ctx).Model(&model.Paper{}).
		Where("paper_id = ? AND delete_at IS NULL", paperID).
		Updates(map[string]any{
			"delete_at": now,
			"update_at": now,
		}).Error
}

// ClearItems 清空指定试卷下的固定试题明细与随机抽题规则（用于编辑重写）。
func (r *PaperRepo) ClearItems(ctx context.Context, paperID string) error {
	if err := r.DB(ctx).Where("paper_id = ?", paperID).Delete(&model.PaperQuestion{}).Error; err != nil {
		return err
	}
	return r.DB(ctx).Where("paper_id = ?", paperID).Delete(&model.PaperRule{}).Error
}

// CreateQuestionsBatch 批量写入固定卷试题明细（每批 100 条）。
func (r *PaperRepo) CreateQuestionsBatch(ctx context.Context, items []model.PaperQuestion) error {
	if len(items) == 0 {
		return nil
	}
	now := time.Now()
	for i := range items {
		if items[i].ID == "" {
			items[i].ID = uuid.NewString()
		}
		if items[i].CreateAt.IsZero() {
			items[i].CreateAt = now
		}
	}
	return r.DB(ctx).CreateInBatches(items, 100).Error
}

// CreateRulesBatch 批量写入随机卷抽题规则（每批 100 条）。
func (r *PaperRepo) CreateRulesBatch(ctx context.Context, rules []model.PaperRule) error {
	if len(rules) == 0 {
		return nil
	}
	now := time.Now()
	for i := range rules {
		if rules[i].RuleID == "" {
			rules[i].RuleID = uuid.NewString()
		}
		if rules[i].CreateAt.IsZero() {
			rules[i].CreateAt = now
		}
	}
	return r.DB(ctx).CreateInBatches(rules, 100).Error
}

// ListQuestions 查询指定固定卷的全部题目明细（按排序号升序）。
func (r *PaperRepo) ListQuestions(ctx context.Context, paperID string) ([]model.PaperQuestion, error) {
	list := make([]model.PaperQuestion, 0)
	if err := r.DB(ctx).
		Where("paper_id = ?", paperID).
		Order("question_sort ASC, id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// ListRules 查询指定随机卷的全部抽题规则（按排序号升序）。
func (r *PaperRepo) ListRules(ctx context.Context, paperID string) ([]model.PaperRule, error) {
	list := make([]model.PaperRule, 0)
	if err := r.DB(ctx).
		Where("paper_id = ?", paperID).
		Order("rule_sort ASC, rule_id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// ListRulesByPaperIDs 批量查询多张随机卷的抽题规则并按 paper_id 分组。
func (r *PaperRepo) ListRulesByPaperIDs(ctx context.Context, paperIDs []string) (map[string][]model.PaperRule, error) {
	result := make(map[string][]model.PaperRule, len(paperIDs))
	if len(paperIDs) == 0 {
		return result, nil
	}
	var rows []model.PaperRule
	if err := r.DB(ctx).
		Where("paper_id IN ?", paperIDs).
		Order("paper_id ASC, rule_sort ASC, rule_id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.PaperID] = append(result[row.PaperID], row)
	}
	return result, nil
}

// CountQuestionsByPapers 批量统计多张试卷的题量（固定卷按明细行数，随机卷按规则 pick_count 求和）。
func (r *PaperRepo) CountQuestionsByPapers(ctx context.Context, papers []model.Paper) (map[string]int, error) {
	counts := make(map[string]int, len(papers))
	if len(papers) == 0 {
		return counts, nil
	}
	fixedIDs := make([]string, 0)
	randomIDs := make([]string, 0)
	for _, p := range papers {
		if int(p.PaperMode) == theory.ModeFixed {
			fixedIDs = append(fixedIDs, p.PaperID)
		} else {
			randomIDs = append(randomIDs, p.PaperID)
		}
	}

	type countRow struct {
		PaperID string `gorm:"column:paper_id"`
		Cnt     int    `gorm:"column:cnt"`
	}

	if len(fixedIDs) > 0 {
		var rows []countRow
		if err := r.DB(ctx).Model(&model.PaperQuestion{}).
			Select("paper_id, COUNT(1) AS cnt").
			Where("paper_id IN ?", fixedIDs).
			Group("paper_id").
			Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			counts[row.PaperID] = row.Cnt
		}
	}

	if len(randomIDs) > 0 {
		var rows []countRow
		if err := r.DB(ctx).Model(&model.PaperRule{}).
			Select("paper_id, COALESCE(SUM(pick_count), 0) AS cnt").
			Where("paper_id IN ?", randomIDs).
			Group("paper_id").
			Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			counts[row.PaperID] = row.Cnt
		}
	}
	return counts, nil
}

// CountExamsByPapers 批量统计引用指定试卷的未软删考核场次数。
func (r *PaperRepo) CountExamsByPapers(ctx context.Context, paperIDs []string) (map[string]int, error) {
	counts := make(map[string]int, len(paperIDs))
	if len(paperIDs) == 0 {
		return counts, nil
	}
	var rows []struct {
		PaperID string `gorm:"column:paper_id"`
		Cnt     int    `gorm:"column:cnt"`
	}
	if err := r.DB(ctx).Model(&model.Exam{}).
		Select("paper_id, COUNT(1) AS cnt").
		Where("paper_id IN ? AND delete_at IS NULL", paperIDs).
		Group("paper_id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.PaperID] = row.Cnt
	}
	return counts, nil
}

// ListReferencingExamTitles 查询仍引用指定试卷的未软删考核名称列表（用于删除保护提示）。
func (r *PaperRepo) ListReferencingExamTitles(ctx context.Context, paperID string) ([]string, error) {
	titles := make([]string, 0)
	if err := r.DB(ctx).Model(&model.Exam{}).
		Where("paper_id = ? AND delete_at IS NULL", paperID).
		Order("create_at ASC, exam_id ASC").
		Pluck("title", &titles).Error; err != nil {
		return nil, err
	}
	return titles, nil
}
