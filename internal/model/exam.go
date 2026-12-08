package model

import "time"

const (
	AccessModeWhitelist = "whitelist" // 仅名单内考生可考
	AccessModeOpen      = "open"      // 预留：扫码登录后自动加入开考

	RevealModeNever     = "never"     // 不展示
	RevealModeImmediate = "immediate" // 交卷后立即展示
	RevealModeAfterEnd  = "after_end" // 考核结束/关闭后展示

	AttemptStatusRunning   int16 = 1 // 答题中
	AttemptStatusSubmitted int16 = 2 // 已交卷
	AttemptStatusVoided    int16 = 3 // 已作废

	SubmitTypeSelf    int16 = 1 // 学员主动交卷
	SubmitTypeTimeout int16 = 2 // 超时自动交卷
	SubmitTypeCollect int16 = 3 // 监考统一收卷
)

// Exam 独立考核场次表（直接绑定一张试卷并提供二维码入口短码）。
type Exam struct {
	ExamID         string     `gorm:"column:exam_id;primaryKey" json:"exam_id"`                // 考核场次主键 UUID
	Title          string     `gorm:"column:title" json:"title"`                               // 考核名称
	Description    string     `gorm:"column:description" json:"description"`                   // 考核说明/考场须知
	PaperID        string     `gorm:"column:paper_id" json:"paper_id"`                         // 绑定的源试卷 ID
	PaperSnapshot  string     `gorm:"column:paper_snapshot" json:"-"`                          // 冻结的试卷与题目快照 JSON（theory.Paper）
	EntryCode      string     `gorm:"column:entry_code" json:"entry_code"`                     // 扫码入口唯一短码（支持刷新作废旧二维码）
	AccessMode     string     `gorm:"column:access_mode" json:"access_mode"`                   // 准入模式：whitelist 仅名单内 / open 扫码即考
	ShowJudgeMode  string     `gorm:"column:show_judge_mode" json:"show_judge_mode"`           // 交卷后逐题对错与得分展示策略：never / immediate / after_end
	ShowAnswerMode string     `gorm:"column:show_answer_mode" json:"show_answer_mode"`         // 交卷后标准答案与解析展示策略：never / immediate / after_end
	StartAt        *time.Time `gorm:"column:start_at" json:"start_at,omitempty"`               // 考核开始时间（为空表示不限开始时间）
	EndAt          *time.Time `gorm:"column:end_at" json:"end_at,omitempty"`                   // 考核截止时间（为空表示不限截止时间）
	IsOpen         bool       `gorm:"column:is_open" json:"is_open"`                           // 是否开放答题（考务手动总开关）
	AutoOpenDone   bool       `gorm:"column:auto_open_done" json:"-"`                          // 是否已完成到点自动开放（防止手动关闭后被重复打开）
	ExternalExamID string     `gorm:"column:external_exam_id" json:"external_exam_id,omitempty"` // 外部宿主考核 ID（组件模式预留）
	CallbackURL    string     `gorm:"column:callback_url" json:"callback_url,omitempty"`       // 成绩回调 Webhook 地址（组件模式预留）
	CreateAt       time.Time  `gorm:"column:create_at" json:"create_at"`                       // 创建时间
	UpdateAt       time.Time  `gorm:"column:update_at" json:"update_at"`                       // 更新时间
	DeleteAt       *time.Time `gorm:"column:delete_at" json:"-"`                               // 软删除时间
}

func (Exam) TableName() string { return "exam_theory_exam" }

// ExamParticipant 场次考生名单快照表（独立保存姓名/考号/单位，避免历史成绩随人员变更失真）。
type ExamParticipant struct {
	ParticipantID  string    `gorm:"column:participant_id;primaryKey" json:"participant_id"`     // 参试记录主键 UUID
	ExamID         string    `gorm:"column:exam_id" json:"exam_id"`                              // 所属考核场次 ID
	UserID         string    `gorm:"column:user_id" json:"user_id"`                              // 关联本系统人员 ID（可扫码首次登录时补绑）
	IdentityNo     string    `gorm:"column:identity_no" json:"identity_no"`                      // 考生证件号/工号（扫码登录后的核心匹配键）
	UserName       string    `gorm:"column:user_name" json:"user_name"`                          // 考生姓名快照
	UserCode       string    `gorm:"column:user_code" json:"user_code"`                          // 考生编号/考号快照
	DeptName       string    `gorm:"column:dept_name" json:"dept_name"`                          // 考生所属部门/单位快照
	ExternalUserID string    `gorm:"column:external_user_id" json:"external_user_id,omitempty"`  // 外部宿主考生记录 ID（组件模式预留）
	CreateAt       time.Time `gorm:"column:create_at" json:"create_at"`                          // 加入名单时间
	UpdateAt       time.Time `gorm:"column:update_at" json:"update_at"`                          // 更新时间
}

