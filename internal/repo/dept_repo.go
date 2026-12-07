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

// DeptRepo 部门/单位树数据访问层（操作 exam_theory_dept）。
type DeptRepo struct {
	BaseRepo
}

// NewDeptRepo 创建部门 Repository 实例。
func NewDeptRepo(base *gorm.DB) *DeptRepo {
	return &DeptRepo{BaseRepo: NewBaseRepo(base)}
}

// GetByID 按主键查询未软删部门。
func (r *DeptRepo) GetByID(ctx context.Context, deptID string) (*model.Dept, error) {
	var dept model.Dept
	if err := r.DB(ctx).Where("dept_id = ? AND delete_at IS NULL", deptID).First(&dept).Error; err != nil {
		return nil, err
	}
	return &dept, nil
}

// GetByIDForUpdate 在事务内锁定并查询未软删部门。
func (r *DeptRepo) GetByIDForUpdate(ctx context.Context, deptID string) (*model.Dept, error) {
	var dept model.Dept
	if err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("dept_id = ? AND delete_at IS NULL", deptID).
		First(&dept).Error; err != nil {
		return nil, err
	}
	return &dept, nil
}

// ListAll 查询全部未软删部门，按同级排序号升序、创建时间升序排列。
func (r *DeptRepo) ListAll(ctx context.Context) ([]model.Dept, error) {
	list := make([]model.Dept, 0)
	if err := r.DB(ctx).
		Where("delete_at IS NULL").
		Order("dept_sort ASC, create_at ASC, dept_id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// ListAllForUpdate 在事务内按 dept_id 升序锁定全部未软删部门，防止并发修改父子关系导致成环或死锁。
func (r *DeptRepo) ListAllForUpdate(ctx context.Context) ([]model.Dept, error) {
	list := make([]model.Dept, 0)
	if err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("delete_at IS NULL").
		Order("dept_id ASC").
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// ExistsByName 检查同一上级部门下是否已存在同名未软删部门（可排除指定 deptID）。
func (r *DeptRepo) ExistsByName(ctx context.Context, parentID, deptName, excludeDeptID string) (bool, error) {
	deptName = strings.TrimSpace(deptName)
	if deptName == "" {
		return false, nil
	}
	q := r.DB(ctx).Model(&model.Dept{}).
		Where("delete_at IS NULL AND parent_id = ? AND dept_name = ?", parentID, deptName)
	if excludeDeptID != "" {
		q = q.Where("dept_id <> ?", excludeDeptID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// CountChildren 统计指定部门下的未软删直接子部门数量。
func (r *DeptRepo) CountChildren(ctx context.Context, parentID string) (int64, error) {
	var count int64
	if err := r.DB(ctx).Model(&model.Dept{}).
		Where("delete_at IS NULL AND parent_id = ?", parentID).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// Create 新增部门记录，自动补全 UUID 与时间戳。
func (r *DeptRepo) Create(ctx context.Context, dept *model.Dept) error {
	now := time.Now()
	if dept.DeptID == "" {
		dept.DeptID = uuid.NewString()
	}
	if dept.CreateAt.IsZero() {
		dept.CreateAt = now
	}
	dept.UpdateAt = now
	return r.DB(ctx).Create(dept).Error
}

// Update 使用显式 Select 白名单更新部门信息（确保 parent_id="" 或 dept_sort=0 不会被忽略）。
func (r *DeptRepo) Update(ctx context.Context, dept *model.Dept) error {
	dept.UpdateAt = time.Now()
	return r.DB(ctx).
		Model(&model.Dept{}).
		Where("dept_id = ? AND delete_at IS NULL", dept.DeptID).
		Select("parent_id", "dept_name", "dept_sort", "update_at").
		Updates(dept).Error
}

// SoftDelete 软删除指定部门记录。
func (r *DeptRepo) SoftDelete(ctx context.Context, deptID string) error {
	now := time.Now()
	return r.DB(ctx).
		Model(&model.Dept{}).
		Where("dept_id = ? AND delete_at IS NULL", deptID).
		Updates(map[string]any{
			"delete_at": now,
			"update_at": now,
		}).Error
}
