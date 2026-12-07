package theory

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// 评定制
const (
	ScaleFour = 4 // 四级制：优秀/良好/及格/不及格
	ScaleTwo  = 2 // 两级制：合格/不合格
)

// 组卷方式
const (
	ModeFixed  = 1 // 固定试题
	ModeRandom = 2 // 随机试题
)

// MaxDurationSeconds 答题时间上限 24 小时；0 表示不限制。
const MaxDurationSeconds = 24 * 3600

// PaperQuestion 固定卷中的一道题及其分值。
type PaperQuestion struct {
	QuestionID uuid.UUID `json:"question_id"`
	Score      float64   `json:"score"`
	Sort       int       `json:"sort"`
}

// Rule 随机卷的一条抽题规则。KnowledgeIDs 中的全零 UUID 表示“未分类”。
type Rule struct {
	QuestionType  *int        `json:"question_type"`
	KnowledgeIDs  []uuid.UUID `json:"knowledge_ids"`
	DefaultScores []float64   `json:"default_scores"`
	PickCount     int         `json:"pick_count"`
	ScoreEach     float64     `json:"score_each"`
	Sort          int         `json:"sort"`
}

// FrozenQuestion 考核内冻结的题目内容。创建或同步考核时写入，之后修改题库不影响本场考核。
type FrozenQuestion struct {
	QuestionID    uuid.UUID  `json:"question_id"`
	Type          int        `json:"question_type"`
	KnowledgeID   *uuid.UUID `json:"knowledge_id,omitempty"`
	KnowledgeName string     `json:"knowledge_name"`
	DefaultScore  float64    `json:"default_score"`
	Stem          string     `json:"stem"`
	ImageFileID   *uuid.UUID `json:"image_file_id,omitempty"`
	ImagePath     string     `json:"image_path"`
	Options       []Option   `json:"options"`
	Answer        Answer     `json:"answer"`
	Analysis      string     `json:"analysis"`
}

// Paper 试卷定义，也是考核内保存的试卷结构副本。
type Paper struct {
	PaperID         uuid.UUID        `json:"paper_id"`
	Name            string           `json:"paper_name"`
	Detail          string           `json:"paper_detail"`
	BankID          uuid.UUID        `json:"bank_id"`
	TotalScore      float64          `json:"total_score"`
	GradeScale      int              `json:"grade_scale"`
	ExcellentScore  float64          `json:"excellent_score"`
	GoodScore       float64          `json:"good_score"`
	PassScore       float64          `json:"pass_score"`
	DurationSeconds int              `json:"duration_seconds"`
	Mode            int              `json:"paper_mode"`
	Questions       []PaperQuestion  `json:"questions"`
	Rules           []Rule           `json:"rules"`
	FrozenQuestions []FrozenQuestion `json:"frozen_questions,omitempty"`
}

// QuestionCount 返回试卷题量。
func (p Paper) QuestionCount() int {
	if p.Mode == ModeFixed {
		return len(p.Questions)
	}
	total := 0
	for _, rule := range p.Rules {
		total += rule.PickCount
	}
	return total
}

// ValidatePaper 校验试卷本身的结构；题目是否存在、题量是否够抽由调用方结合题库校验。
func ValidatePaper(p Paper) error {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return fmt.Errorf("请输入试卷名称")
	}
	if utf8.RuneCountInString(name) > 50 {
		return fmt.Errorf("试卷名称不能超过 50 字")
	}
	if p.BankID == uuid.Nil {
		return fmt.Errorf("请选择题库")
	}
	if !ValidScore(p.TotalScore) {
		return fmt.Errorf("试卷分值需大于 0 且最多两位小数")
	}
	total := Cents(p.TotalScore)
	switch p.GradeScale {
	case ScaleFour:
		if !ValidScore(p.PassScore) || !ValidScore(p.GoodScore) || !ValidScore(p.ExcellentScore) {
			return fmt.Errorf("四级制需填写优秀、良好、及格分数线")
		}
		if !(Cents(p.PassScore) <= Cents(p.GoodScore) && Cents(p.GoodScore) <= Cents(p.ExcellentScore) && Cents(p.ExcellentScore) <= total) {
			return fmt.Errorf("分数线需满足 及格 ≤ 良好 ≤ 优秀 ≤ 试卷分值")
		}
	case ScaleTwo:
		if !ValidScore(p.PassScore) || Cents(p.PassScore) > total {
			return fmt.Errorf("两级制需填写不超过试卷分值的合格分数线")
		}
	default:
		return fmt.Errorf("请选择评定制：四级制或两级制")
	}
	if p.DurationSeconds < 0 || p.DurationSeconds > MaxDurationSeconds {
		return fmt.Errorf("答题时间需在 0–24 小时之间，0 表示不限制")
	}
	var sum int64
	switch p.Mode {
	case ModeFixed:
		if len(p.Questions) == 0 {
			return fmt.Errorf("固定试卷至少选择一道试题")
		}
		seen := map[uuid.UUID]bool{}
		for i, q := range p.Questions {
			if q.QuestionID == uuid.Nil || seen[q.QuestionID] {
				return fmt.Errorf("第 %d 道试题无效或重复", i+1)
			}
			seen[q.QuestionID] = true
			if !ValidScore(q.Score) {
				return fmt.Errorf("第 %d 道试题分值需大于 0 且最多两位小数", i+1)
			}
			sum += Cents(q.Score)
		}
	case ModeRandom:
		if len(p.Rules) == 0 {
			return fmt.Errorf("随机试卷至少配置一条抽题规则")
		}
		for i, rule := range p.Rules {
			if rule.QuestionType != nil && TypeName(*rule.QuestionType) == "" {
				return fmt.Errorf("第 %d 条抽题规则题型无效", i+1)
			}
			if rule.PickCount <= 0 || rule.PickCount > 500 {
				return fmt.Errorf("第 %d 条抽题规则抽取数量需在 1–500 之间", i+1)
			}
			if !ValidScore(rule.ScoreEach) {
				return fmt.Errorf("第 %d 条抽题规则单题分值需大于 0 且最多两位小数", i+1)
			}
			for _, score := range rule.DefaultScores {
				if !ValidScore(score) {
					return fmt.Errorf("第 %d 条抽题规则限定分数无效", i+1)
				}
			}
			sum += Cents(rule.ScoreEach) * int64(rule.PickCount)
		}
	default:
		return fmt.Errorf("请选择固定试题或随机试题")
	}
	if sum != total {
		return fmt.Errorf("试题分数总和为 %s 分，需等于试卷分值 %s 分", formatCents(sum), formatCents(total))
	}
	return nil
}

