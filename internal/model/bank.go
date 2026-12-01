package model

import "time"

// Bank 理论题库表。
type Bank struct {
	BankID     string     `gorm:"column:bank_id;primaryKey" json:"bank_id"` // 题库主键 UUID
	BankName   string     `gorm:"column:bank_name" json:"bank_name"`        // 题库名称（未删除范围内唯一）
	BankDetail string     `gorm:"column:bank_detail" json:"bank_detail"`    // 题库说明
	CreateAt   time.Time  `gorm:"column:create_at" json:"create_at"`        // 创建时间
	UpdateAt   time.Time  `gorm:"column:update_at" json:"update_at"`        // 更新时间
	DeleteAt   *time.Time `gorm:"column:delete_at" json:"-"`                // 软删除时间
}

func (Bank) TableName() string { return "exam_theory_bank" }

// Knowledge 题库知识点分类表。
type Knowledge struct {
	KnowledgeID   string     `gorm:"column:knowledge_id;primaryKey" json:"knowledge_id"` // 知识点主键 UUID
	BankID        string     `gorm:"column:bank_id" json:"bank_id"`                      // 所属题库 ID
	KnowledgeName string     `gorm:"column:knowledge_name" json:"knowledge_name"`        // 知识点名称（同题库内唯一）
	KnowledgeSort int        `gorm:"column:knowledge_sort" json:"knowledge_sort"`        // 排序号（升序排列）
	CreateAt      time.Time  `gorm:"column:create_at" json:"create_at"`                  // 创建时间
	UpdateAt      time.Time  `gorm:"column:update_at" json:"update_at"`                  // 更新时间
	DeleteAt      *time.Time `gorm:"column:delete_at" json:"-"`                          // 软删除时间
}

func (Knowledge) TableName() string { return "exam_theory_knowledge" }

// Question 理论试题表。
type Question struct {
	QuestionID      string     `gorm:"column:question_id;primaryKey" json:"question_id"`     // 试题主键 UUID
	BankID          string     `gorm:"column:bank_id" json:"bank_id"`                        // 所属题库 ID
	QuestionType    int16      `gorm:"column:question_type" json:"question_type"`            // 题型：1 判断题 / 2 单选题 / 3 多选题 / 4 填空题
	KnowledgeID     *string    `gorm:"column:knowledge_id" json:"knowledge_id,omitempty"`    // 所属知识点 ID（为空表示未分类）
	DefaultScore    float64    `gorm:"column:default_score" json:"default_score"`            // 试题默认分值（最多两位小数）
	Stem            string     `gorm:"column:stem" json:"stem"`                              // 题干内容（填空题用 {1}、{2} 标出空位）
	ImageFileID     *string    `gorm:"column:image_file_id" json:"image_file_id,omitempty"`  // 题干配图文件 ID（关联 exam_theory_file.file_id）
	QuestionOptions string     `gorm:"column:question_options" json:"-"`                     // 选项列表 JSON 文本（[]theory.Option）
	QuestionAnswer  string     `gorm:"column:question_answer" json:"-"`                      // 标准答案 JSON 文本（theory.Answer）
	Analysis        string     `gorm:"column:analysis" json:"analysis"`                      // 题目解析说明
	CreateAt        time.Time  `gorm:"column:create_at" json:"create_at"`                    // 创建时间
	UpdateAt        time.Time  `gorm:"column:update_at" json:"update_at"`                    // 更新时间
	DeleteAt        *time.Time `gorm:"column:delete_at" json:"-"`                            // 软删除时间
}

func (Question) TableName() string { return "exam_theory_question" }
