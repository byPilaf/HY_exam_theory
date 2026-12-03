package repo

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"exam-theory/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// KnowledgeRepo 题库知识点数据访问层（操作 exam_theory_knowledge）。
type KnowledgeRepo struct {
	BaseRepo
}

// NewKnowledgeRepo 创建知识点 Repository 实例。
func NewKnowledgeRepo(base *gorm.DB) *KnowledgeRepo {
	return &KnowledgeRepo{BaseRepo: NewBaseRepo(base)}
}

// GetByID 按主键查询未软删知识点。
func (r *KnowledgeRepo) GetByID(ctx context.Context, knowledgeID string) (*model.Knowledge, error) {
	var k model.Knowledge
	if err := r.DB(ctx).Where("knowledge_id = ? AND delete_at IS NULL", knowledgeID).First(&k).Error; err != nil {
		return nil, err
	}
	return &k, nil
}

// GetByBankAndName 按题库 ID 与知识点名称查询未软删知识点。
func (r *KnowledgeRepo) GetByBankAndName(ctx context.Context, bankID, name string) (*model.Knowledge, error) {
	var k model.Knowledge
	if err := r.DB(ctx).
		Where("bank_id = ? AND delete_at IS NULL AND knowledge_name = ?", bankID, strings.TrimSpace(name)).
		First(&k).Error; err != nil {
		return nil, err
	}
	return &k, nil
}