func (ExamParticipant) TableName() string { return "exam_theory_exam_participant" }

// Attempt 正式考试答卷主表。
type Attempt struct {
	AttemptID     string     `gorm:"column:attempt_id;primaryKey" json:"attempt_id"`       // 答卷主键 UUID
	ExamID        string     `gorm:"column:exam_id" json:"exam_id"`                        // 所属考核场次 ID
	ParticipantID string     `gorm:"column:participant_id" json:"participant_id"`          // 对应参试名单记录 ID
	UserID        string     `gorm:"column:user_id" json:"user_id"`                        // 答题人员 ID
	Status        int16      `gorm:"column:status" json:"status"`                          // 答卷状态：1 进行中 / 2 已交卷 / 3 已作废
	PaperSnapshot string     `gorm:"column:paper_snapshot" json:"-"`                       // 开考时冻结的试卷配置快照 JSON
	TotalScore    float64    `gorm:"column:total_score" json:"total_score"`                // 本卷满分
	QuestionCount int        `gorm:"column:question_count" json:"question_count"`          // 本卷题目总数
	StartAt       time.Time  `gorm:"column:start_at" json:"start_at"`                      // 开考时间
	DeadlineAt    *time.Time `gorm:"column:deadline_at" json:"deadline_at,omitempty"`      // 截止交卷时间（为空表示不限时）
	SubmitAt      *time.Time `gorm:"column:submit_at" json:"submit_at,omitempty"`          // 实际交卷时间
	SubmitType    int16      `gorm:"column:submit_type" json:"submit_type"`                // 交卷方式：0 未交卷 / 1 学员交卷 / 2 超时自动交卷 / 3 监考收卷
	Score         *float64   `gorm:"column:score" json:"score,omitempty"`                  // 最终得分（交卷后写入）
	LevelCode     string     `gorm:"column:level_code" json:"level_code"`                  // 评定等级代码（excellent/good/pass/fail/qualified/unqualified）
	VoidReason    string     `gorm:"column:void_reason" json:"void_reason"`                // 作废原因
	VoidUser      string     `gorm:"column:void_user" json:"void_user"`                    // 作废操作人姓名
	VoidAt        *time.Time `gorm:"column:void_at" json:"void_at,omitempty"`              // 作废时间
	CreateAt      time.Time  `gorm:"column:create_at" json:"create_at"`                    // 创建时间
	UpdateAt      time.Time  `gorm:"column:update_at" json:"update_at"`                    // 更新时间
}

func (Attempt) TableName() string { return "exam_theory_attempt" }

// AttemptQuestion 正式答卷题目快照与作答明细表。
type AttemptQuestion struct {
	ID              string     `gorm:"column:id;primaryKey" json:"id"`                       // 答卷题目主键 UUID
	AttemptID       string     `gorm:"column:attempt_id" json:"attempt_id"`                  // 所属答卷 ID
	QuestionID      string     `gorm:"column:question_id" json:"question_id"`                // 来源试题 ID
	QuestionSort    int        `gorm:"column:question_sort" json:"question_sort"`            // 答卷内题号顺序（升序）
	QuestionType    int16      `gorm:"column:question_type" json:"question_type"`            // 题型：1 判断 / 2 单选 / 3 多选 / 4 填空
	KnowledgeName   string     `gorm:"column:knowledge_name" json:"knowledge_name"`          // 知识点名称快照
	Stem            string     `gorm:"column:stem" json:"stem"`                              // 题干快照
	ImageFileID     *string    `gorm:"column:image_file_id" json:"image_file_id,omitempty"`  // 题图文件 ID 快照
	ImagePath       string     `gorm:"column:image_path" json:"image_path"`                  // 题图访问路径快照
	QuestionOptions string     `gorm:"column:question_options" json:"-"`                     // 选项快照 JSON
	QuestionAnswer  string     `gorm:"column:question_answer" json:"-"`                      // 标准答案快照 JSON
	Analysis        string     `gorm:"column:analysis" json:"analysis"`                      // 解析快照
	Score           float64    `gorm:"column:score" json:"score"`                            // 本题满分
	UserAnswer      *string    `gorm:"column:user_answer" json:"-"`                          // 考生作答 JSON（为空表示未作答）
	AnswerAt        *time.Time `gorm:"column:answer_at" json:"answer_at,omitempty"`          // 最后作答时间
	IsCorrect       *bool      `gorm:"column:is_correct" json:"is_correct,omitempty"`        // 是否答对（交卷判分后写入）
	GotScore        *float64   `gorm:"column:got_score" json:"got_score,omitempty"`          // 本题实得分（交卷判分后写入）
}

func (AttemptQuestion) TableName() string { return "exam_theory_attempt_question" }
