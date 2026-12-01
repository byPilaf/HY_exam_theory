package model

import "time"

type Paper struct {
	PaperID         string     `gorm:"column:paper_id;primaryKey" json:"paper_id"`
	BankID          string     `gorm:"column:bank_id" json:"bank_id"`
	PaperName       string     `gorm:"column:paper_name" json:"paper_name"`
	PaperDetail     string     `gorm:"column:paper_detail" json:"paper_detail"`
	TotalScore      float64    `gorm:"column:total_score" json:"total_score"`
	GradeScale      int16      `gorm:"column:grade_scale" json:"grade_scale"`
	ExcellentScore  float64    `gorm:"column:excellent_score" json:"excellent_score"`
	GoodScore       float64    `gorm:"column:good_score" json:"good_score"`
	PassScore       float64    `gorm:"column:pass_score" json:"pass_score"`
	DurationSeconds int        `gorm:"column:duration_seconds" json:"duration_seconds"`
	PaperMode       int16      `gorm:"column:paper_mode" json:"paper_mode"`
	CreateAt        time.Time  `gorm:"column:create_at" json:"create_at"`
	UpdateAt        time.Time  `gorm:"column:update_at" json:"update_at"`
	DeleteAt        *time.Time `gorm:"column:delete_at" json:"-"`
}

func (Paper) TableName() string { return "exam_theory_paper" }

type PaperQuestion struct {
	ID           string    `gorm:"column:id;primaryKey" json:"id"`
	PaperID      string    `gorm:"column:paper_id" json:"paper_id"`
	QuestionID   string    `gorm:"column:question_id" json:"question_id"`
	Score        float64   `gorm:"column:score" json:"score"`
	QuestionSort int       `gorm:"column:question_sort" json:"question_sort"`
	CreateAt     time.Time `gorm:"column:create_at" json:"create_at"`
}

func (PaperQuestion) TableName() string { return "exam_theory_paper_question" }

type PaperRule struct {
	RuleID        string    `gorm:"column:rule_id;primaryKey" json:"rule_id"`
	PaperID       string    `gorm:"column:paper_id" json:"paper_id"`
	QuestionType  *int16    `gorm:"column:question_type" json:"question_type,omitempty"`
	KnowledgeIDs  string    `gorm:"column:knowledge_ids" json:"-"`
	DefaultScores string    `gorm:"column:default_scores" json:"-"`
	PickCount     int       `gorm:"column:pick_count" json:"pick_count"`
	ScoreEach     float64   `gorm:"column:score_each" json:"score_each"`
	RuleSort      int       `gorm:"column:rule_sort" json:"rule_sort"`
	CreateAt      time.Time `gorm:"column:create_at" json:"create_at"`
}

func (PaperRule) TableName() string { return "exam_theory_paper_rule" }