func formatCents(v int64) string {
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	text := fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
	text = strings.TrimRight(text, "0")
	return strings.TrimSuffix(text, ".")
}

// FormatScore 输出不带多余小数位的分值，例如 85、92.5。
func FormatScore(v float64) string { return formatCents(Cents(v)) }

// Level 按试卷分数线把得分换算为等级代码。
func Level(p Paper, score float64) string {
	got := Cents(score)
	if p.GradeScale == ScaleTwo {
		if got >= Cents(p.PassScore) {
			return "qualified"
		}
		return "unqualified"
	}
	switch {
	case got >= Cents(p.ExcellentScore):
		return "excellent"
	case got >= Cents(p.GoodScore):
		return "good"
	case got >= Cents(p.PassScore):
		return "pass"
	}
	return "fail"
}

// LevelLabel 返回等级代码对应的中文标签。
func LevelLabel(code string) string {
	switch code {
	case "excellent":
		return "优秀"
	case "good":
		return "良好"
	case "pass":
		return "及格"
	case "fail":
		return "不及格"
	case "qualified":
		return "合格"
	case "unqualified":
		return "不合格"
	default:
		return "—"
	}
}

// PoolQuestion 抽题时用到的题目属性。
type PoolQuestion struct {
	ID           uuid.UUID
	Type         int
	KnowledgeID  *uuid.UUID
	DefaultScore float64
}

// Match 判断题目是否符合抽题规则的限定条件；未限定的条件不过滤。
func (r Rule) Match(q PoolQuestion) bool {
	if r.QuestionType != nil && *r.QuestionType != q.Type {
		return false
	}
	if len(r.KnowledgeIDs) > 0 {
		id := uuid.Nil
		if q.KnowledgeID != nil {
			id = *q.KnowledgeID
		}
		matched := false
		for _, want := range r.KnowledgeIDs {
			if want == id {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if len(r.DefaultScores) > 0 {
		matched := false
		for _, want := range r.DefaultScores {
			if Cents(want) == Cents(q.DefaultScore) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// Candidates 返回符合某条规则的题目数量。
func (r Rule) Candidates(pool []PoolQuestion) int {
	count := 0
	for _, q := range pool {
		if r.Match(q) {
			count++
		}
	}
	return count
}

// Draw 按规则从题库抽题，同一道题不会被两条规则重复抽到。
// 采用二分图匹配：只要存在满足全部规则的抽法就一定能抽出，题量不足时指出是哪条规则。
// rng 为 nil 时按题库顺序确定性抽取，用于保存试卷时的可行性校验。
func Draw(rules []Rule, pool []PoolQuestion, rng *rand.Rand) ([][]uuid.UUID, error) {
	order := make([]int, len(rules))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return rules[order[a]].Sort < rules[order[b]].Sort })

	candidates := make([][]int, len(rules))
	for i, rule := range rules {
		for index, q := range pool {
			if rule.Match(q) {
				candidates[i] = append(candidates[i], index)
			}
		}
		if rng != nil {
			list := candidates[i]
			rng.Shuffle(len(list), func(a, b int) { list[a], list[b] = list[b], list[a] })
		}
	}

	type slot struct{ rule int }
	slots := []slot{}
	for _, i := range order {
		for n := 0; n < rules[i].PickCount; n++ {
			slots = append(slots, slot{rule: i})
		}
	}
	owner := make([]int, len(pool))
	for i := range owner {
		owner[i] = -1
	}
	visited := make([]int, len(pool))
	for i := range visited {
		visited[i] = -1
	}
	var assign func(s, round int) bool
	assign = func(s, round int) bool {
		for _, q := range candidates[slots[s].rule] {
			if visited[q] == round {
				continue
			}
			visited[q] = round
			if owner[q] == -1 || assign(owner[q], round) {
				owner[q] = s
				return true
			}
		}
		return false
	}
	for s := range slots {
		if !assign(s, s) {
			rule := rules[slots[s].rule]
			position := 0
			for n, i := range order {
				if i == slots[s].rule {
					position = n + 1
				}
			}
			return nil, fmt.Errorf("第 %d 条抽题规则题量不足：需抽 %d 题，符合条件的题目 %d 道，扣除其他规则占用后不够", position, rule.PickCount, len(candidates[slots[s].rule]))
		}
	}
	picked := make([][]uuid.UUID, len(rules))
	bySlot := make([]int, len(slots))
	for q, s := range owner {
		if s >= 0 {
			bySlot[s] = q
		}
	}
	for s, q := range bySlot {
		picked[slots[s].rule] = append(picked[slots[s].rule], pool[q].ID)
	}
	return picked, nil
}
