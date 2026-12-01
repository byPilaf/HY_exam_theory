package model

import "time"

// Paper 理论试卷模板表（支持固定卷与随机抽题卷）。
type Paper struct {
	PaperID         string     `gorm:"column:paper_id;primaryKey" json:"paper_id"`       // 试卷主键 UUID
	BankID          string     `gorm:"column:bank_id" json:"bank_id"`                    // 来源题库 ID
	PaperName       string     `gorm:"column:paper_name" json:"paper_name"`              // 试卷名称（未删除范围内唯一）
	PaperDetail     string     `gorm:"column:paper_detail" json:"paper_detail"`          // 试卷说明
	TotalScore      float64    `gorm:"column:total_score" json:"total_score"`            // 试卷满分分值
	GradeScale      int16      `gorm:"column:grade_scale" json:"grade_scale"`            // 评定制：4 四级制（优秀/良好/及格/不及格）/ 2 两级制（合格/不合格）
	ExcellentScore  float64    `gorm:"column:excellent_score" json:"excellent_score"`    // 优秀分数线（四级制有效）
	GoodScore       float64    `gorm:"column:good_score" json:"good_score"`              // 良好分数线（四级制有效）
	PassScore       float64    `gorm:"column:pass_score" json:"pass_score"`              // 及格/合格分数线
	DurationSeconds int        `gorm:"column:duration_seconds" json:"duration_seconds"`  // 答题时长（秒，0 表示不限时）
	PaperMode       int16      `gorm:"column:paper_mode" json:"paper_mode"`              // 组卷模式：1 固定试题 / 2 随机抽题
	CreateAt        time.Time  `gorm:"column:create_at" json:"create_at"`                // 创建时间
	UpdateAt        time.Time  `gorm:"column:update_at" json:"update_at"`                // 更新时间
	DeleteAt        *time.Time `gorm:"column:delete_at" json:"-"`                        // 软删除时间
}

func (Paper) TableName() string { return "exam_theory_paper" }

// PaperQuestion 固定试卷题目明细表。
type PaperQuestion struct {
	ID           string    `gorm:"column:id;primaryKey" json:"id"`                // 明细主键 UUID
	PaperID      string    `gorm:"column:paper_id" json:"paper_id"`               // 所属试卷 ID
	QuestionID   string    `gorm:"column:question_id" json:"question_id"`         // 试题 ID
	Score        float64   `gorm:"column:score" json:"score"`                     // 该题在本试卷中的分值
	QuestionSort int       `gorm:"column:question_sort" json:"question_sort"`     // 试卷内排序号（升序）
	CreateAt     time.Time `gorm:"column:create_at" json:"create_at"`             // 创建时间
}

func (PaperQuestion) TableName() string { return "exam_theory_paper_question" }

// PaperRule 随机试卷抽题规则表。
type PaperRule struct {
	RuleID        string    `gorm:"column:rule_id;primaryKey" json:"rule_id"`             // 规则主键 UUID
	PaperID       string    `gorm:"column:paper_id" json:"paper_id"`                      // 所属试卷 ID
	QuestionType  *int16    `gorm:"column:question_type" json:"question_type,omitempty"`  // 限定题型（为空表示不限题型）
	KnowledgeIDs  string    `gorm:"column:knowledge_ids" json:"-"`                        // 限定知识点 ID 列表 JSON（[]uuid，全零 UUID 表示未分类）
	DefaultScores string    `gorm:"column:default_scores" json:"-"`                       // 限定试题默认分值列表 JSON（[]float64）
	PickCount     int       `gorm:"column:pick_count" json:"pick_count"`                  // 本规则抽取题量
	ScoreEach     float64   `gorm:"column:score_each" json:"score_each"`                  // 本规则每题分值
	RuleSort      int       `gorm:"column:rule_sort" json:"rule_sort"`                    // 规则排序号（升序）
	CreateAt      time.Time `gorm:"column:create_at" json:"create_at"`                    // 创建时间
}

func (PaperRule) TableName() string { return "exam_theory_paper_rule" }