// ListByBank 查询指定题库下全部未软删知识点（按排序号升序）。
func (r *KnowledgeRepo) ListByBank(ctx context.Context, bankID string) ([]model.Knowledge, error) {
	list := make([]model.Knowledge, 0)
	if err := r.DB(ctx).
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Order("knowledge_sort ASC, create_at ASC, knowledge_id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// MapNamesByIDs 批量查询知识点 ID 到名称的映射（仅未软删）。
func (r *KnowledgeRepo) MapNamesByIDs(ctx context.Context, ids []string) (map[string]string, error) {
	result := make(map[string]string)
	if len(ids) == 0 {
		return result, nil
	}
	var rows []struct {
		KnowledgeID   string `gorm:"column:knowledge_id"`
		KnowledgeName string `gorm:"column:knowledge_name"`
	}
	if err := r.DB(ctx).Model(&model.Knowledge{}).
		Select("knowledge_id, knowledge_name").
		Where("knowledge_id IN ? AND delete_at IS NULL", ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.KnowledgeID] = row.KnowledgeName
	}
	return result, nil
}

// ExistsByName 检查同题库内未软删知识点是否存在同名（可排除指定 knowledgeID）。
func (r *KnowledgeRepo) ExistsByName(ctx context.Context, bankID, name, excludeID string) (bool, error) {
	q := r.DB(ctx).Model(&model.Knowledge{}).
		Where("bank_id = ? AND delete_at IS NULL AND knowledge_name = ?", bankID, strings.TrimSpace(name))
	if excludeID != "" {
		q = q.Where("knowledge_id <> ?", excludeID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// NextSort 返回指定题库下新增知识点应使用的下一个排序号。
func (r *KnowledgeRepo) NextSort(ctx context.Context, bankID string) (int, error) {
	var maxSort int
	if err := r.DB(ctx).Model(&model.Knowledge{}).
		Select("COALESCE(MAX(knowledge_sort), 0)").
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Scan(&maxSort).Error; err != nil {
		return 0, err
	}
	return maxSort + 1, nil
}

// Create 新增单条知识点记录。
func (r *KnowledgeRepo) Create(ctx context.Context, k *model.Knowledge) error {
	now := time.Now()
	if k.KnowledgeID == "" {
		k.KnowledgeID = uuid.NewString()
	}
	if k.CreateAt.IsZero() {
		k.CreateAt = now
	}
	if k.UpdateAt.IsZero() {
		k.UpdateAt = now
	}
	return r.DB(ctx).Create(k).Error
}

// CreateBatch 批量新增知识点记录（每批 100 条）。
func (r *KnowledgeRepo) CreateBatch(ctx context.Context, list []model.Knowledge) error {
	if len(list) == 0 {
		return nil
	}
	now := time.Now()
	for i := range list {
		if list[i].KnowledgeID == "" {
			list[i].KnowledgeID = uuid.NewString()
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

// Update 更新知识点名称与可选排序号。
func (r *KnowledgeRepo) Update(ctx context.Context, knowledgeID, name string, sortVal *int) error {
	updates := map[string]any{
		"knowledge_name": name,
		"update_at":      time.Now(),
	}
	if sortVal != nil {
		updates["knowledge_sort"] = *sortVal
	}
	return r.DB(ctx).Model(&model.Knowledge{}).
		Where("knowledge_id = ? AND delete_at IS NULL", knowledgeID).
		Updates(updates).Error
}

// SoftDelete 软删除指定知识点。
func (r *KnowledgeRepo) SoftDelete(ctx context.Context, knowledgeID string) error {
	now := time.Now()
	return r.DB(ctx).Model(&model.Knowledge{}).
		Where("knowledge_id = ? AND delete_at IS NULL", knowledgeID).
		Updates(map[string]any{
			"delete_at": now,
			"update_at": now,
		}).Error
}

// SoftDeleteByBank 软删除指定题库下的全部知识点。
func (r *KnowledgeRepo) SoftDeleteByBank(ctx context.Context, bankID string) error {
	now := time.Now()
	return r.DB(ctx).Model(&model.Knowledge{}).
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Updates(map[string]any{
			"delete_at": now,
			"update_at": now,
		}).Error
}

// CountQuestionsByBank 统计指定题库下各知识点对应的未软删试题数。
func (r *KnowledgeRepo) CountQuestionsByBank(ctx context.Context, bankID string) (map[string]int, error) {
	counts := make(map[string]int)
	var rows []struct {
		KnowledgeID *string `gorm:"column:knowledge_id"`
		Cnt         int     `gorm:"column:cnt"`
	}
	if err := r.DB(ctx).Model(&model.Question{}).
		Select("knowledge_id, COUNT(1) AS cnt").
		Where("bank_id = ? AND delete_at IS NULL AND knowledge_id IS NOT NULL AND knowledge_id <> ''", bankID).
		Group("knowledge_id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.KnowledgeID != nil && *row.KnowledgeID != "" {
			counts[*row.KnowledgeID] = row.Cnt
		}
	}
	return counts, nil
}

// ListReferencingPaperNames 查询随机卷抽题规则中引用了指定知识点的未软删试卷名称列表。
// 为保持跨数据库兼容（不依赖数据库 JSON 运算符），在应用层解析 rule.knowledge_ids JSON 数组。
func (r *KnowledgeRepo) ListReferencingPaperNames(ctx context.Context, bankID, knowledgeID string) ([]string, error) {
	var papers []model.Paper
	if err := r.DB(ctx).
		Select("paper_id, paper_name").
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Order("create_at ASC, paper_id ASC").
		Find(&papers).Error; err != nil {
		return nil, err
	}
	if len(papers) == 0 {
		return nil, nil
	}
	paperIDs := make([]string, 0, len(papers))
	paperNameByID := make(map[string]string, len(papers))
	for _, p := range papers {
		paperIDs = append(paperIDs, p.PaperID)
		paperNameByID[p.PaperID] = p.PaperName
	}

	var rules []model.PaperRule
	if err := r.DB(ctx).
		Select("paper_id, knowledge_ids").
		Where("paper_id IN ?", paperIDs).
		Find(&rules).Error; err != nil {
		return nil, err
	}

	hitPaper := make(map[string]bool)
	for _, rule := range rules {
		if strings.TrimSpace(rule.KnowledgeIDs) == "" {
			continue
		}
		var ids []string
		if err := json.Unmarshal([]byte(rule.KnowledgeIDs), &ids); err != nil {
			continue
		}
		for _, id := range ids {
			if id == knowledgeID {
				hitPaper[rule.PaperID] = true
				break
			}
		}
	}

	names := make([]string, 0, len(hitPaper))
	for _, p := range papers {
		if hitPaper[p.PaperID] {
			names = append(names, paperNameByID[p.PaperID])
		}
	}
	return names, nil
}
