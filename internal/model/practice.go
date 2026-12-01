package model

import "time"

const (
	PracticeTypeBank int16 = 1 // 题库练习
	PracticeTypeMock int16 = 2 // 模拟练习

	PracticeStatusRunning  int16 = 1 // 进行中
	PracticeStatusFinished int16 = 2 // 已结束
)

type Practice struct {
	PracticeID      string     `gorm:"column:practice_id;primaryKey" json:"practice_id"`
	UserID          string     `gorm:"column:user_id" json:"user_id"`
	PracticeType    int16      `gorm:"column:practice_type" json:"practice_type"`
	Status          int16      `gorm:"column:status" json:"status"`
	BankID          string     `gorm:"column:bank_id" json:"bank_id"`
	BankName        string     `gorm:"column:bank_name" json:"bank_name"`
	PaperID         *string    `gorm:"column:paper_id" json:"paper_id,omitempty"`
	PaperName       string     `gorm:"column:paper_name" json:"paper_name"`
	GradeScale      int16      `gorm:"column:grade_scale" json:"grade_scale"`
	PassScore       float64    `gorm:"column:pass_score" json:"pass_score"`
	GoodScore       float64    `gorm:"column:good_score" json:"good_score"`
	ExcellentScore  float64    `gorm:"column:excellent_score" json:"excellent_score"`
	TotalScore      float64    `gorm:"column:total_score" json:"total_score"`
	DurationSeconds int        `gorm:"column:duration_seconds" json:"duration_seconds"`
	QuestionCount   int        `gorm:"column:question_count" json:"question_count"`
	AnsweredCount   int        `gorm:"column:answered_count" json:"answered_count"`
	CorrectCount    int        `gorm:"column:correct_count" json:"correct_count"`
	RequestedCount  int        `gorm:"column:requested_count" json:"requested_count"`
	Score           *float64   `gorm:"column:score" json:"score,omitempty"`
	LevelCode       string     `gorm:"column:level_code" json:"level_code"`
	Config          string     `gorm:"column:config" json:"-"`
	StartAt         time.Time  `gorm:"column:start_at" json:"start_at"`
	DeadlineAt      *time.Time `gorm:"column:deadline_at" json:"deadline_at,omitempty"`
	FinishAt        *time.Time `gorm:"column:finish_at" json:"finish_at,omitempty"`
	CreateAt        time.Time  `gorm:"column:create_at" json:"create_at"`
	UpdateAt        time.Time  `gorm:"column:update_at" json:"update_at"`
	DeleteAt        *time.Time `gorm:"column:delete_at" json:"-"`
}

func (Practice) TableName() string { return "exam_theory_practice" }

type PracticeQuestion struct {
	ID              string     `gorm:"column:id;primaryKey" json:"id"`
	PracticeID      string     `gorm:"column:practice_id" json:"practice_id"`
	QuestionID      string     `gorm:"column:question_id" json:"question_id"`
	QuestionSort    int        `gorm:"column:question_sort" json:"question_sort"`
	QuestionType    int16      `gorm:"column:question_type" json:"question_type"`
	KnowledgeName   string     `gorm:"column:knowledge_name" json:"knowledge_name"`
	Stem            string     `gorm:"column:stem" json:"stem"`
	ImageFileID     *string    `gorm:"column:image_file_id" json:"image_file_id,omitempty"`
	ImagePath       string     `gorm:"column:image_path" json:"image_path"`
	QuestionOptions string     `gorm:"column:question_options" json:"-"`
	QuestionAnswer  string     `gorm:"column:question_answer" json:"-"`
	Analysis        string     `gorm:"column:analysis" json:"analysis"`
	Score           float64    `gorm:"column:score" json:"score"`
	UserAnswer      *string    `gorm:"column:user_answer" json:"-"`
	Answered        bool       `gorm:"column:answered" json:"answered"`
	IsCorrect       *bool      `gorm:"column:is_correct" json:"is_correct,omitempty"`
	GotScore        *float64   `gorm:"column:got_score" json:"got_score,omitempty"`
	AnswerAt        *time.Time `gorm:"column:answer_at" json:"answer_at,omitempty"`
}

func (PracticeQuestion) TableName() string { return "exam_theory_practice_question" }
