package model

import "time"

const (
	PracticeTypeBank int16 = 1 // 题库练习（逐题提交即显示答案与解析）
	PracticeTypeMock int16 = 2 // 模拟练习（交卷后统一判分与显示解析）

	PracticeStatusRunning  int16 = 1 // 练习进行中
	PracticeStatusFinished int16 = 2 // 练习已结束
)

// Practice 理论练习主表（按人员独立保存，不计入正式考核）。
type Practice struct {
	PracticeID      string     `gorm:"column:practice_id;primaryKey" json:"practice_id"`     // 练习主键 UUID
	UserID          string     `gorm:"column:user_id" json:"user_id"`                        // 练习人员 ID
	PracticeType    int16      `gorm:"column:practice_type" json:"practice_type"`            // 练习类型：1 题库练习 / 2 模拟练习
	Status          int16      `gorm:"column:status" json:"status"`                          // 练习状态：1 进行中 / 2 已结束
	BankID          string     `gorm:"column:bank_id" json:"bank_id"`                        // 来源题库 ID
	BankName        string     `gorm:"column:bank_name" json:"bank_name"`                    // 来源题库名称快照
	PaperID         *string    `gorm:"column:paper_id" json:"paper_id,omitempty"`            // 来源试卷 ID（模拟练习有效）
	PaperName       string     `gorm:"column:paper_name" json:"paper_name"`                  // 来源试卷名称快照
	GradeScale      int16      `gorm:"column:grade_scale" json:"grade_scale"`                // 评定制（模拟练习有效）：4 四级制 / 2 两级制
	PassScore       float64    `gorm:"column:pass_score" json:"pass_score"`                  // 及格/合格分数线
	GoodScore       float64    `gorm:"column:good_score" json:"good_score"`                  // 良好分数线
	ExcellentScore  float64    `gorm:"column:excellent_score" json:"excellent_score"`        // 优秀分数线
	TotalScore      float64    `gorm:"column:total_score" json:"total_score"`                // 本次练习满分
	DurationSeconds int        `gorm:"column:duration_seconds" json:"duration_seconds"`      // 练习限时（秒，0 表示不限时）
	QuestionCount   int        `gorm:"column:question_count" json:"question_count"`          // 实际抽取题目总数
	AnsweredCount   int        `gorm:"column:answered_count" json:"answered_count"`          // 已作答题数
	CorrectCount    int        `gorm:"column:correct_count" json:"correct_count"`            // 答对题数
	RequestedCount  int        `gorm:"column:requested_count" json:"requested_count"`        // 用户请求抽题数（题库练习有效）
	Score           *float64   `gorm:"column:score" json:"score,omitempty"`                  // 模拟练习最终得分
	LevelCode       string     `gorm:"column:level_code" json:"level_code"`                  // 模拟练习评定等级代码
	Config          string     `gorm:"column:config" json:"-"`                               // 练习筛选条件配置 JSON
	StartAt         time.Time  `gorm:"column:start_at" json:"start_at"`                      // 开始时间
	DeadlineAt      *time.Time `gorm:"column:deadline_at" json:"deadline_at,omitempty"`      // 截止时间（为空表示不限时）
	FinishAt        *time.Time `gorm:"column:finish_at" json:"finish_at,omitempty"`          // 结束时间
	CreateAt        time.Time  `gorm:"column:create_at" json:"create_at"`                    // 创建时间
	UpdateAt        time.Time  `gorm:"column:update_at" json:"update_at"`                    // 更新时间
	DeleteAt        *time.Time `gorm:"column:delete_at" json:"-"`                            // 软删除时间
}

func (Practice) TableName() string { return "exam_theory_practice" }

// PracticeQuestion 理论练习题目快照与作答明细表。
type PracticeQuestion struct {
	ID              string     `gorm:"column:id;primaryKey" json:"id"`                       // 练习题目主键 UUID
	PracticeID      string     `gorm:"column:practice_id" json:"practice_id"`                // 所属练习 ID
	QuestionID      string     `gorm:"column:question_id" json:"question_id"`                // 来源试题 ID
	QuestionSort    int        `gorm:"column:question_sort" json:"question_sort"`            // 题号顺序（升序）
	QuestionType    int16      `gorm:"column:question_type" json:"question_type"`            // 题型：1 判断 / 2 单选 / 3 多选 / 4 填空
	KnowledgeName   string     `gorm:"column:knowledge_name" json:"knowledge_name"`          // 知识点名称快照
	Stem            string     `gorm:"column:stem" json:"stem"`                              // 题干快照
	ImageFileID     *string    `gorm:"column:image_file_id" json:"image_file_id,omitempty"`  // 题图文件 ID 快照
	ImagePath       string     `gorm:"column:image_path" json:"image_path"`                  // 题图访问路径快照
	QuestionOptions string     `gorm:"column:question_options" json:"-"`                     // 选项快照 JSON
	QuestionAnswer  string     `gorm:"column:question_answer" json:"-"`                      // 标准答案快照 JSON
	Analysis        string     `gorm:"column:analysis" json:"analysis"`                      // 题目解析快照
	Score           float64    `gorm:"column:score" json:"score"`                            // 本题分值
	UserAnswer      *string    `gorm:"column:user_answer" json:"-"`                          // 用户作答 JSON
	Answered        bool       `gorm:"column:answered" json:"answered"`                      // 是否已作答
	IsCorrect       *bool      `gorm:"column:is_correct" json:"is_correct,omitempty"`        // 是否答对
	GotScore        *float64   `gorm:"column:got_score" json:"got_score,omitempty"`          // 本题实得分
	AnswerAt        *time.Time `gorm:"column:answer_at" json:"answer_at,omitempty"`          // 最后作答时间
}

func (PracticeQuestion) TableName() string { return "exam_theory_practice_question" }
