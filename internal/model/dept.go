package model

import "time"

// Dept 精简版部门/单位树表（支持多级父子关系与同级排序）。
type Dept struct {
	DeptID   string     `gorm:"column:dept_id;primaryKey" json:"dept_id"` // 部门主键 UUID
	ParentID string     `gorm:"column:parent_id" json:"parent_id"`        // 上级部门 ID（空串表示顶级部门）
	DeptName string     `gorm:"column:dept_name" json:"dept_name"`        // 部门名称（同级唯一）
	DeptSort int        `gorm:"column:dept_sort" json:"dept_sort"`        // 同级排序号（升序）
	CreateAt time.Time  `gorm:"column:create_at" json:"create_at"`        // 创建时间
	UpdateAt time.Time  `gorm:"column:update_at" json:"update_at"`        // 更新时间
	DeleteAt *time.Time `gorm:"column:delete_at" json:"-"`                // 软删除时间
}

func (Dept) TableName() string { return "exam_theory_dept" }
