// Package theory 提供理论考核的试题校验、判分、抽题与评定，不访问数据库。
package theory

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// 试题类型
const (
	TypeJudge  = 1 // 判断题
	TypeSingle = 2 // 单选题
	TypeMulti  = 3 // 多选题
	TypeFill   = 4 // 填空题
)

// MaxOptions 单选、多选最多 A–D 四个选项，导入模板与编辑页一致。
const MaxOptions = 4

const (
	maxStemLength   = 2000
	maxOptionLength = 500
	maxBlankLength  = 200
	maxBlankCount   = 20
)

var typeNames = map[int]string{TypeJudge: "判断题", TypeSingle: "单选题", TypeMulti: "多选题", TypeFill: "填空题"}

// TypeName 返回题型中文名，未知题型返回空串。
func TypeName(t int) string { return typeNames[t] }

// ParseType 识别导入表格中的题型，带不带“题”字都接受。
func ParseType(text string) (int, bool) {
	text = strings.TrimSuffix(strings.TrimSpace(text), "题")
	switch text {
	case "判断":
		return TypeJudge, true
	case "单选", "单项选择":
		return TypeSingle, true
	case "多选", "多项选择":
		return TypeMulti, true
	case "填空":
		return TypeFill, true
	}
	return 0, false
}

// Option 选择题选项；判断题固定为 A 正确、B 错误。
type Option struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

// Answer 标准答案。选择类用 Choices（选项键升序），填空题用 Blanks（每空的可接受答案）。
type Answer struct {
	Choices []string   `json:"choices,omitempty"`
	Blanks  [][]string `json:"blanks,omitempty"`
}

// UserAnswer 学员作答。填空题按空位顺序保存原文。
type UserAnswer struct {
	Choices []string `json:"choices,omitempty"`
	Blanks  []string `json:"blanks,omitempty"`
}

// JudgeOptions 判断题的固定选项。
func JudgeOptions() []Option {
	return []Option{{Key: "A", Text: "正确"}, {Key: "B", Text: "错误"}}
}

var blankPattern = regexp.MustCompile(`[{｛]\s*([0-9０-９]+)\s*[}｝]`)

// normalizeStem 把全角花括号和全角数字写法的空位统一成 {n}。
func normalizeStem(stem string) string {
	return blankPattern.ReplaceAllStringFunc(stem, func(match string) string {
		digits := blankPattern.FindStringSubmatch(match)[1]
		var b strings.Builder
		for _, r := range digits {
			if r >= '０' && r <= '９' {
				r = r - '０' + '0'
			}
			b.WriteRune(r)
		}
		return "{" + b.String() + "}"
	})
}

// BlankCount 返回题干中的空位数；编号必须从 1 连续且不重复。
func BlankCount(stem string) (int, error) {
	matches := blankPattern.FindAllStringSubmatch(normalizeStem(stem), -1)
	if len(matches) == 0 {
		return 0, fmt.Errorf("填空题题干需用 {1}、{2} 标出空位")
	}
	if len(matches) > maxBlankCount {
		return 0, fmt.Errorf("填空题最多 %d 个空", maxBlankCount)
	}
	seen := map[int]bool{}
	for _, m := range matches {
		n, err := strconv.Atoi(m[1])
		if err != nil || n < 1 || n > len(matches) {
			return 0, fmt.Errorf("填空题空位编号需从 1 开始连续")
		}
		if seen[n] {
			return 0, fmt.Errorf("填空题空位 {%d} 重复", n)
		}
		seen[n] = true
	}
	return len(matches), nil
}

