package theory

import (
	"fmt"
	"strconv"
	"strings"
)

// ImportHeaders 题库导入模板的中文表头，导入时按表头名称找列，不依赖列顺序。
var ImportHeaders = []string{"题型", "题干", "选项A", "选项B", "选项C", "选项D", "答案", "图片", "知识点", "分值", "解析"}

// ImportRow 是导入表格中的一行原始文本。
type ImportRow struct {
	Row       int
	TypeText  string
	Knowledge string
	ScoreText string
	Stem      string
	Options   [MaxOptions]string
	Answer    string
	Analysis  string
}

// Empty 判断是否为空行，空行直接跳过。
func (r ImportRow) Empty() bool {
	if strings.TrimSpace(r.TypeText+r.Knowledge+r.ScoreText+r.Stem+r.Answer+r.Analysis) != "" {
		return false
	}
	for _, option := range r.Options {
		if strings.TrimSpace(option) != "" {
			return false
		}
	}
	return true
}

// ImportQuestion 是一行导入数据校验后的结果。
type ImportQuestion struct {
	Row       int
	Type      int
	Knowledge string
	Score     float64
	Stem      string
	Options   []Option
	Answer    Answer
	Analysis  string
}

// Build 把一行文本转换为规范化的试题；任何不符合模板约定的内容都返回错误。
func (r ImportRow) Build() (ImportQuestion, error) {
	out := ImportQuestion{Row: r.Row, Knowledge: strings.TrimSpace(r.Knowledge), Analysis: strings.TrimSpace(r.Analysis)}
	qtype, ok := ParseType(r.TypeText)
	if !ok {
		return out, fmt.Errorf("题型需填写 判断题/单选题/多选题/填空题")
	}
	out.Type = qtype
	scoreText := strings.TrimSuffix(strings.TrimSpace(r.ScoreText), "分")
	if scoreText == "" {
		return out, fmt.Errorf("分值不能为空")
	}
	score, err := strconv.ParseFloat(strings.TrimSpace(scoreText), 64)
	if err != nil || !ValidScore(score) {
		return out, fmt.Errorf("分值需为大于 0 的数字，最多两位小数")
	}
	out.Score = Round2(score)

	texts := make([]string, MaxOptions)
	last := -1
	for i, option := range r.Options {
		texts[i] = strings.TrimSpace(option)
		if texts[i] != "" {
			last = i
		}
	}
	var options []Option
	switch qtype {
	case TypeJudge:
		// 判断题固定 A 正确、B 错误；填了别的内容时报错，避免“A 错误、B 正确”被判反。
		if last >= 0 {
			if last > 1 || !judgeText(texts[0], true) || !judgeText(texts[1], false) {
				return out, fmt.Errorf("判断题不需要填写选项，系统固定 A 为正确、B 为错误")
			}
		}
	case TypeFill:
		if last >= 0 {
			return out, fmt.Errorf("填空题不需要填写选项")
		}
	default:
		for i := 0; i <= last; i++ {
			if texts[i] == "" {
				return out, fmt.Errorf("选项需从 A 开始连续填写，选项%s 为空", string(rune('A'+i)))
			}
			options = append(options, Option{Key: string(rune('A' + i)), Text: texts[i]})
		}
	}
	answer, err := ParseAnswerText(qtype, r.Answer)
	if err != nil {
		return out, err
	}
	out.Stem, out.Options, out.Answer, err = NormalizeQuestion(qtype, r.Stem, options, answer)
	return out, err
}

func judgeText(text string, want bool) bool {
	if text == "" {
		return true
	}
	if want {
		return oneOf(text, "正确", "对", "√", "是")
	}
	return oneOf(text, "错误", "错", "×", "否")
}

func oneOf(value string, list ...string) bool {
	for _, item := range list {
		if value == item {
			return true
		}
	}
	return false
}

// ParseAnswerText 解析导入表格的答案列。
func ParseAnswerText(qtype int, text string) (Answer, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Answer{}, fmt.Errorf("答案不能为空")
	}
	switch qtype {
	case TypeJudge:
		switch {
		case oneOf(text, "正确", "对", "√", "是"):
			return Answer{Choices: []string{"A"}}, nil
		case oneOf(text, "错误", "错", "×", "否"):
			return Answer{Choices: []string{"B"}}, nil
		}
		keys, err := choiceKeys(text)
		if err != nil || len(keys) != 1 || (keys[0] != "A" && keys[0] != "B") {
			return Answer{}, fmt.Errorf("判断题答案需填写 A（正确）或 B（错误）")
		}
		return Answer{Choices: keys}, nil
	case TypeSingle, TypeMulti:
		keys, err := choiceKeys(text)
		if err != nil {
			return Answer{}, err
		}
		return Answer{Choices: keys}, nil
	case TypeFill:
		parts := strings.Split(strings.ReplaceAll(text, "＆", "&"), "&")
		blanks := make([][]string, 0, len(parts))
		for _, part := range parts {
			blanks = append(blanks, strings.Split(strings.ReplaceAll(part, "｜", "|"), "|"))
		}
		return Answer{Blanks: blanks}, nil
	}
	return Answer{}, fmt.Errorf("题型无效")
}

// choiceKeys 从答案文本中取出选项字母，忽略常见分隔符，兼容全角字母。
func choiceKeys(text string) ([]string, error) {
	keys := []string{}
	for _, r := range strings.ToUpper(text) {
		if r >= 'Ａ' && r <= 'Ｚ' {
			r = r - 'Ａ' + 'A'
		}
		switch {
		case r == '&' || r == '＆' || r == ',' || r == '，' || r == '、' || r == ';' || r == '；' || r == '/' || r == ' ' || r == '\t' || r == '　':
			continue
		case r >= 'A' && r < 'A'+MaxOptions:
			keys = append(keys, string(r))
		default:
			return nil, fmt.Errorf("答案只能填写选项字母 A–%s", string(rune('A'+MaxOptions-1)))
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("答案不能为空")
	}
	return keys, nil
}

// AnswerText 把标准答案还原成导入/导出使用的文本。
func AnswerText(qtype int, answer Answer) string {
	if qtype == TypeFill {
		parts := make([]string, 0, len(answer.Blanks))
		for _, accepted := range answer.Blanks {
			parts = append(parts, strings.Join(accepted, "|"))
		}
		return strings.Join(parts, "&")
	}
	return strings.Join(answer.Choices, "&")
}

// UserAnswerText 把学员作答还原成文本，用于考核记录展示与导出。
func UserAnswerText(qtype int, user UserAnswer) string {
	if qtype == TypeFill {
		return strings.Join(user.Blanks, "&")
	}
	return strings.Join(user.Choices, "&")
}
