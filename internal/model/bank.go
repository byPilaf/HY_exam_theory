package model

import "time"

type Bank struct {
	BankID     string     `gorm:"column:bank_id;primaryKey" json:"bank_id"`
	BankName   string     `gorm:"column:bank_name" json:"bank_name"`
	BankDetail string     `gorm:"column:bank_detail" json:"bank_detail"`
	CreateAt   time.Time  `gorm:"column:create_at" json:"create_at"`
	UpdateAt   time.Time  `gorm:"column:update_at" json:"update_at"`
	DeleteAt   *time.Time `gorm:"column:delete_at" json:"-"`
}

func (Bank) TableName() string { return "exam_theory_bank" }

type Knowledge struct {
	KnowledgeID   string     `gorm:"column:knowledge_id;primaryKey" json:"knowledge_id"`
	BankID        string     `gorm:"column:bank_id" json:"bank_id"`
	KnowledgeName string     `gorm:"column:knowledge_name" json:"knowledge_name"`
	KnowledgeSort int        `gorm:"column:knowledge_sort" json:"knowledge_sort"`
	CreateAt      time.Time  `gorm:"column:create_at" json:"create_at"`
	UpdateAt      time.Time  `gorm:"column:update_at" json:"update_at"`
	DeleteAt      *time.Time `gorm:"column:delete_at" json:"-"`
}

func (Knowledge) TableName() string { return "exam_theory_knowledge" }

type Question struct {
	QuestionID      string     `gorm:"column:question_id;primaryKey" json:"question_id"`
	BankID          string     `gorm:"column:bank_id" json:"bank_id"`
	QuestionType    int16      `gorm:"column:question_type" json:"question_type"`
	KnowledgeID     *string    `gorm:"column:knowledge_id" json:"knowledge_id,omitempty"`
	DefaultScore    float64    `gorm:"column:default_score" json:"default_score"`
	Stem            string     `gorm:"column:stem" json:"stem"`
	ImageFileID     *string    `gorm:"column:image_file_id" json:"image_file_id,omitempty"`
	QuestionOptions string     `gorm:"column:question_options" json:"-"`
	QuestionAnswer  string     `gorm:"column:question_answer" json:"-"`
	Analysis        string     `gorm:"column:analysis" json:"analysis"`
	CreateAt        time.Time  `gorm:"column:create_at" json:"create_at"`
	UpdateAt        time.Time  `gorm:"column:update_at" json:"update_at"`
	DeleteAt        *time.Time `gorm:"column:delete_at" json:"-"`
}

func (Question) TableName() string { return "exam_theory_question" }