// NormalizeQuestion 校验并规范化一道题的题干、选项和答案，返回可直接入库的内容。
func NormalizeQuestion(qtype int, stem string, options []Option, answer Answer) (string, []Option, Answer, error) {
	stem = strings.TrimSpace(stem)
	if stem == "" {
		return "", nil, Answer{}, fmt.Errorf("题干不能为空")
	}
	if utf8.RuneCountInString(stem) > maxStemLength {
		return "", nil, Answer{}, fmt.Errorf("题干不能超过 %d 字", maxStemLength)
	}
	switch qtype {
	case TypeJudge:
		keys, err := normalizeChoices(answer.Choices, JudgeOptions())
		if err != nil {
			return "", nil, Answer{}, err
		}
		if len(keys) != 1 || len(answer.Blanks) > 0 {
			return "", nil, Answer{}, fmt.Errorf("判断题答案只能是 A（正确）或 B（错误）")
		}
		return stem, JudgeOptions(), Answer{Choices: keys}, nil
	case TypeSingle, TypeMulti:
		opts, err := normalizeOptions(options)
		if err != nil {
			return "", nil, Answer{}, err
		}
		keys, err := normalizeChoices(answer.Choices, opts)
		if err != nil {
			return "", nil, Answer{}, err
		}
		if len(answer.Blanks) > 0 {
			return "", nil, Answer{}, fmt.Errorf("选择题答案只能填写选项")
		}
		if qtype == TypeSingle && len(keys) != 1 {
			return "", nil, Answer{}, fmt.Errorf("单选题答案只能有一个选项")
		}
		if qtype == TypeMulti && len(keys) < 2 {
			return "", nil, Answer{}, fmt.Errorf("多选题答案至少两个选项")
		}
		return stem, opts, Answer{Choices: keys}, nil
	case TypeFill:
		stem = normalizeStem(stem)
		count, err := BlankCount(stem)
		if err != nil {
			return "", nil, Answer{}, err
		}
		if len(answer.Choices) > 0 {
			return "", nil, Answer{}, fmt.Errorf("填空题答案需按空位填写")
		}
		if len(answer.Blanks) != count {
			return "", nil, Answer{}, fmt.Errorf("填空题有 %d 个空，但答案有 %d 个", count, len(answer.Blanks))
		}
		blanks := make([][]string, 0, count)
		for i, alternatives := range answer.Blanks {
			accepted := []string{}
			seen := map[string]bool{}
			for _, text := range alternatives {
				text = strings.TrimSpace(text)
				if text == "" || seen[text] {
					continue
				}
				if utf8.RuneCountInString(text) > maxBlankLength {
					return "", nil, Answer{}, fmt.Errorf("第 %d 空答案不能超过 %d 字", i+1, maxBlankLength)
				}
				seen[text] = true
				accepted = append(accepted, text)
			}
			if len(accepted) == 0 {
				return "", nil, Answer{}, fmt.Errorf("第 %d 空答案不能为空", i+1)
			}
			blanks = append(blanks, accepted)
		}
		return stem, []Option{}, Answer{Blanks: blanks}, nil
	}
	return "", nil, Answer{}, fmt.Errorf("题型无效")
}

func normalizeOptions(options []Option) ([]Option, error) {
	if len(options) < 2 {
		return nil, fmt.Errorf("选择题至少两个选项")
	}
	if len(options) > MaxOptions {
		return nil, fmt.Errorf("选择题最多 %d 个选项", MaxOptions)
	}
	out := make([]Option, 0, len(options))
	for i, option := range options {
		key := string(rune('A' + i))
		if got := strings.ToUpper(strings.TrimSpace(option.Key)); got != "" && got != key {
			return nil, fmt.Errorf("选项需从 A 开始连续填写")
		}
		text := strings.TrimSpace(option.Text)
		if text == "" {
			return nil, fmt.Errorf("选项 %s 内容不能为空", key)
		}
		if utf8.RuneCountInString(text) > maxOptionLength {
			return nil, fmt.Errorf("选项 %s 不能超过 %d 字", key, maxOptionLength)
		}
		out = append(out, Option{Key: key, Text: text})
	}
	return out, nil
}

