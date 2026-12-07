package repo

import (
	"context"
	"strings"
	"time"

	"exam-theory/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BankRepo 理论题库数据访问层（操作 exam_theory_bank）。
type BankRepo struct {
	BaseRepo
}

// NewBankRepo 创建题库 Repository 实例。
func NewBankRepo(base *gorm.DB) *BankRepo {
	return &BankRepo{BaseRepo: NewBaseRepo(base)}
}

// BankListFilter 题库列表筛选与分页条件。
type BankListFilter struct {
	PageQuery
	Keyword string // 关键字（匹配题库名称与说明）
}

// GetByID 按主键查询未软删题库。
func (r *BankRepo) GetByID(ctx context.Context, bankID string) (*model.Bank, error) {
	var bank model.Bank
	if err := r.DB(ctx).Where("bank_id = ? AND delete_at IS NULL", bankID).First(&bank).Error; err != nil {
		return nil, err
	}
	return &bank, nil
}

// GetByIDForUpdate 加行锁查询未软删题库（用于并发修改、删除、导入互斥）。
func (r *BankRepo) GetByIDForUpdate(ctx context.Context, bankID string) (*model.Bank, error) {
	var bank model.Bank
	if err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		First(&bank).Error; err != nil {
		return nil, err
	}
	return &bank, nil
}

// ExistsByName 检查未软删题库中是否存在同名题库（可排除指定 bankID）。
func (r *BankRepo) ExistsByName(ctx context.Context, name, excludeBankID string) (bool, error) {
	q := r.DB(ctx).Model(&model.Bank{}).Where("delete_at IS NULL AND bank_name = ?", strings.TrimSpace(name))
	if excludeBankID != "" {
		q = q.Where("bank_id <> ?", excludeBankID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// Create 新增题库记录，自动补全 UUID 与时间戳。
func (r *BankRepo) Create(ctx context.Context, bank *model.Bank) error {
	now := time.Now()
	if bank.BankID == "" {
		bank.BankID = uuid.NewString()
	}
	if bank.CreateAt.IsZero() {
		bank.CreateAt = now
	}
	if bank.UpdateAt.IsZero() {
		bank.UpdateAt = now
	}
	return r.DB(ctx).Create(bank).Error
}

// Update 更新题库名称与说明（显式 map 更新，避免零值忽略）。
func (r *BankRepo) Update(ctx context.Context, bankID, bankName, bankDetail string) error {
	return r.DB(ctx).Model(&model.Bank{}).
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Updates(map[string]any{
			"bank_name":   bankName,
			"bank_detail": bankDetail,
			"update_at":   time.Now(),
		}).Error
}

// SoftDelete 软删除指定题库。
func (r *BankRepo) SoftDelete(ctx context.Context, bankID string) error {
	now := time.Now()
	return r.DB(ctx).Model(&model.Bank{}).
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Updates(map[string]any{
			"delete_at": now,
			"update_at": now,
		}).Error
}

// List 按关键字分页查询未软删题库列表。
func (r *BankRepo) List(ctx context.Context, filter BankListFilter) (*PageResult[model.Bank], error) {
	page, size, offset := filter.PageQuery.Normalize()
	q := r.DB(ctx).Model(&model.Bank{}).Where("delete_at IS NULL")

	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := LikePattern(kw)
		q = q.Where("LOWER(bank_name) LIKE ? ESCAPE '!' OR LOWER(bank_detail) LIKE ? ESCAPE '!'", like, like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}

	list := make([]model.Bank, 0)
	if total > 0 {
		if err := q.Order("create_at DESC, bank_id ASC").Offset(offset).Limit(size).Find(&list).Error; err != nil {
			return nil, err
		}
	}
	return &PageResult[model.Bank]{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: size,
	}, nil
}

// ListPaperNames 查询仍引用指定题库的未软删试卷名称列表。
func (r *BankRepo) ListPaperNames(ctx context.Context, bankID string) ([]string, error) {
	names := make([]string, 0)
	if err := r.DB(ctx).Model(&model.Paper{}).
		Where("bank_id = ? AND delete_at IS NULL", bankID).
		Order("create_at ASC, paper_id ASC").
		Pluck("paper_name", &names).Error; err != nil {
		return nil, err
	}
	return names, nil
}

// CountByBanks 批量统计多个题库各自的未软删试题数与试卷数。
func (r *BankRepo) CountByBanks(ctx context.Context, bankIDs []string) (questionCounts map[string]int, paperCounts map[string]int, err error) {
	questionCounts = make(map[string]int, len(bankIDs))
	paperCounts = make(map[string]int, len(bankIDs))
	if len(bankIDs) == 0 {
		return questionCounts, paperCounts, nil
	}

	type countRow struct {
		BankID string `gorm:"column:bank_id"`
		Cnt    int    `gorm:"column:cnt"`
	}

	var qRows []countRow
	if err = r.DB(ctx).Model(&model.Question{}).
		Select("bank_id, COUNT(1) AS cnt").
		Where("bank_id IN ? AND delete_at IS NULL", bankIDs).
		Group("bank_id").
		Find(&qRows).Error; err != nil {
		return nil, nil, err
	}
	for _, row := range qRows {
		questionCounts[row.BankID] = row.Cnt
	}

	var pRows []countRow
	if err = r.DB(ctx).Model(&model.Paper{}).
		Select("bank_id, COUNT(1) AS cnt").
		Where("bank_id IN ? AND delete_at IS NULL", bankIDs).
		Group("bank_id").
		Find(&pRows).Error; err != nil {
		return nil, nil, err
	}
	for _, row := range pRows {
		paperCounts[row.BankID] = row.Cnt
	}
	return questionCounts, paperCounts, nil
}

// MapNamesByIDs 批量查询题库 ID 到名称的映射。
func (r *BankRepo) MapNamesByIDs(ctx context.Context, bankIDs []string) (map[string]string, error) {
	result := make(map[string]string, len(bankIDs))
	if len(bankIDs) == 0 {
		return result, nil
	}
	var rows []struct {
		BankID   string `gorm:"column:bank_id"`
		BankName string `gorm:"column:bank_name"`
	}
	if err := r.DB(ctx).Model(&model.Bank{}).
		Select("bank_id, bank_name").
		Where("bank_id IN ?", bankIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.BankID] = row.BankName
	}
	return result, nil
}
