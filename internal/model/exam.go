package model

import "time"

const (
	AccessModeWhitelist = "whitelist" // 仅名单内考生可考
	AccessModeOpen      = "open"      // 预留：扫码登录后自动加入开考

	AttemptStatusRunning   int16 = 1 // 答题中
	AttemptStatusSubmitted int16 = 2 // 已交卷
	AttemptStatusVoided    int16 = 3 // 已作废

	SubmitTypeSelf    int16 = 1 // 学员主动交卷
	SubmitTypeTimeout int16 = 2 // 超时自动交卷
	SubmitTypeCollect int16 = 3 // 监考统一收卷
)

// Exam 独立考核场次（直绑试卷 + 二维码入口短码）。
type Exam struct {
	ExamID         string     `gorm:"column:exam_id;primaryKey" json:"exam_id"`
	Title          string     `gorm:"column:title" json:"title"`
	Description    string     `gorm:"column:description" json:"description"`
	PaperID        string     `gorm:"column:paper_id" json:"paper_id"`
	PaperSnapshot  string     `gorm:"column:paper_snapshot" json:"-"`
	EntryCode      string     `gorm:"column:entry_code" json:"entry_code"`
	AccessMode     string     `gorm:"column:access_mode" json:"access_mode"`
	StartAt        *time.Time `gorm:"column:start_at" json:"start_at,omitempty"`
	EndAt          *time.Time `gorm:"column:end_at" json:"end_at,omitempty"`
	IsOpen         bool       `gorm:"column:is_open" json:"is_open"`
	ExternalExamID string     `gorm:"column:external_exam_id" json:"external_exam_id,omitempty"`
	CallbackURL    string     `gorm:"column:callback_url" json:"callback_url,omitempty"`
	CreateAt       time.Time  `gorm:"column:create_at" json:"create_at"`
	UpdateAt       time.Time  `gorm:"column:update_at" json:"update_at"`
	DeleteAt       *time.Time `gorm:"column:delete_at" json:"-"`
}

func (Exam) TableName() string { return "exam_theory_exam" }

// ExamParticipant 场次考生名单快照。
type ExamParticipant struct {
	ParticipantID  string    `gorm:"column:participant_id;primaryKey" json:"participant_id"`
	ExamID         string    `gorm:"column:exam_id" json:"exam_id"`
	UserID         string    `gorm:"column:user_id" json:"user_id"`
	IdentityNo     string    `gorm:"column:identity_no" json:"identity_no"`
	UserName       string    `gorm:"column:user_name" json:"user_name"`
	UserCode       string    `gorm:"column:user_code" json:"user_code"`
	DeptName       string    `gorm:"column:dept_name" json:"dept_name"`
	ExternalUserID string    `gorm:"column:external_user_id" json:"external_user_id,omitempty"`
	CreateAt       time.Time `gorm:"column:create_at" json:"create_at"`
	UpdateAt       time.Time `gorm:"column:update_at" json:"update_at"`
}

func (ExamParticipant) TableName() string { return "exam_theory_exam_participant" }

// Attempt 正式考试答卷。
type Attempt struct {
	AttemptID     string     `gorm:"column:attempt_id;primaryKey" json:"attempt_id"`
	ExamID        string     `gorm:"column:exam_id" json:"exam_id"`
	ParticipantID string     `gorm:"column:participant_id" json:"participant_id"`
	UserID        string     `gorm:"column:user_id" json:"user_id"`
	Status        int16      `gorm:"column:status" json:"status"`
	PaperSnapshot string     `gorm:"column:paper_snapshot" json:"-"`
	TotalScore    float64    `gorm:"column:total_score" json:"total_score"`
	QuestionCount int        `gorm:"column:question_count" json:"question_count"`
	StartAt       time.Time  `gorm:"column:start_at" json:"start_at"`
	DeadlineAt    *time.Time `gorm:"column:deadline_at" json:"deadline_at,omitempty"`
	SubmitAt      *time.Time `gorm:"column:submit_at" json:"submit_at,omitempty"`
	SubmitType    int16      `gorm:"column:submit_type" json:"submit_type"`
	Score         *float64   `gorm:"column:score" json:"score,omitempty"`
	LevelCode     string     `gorm:"column:level_code" json:"level_code"`
	VoidReason    string     `gorm:"column:void_reason" json:"void_reason"`
	VoidUser      string     `gorm:"column:void_user" json:"void_user"`
	VoidAt        *time.Time `gorm:"column:void_at" json:"void_at,omitempty"`
	CreateAt      time.Time  `gorm:"column:create_at" json:"create_at"`
	UpdateAt      time.Time  `gorm:"column:update_at" json:"update_at"`
}

func (Attempt) TableName() string { return "exam_theory_attempt" }

// AttemptQuestion 正式答卷题目快照与作答明细。
type AttemptQuestion struct {
	ID              string     `gorm:"column:id;primaryKey" json:"id"`
	AttemptID       string     `gorm:"column:attempt_id" json:"attempt_id"`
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
	AnswerAt        *time.Time `gorm:"column:answer_at" json:"answer_at,omitempty"`
	IsCorrect       *bool      `gorm:"column:is_correct" json:"is_correct,omitempty"`
	GotScore        *float64   `gorm:"column:got_score" json:"got_score,omitempty"`
}

func (AttemptQuestion) TableName() string { return "exam_theory_attempt_question" }