// normalizeChoices 去重、转大写并按选项顺序排序；出现不存在的选项时报错。
func normalizeChoices(choices []string, options []Option) ([]string, error) {
	valid := map[string]bool{}
	for _, option := range options {
		valid[option.Key] = true
	}
	seen := map[string]bool{}
	out := []string{}
	for _, choice := range choices {
		key := strings.ToUpper(strings.TrimSpace(choice))
		if key == "" || seen[key] {
			continue
		}
		if !valid[key] {
			return nil, fmt.Errorf("答案 %s 不在选项中", key)
		}
		seen[key] = true
		out = append(out, key)
	}
	sort.Strings(out)
	return out, nil
}

// NormalizeUserAnswer 规范化学员作答；允许留空，不允许提交不存在的选项或多出的空位。
func NormalizeUserAnswer(qtype int, stem string, options []Option, in UserAnswer) (UserAnswer, error) {
	switch qtype {
	case TypeJudge, TypeSingle, TypeMulti:
		if len(in.Blanks) > 0 {
			return UserAnswer{}, fmt.Errorf("该题只能选择选项")
		}
		keys, err := normalizeChoices(in.Choices, options)
		if err != nil {
			return UserAnswer{}, err
		}
		if qtype != TypeMulti && len(keys) > 1 {
			return UserAnswer{}, fmt.Errorf("该题只能选择一个选项")
		}
		return UserAnswer{Choices: keys}, nil
	case TypeFill:
		if len(in.Choices) > 0 {
			return UserAnswer{}, fmt.Errorf("该题需填写空位")
		}
		count, err := BlankCount(stem)
		if err != nil {
			return UserAnswer{}, err
		}
		if len(in.Blanks) > count {
			return UserAnswer{}, fmt.Errorf("作答空位数超过题目空位数")
		}
		blanks := make([]string, count)
		for i, text := range in.Blanks {
			if utf8.RuneCountInString(text) > maxBlankLength {
				return UserAnswer{}, fmt.Errorf("第 %d 空作答不能超过 %d 字", i+1, maxBlankLength)
			}
			blanks[i] = text
		}
		return UserAnswer{Blanks: blanks}, nil
	}
	return UserAnswer{}, fmt.Errorf("题型无效")
}

// Answered 判断学员是否已作答，用于统计答题进度。
func Answered(qtype int, user UserAnswer) bool {
	if qtype == TypeFill {
		for _, text := range user.Blanks {
			if strings.TrimSpace(text) != "" {
				return true
			}
		}
		return false
	}
	return len(user.Choices) > 0
}

// Grade 判分：选择类要求选项完全一致；填空题每空去掉首尾空格后与任一标准答案完全相同，全部空都对才算对。
func Grade(qtype int, answer Answer, user UserAnswer) bool {
	if qtype == TypeFill {
		if len(answer.Blanks) == 0 || len(user.Blanks) != len(answer.Blanks) {
			return false
		}
		for i, accepted := range answer.Blanks {
			got := strings.TrimSpace(user.Blanks[i])
			matched := false
			for _, want := range accepted {
				if got == want {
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
	if len(answer.Choices) == 0 || len(user.Choices) != len(answer.Choices) {
		return false
	}
	got := append([]string(nil), user.Choices...)
	want := append([]string(nil), answer.Choices...)
	sort.Strings(got)
	sort.Strings(want)
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// Cents 把分值换算为整数“分的百分之一”，避免小数累加误差。
func Cents(v float64) int64 { return int64(math.Round(v * 100)) }

// ValidScore 分值必须大于 0（至少 0.01 分）、不超过 9999.99 且最多两位小数。
func ValidScore(v float64) bool {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 9999.99 {
		return false
	}
	cents := Cents(v)
	if cents < 1 || cents > 999999 {
		return false
	}
	return math.Abs(v*100-float64(cents)) < 1e-6
}

// Round2 保留两位小数。
func Round2(v float64) float64 { return float64(Cents(v)) / 100 }
