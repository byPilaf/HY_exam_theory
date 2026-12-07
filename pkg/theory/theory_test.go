package theory

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestImportRowBuild(t *testing.T) {
	cases := []struct {
		name    string
		row     ImportRow
		wantErr string
		check   func(t *testing.T, q ImportQuestion)
	}{
		{
			name: "判断题只写答案",
			row:  ImportRow{TypeText: "判断题", ScoreText: "2", Stem: "未取得驾驶证驾驶机动车的，追究其法律责任。", Answer: "A"},
			check: func(t *testing.T, q ImportQuestion) {
				if q.Type != TypeJudge || len(q.Options) != 2 || q.Options[0].Text != "正确" || q.Options[1].Text != "错误" || q.Answer.Choices[0] != "A" {
					t.Fatalf("判断题解析错误：%+v", q)
				}
			},
		},
		{
			name:  "判断题答案写错误",
			row:   ImportRow{TypeText: "判断", ScoreText: "2分", Stem: "题干", Answer: "错误"},
			check: func(t *testing.T, q ImportQuestion) { mustChoices(t, q, "B") },
		},
		{
			name:    "判断题选项写反",
			row:     ImportRow{TypeText: "判断题", ScoreText: "2", Stem: "题干", Options: [4]string{"错误", "正确"}, Answer: "A"},
			wantErr: "判断题不需要填写选项",
		},
		{
			name:    "判断题答案超出范围",
			row:     ImportRow{TypeText: "判断题", ScoreText: "2", Stem: "题干", Answer: "C"},
			wantErr: "判断题答案",
		},
		{
			name:  "单选题",
			row:   ImportRow{TypeText: "单选题", ScoreText: "5", Stem: "题干", Options: [4]string{"甲", "乙", "丙", "丁"}, Answer: " c "},
			check: func(t *testing.T, q ImportQuestion) { mustChoices(t, q, "C") },
		},
		{
			name:    "单选题多个答案",
			row:     ImportRow{TypeText: "单选题", ScoreText: "5", Stem: "题干", Options: [4]string{"甲", "乙"}, Answer: "A&B"},
			wantErr: "单选题答案只能有一个",
		},
		{
			name:    "选项不连续",
			row:     ImportRow{TypeText: "单选题", ScoreText: "5", Stem: "题干", Options: [4]string{"甲", "", "丙"}, Answer: "A"},
			wantErr: "选项B 为空",
		},
		{
			name:    "答案不在选项中",
			row:     ImportRow{TypeText: "单选题", ScoreText: "5", Stem: "题干", Options: [4]string{"甲", "乙"}, Answer: "D"},
			wantErr: "不在选项中",
		},
		{
			name:  "多选题多种分隔写法",
			row:   ImportRow{TypeText: "多选", ScoreText: "10", Stem: "题干", Options: [4]string{"甲", "乙", "丙", "丁"}, Answer: "D、a，B"},
			check: func(t *testing.T, q ImportQuestion) { mustChoices(t, q, "A", "B", "D") },
		},
		{
			name:    "多选题只有一个答案",
			row:     ImportRow{TypeText: "多选题", ScoreText: "10", Stem: "题干", Options: [4]string{"甲", "乙"}, Answer: "A"},
			wantErr: "多选题答案至少两个",
		},
		{
			name: "填空题",
			row:  ImportRow{TypeText: "填空", ScoreText: "4", Stem: "奥斯卡的剪｛1｝发肯德{2}基发", Answer: "无人机|无人驾驶航空器 ＆ 30"},
			check: func(t *testing.T, q ImportQuestion) {
				if q.Stem != "奥斯卡的剪{1}发肯德{2}基发" || len(q.Answer.Blanks) != 2 || len(q.Answer.Blanks[0]) != 2 || q.Answer.Blanks[1][0] != "30" {
					t.Fatalf("填空题解析错误：%+v", q)
				}
			},
		},
		{
			name:    "填空题答案个数不符",
			row:     ImportRow{TypeText: "填空题", ScoreText: "4", Stem: "甲{1}乙{2}", Answer: "一"},
			wantErr: "有 2 个空，但答案有 1 个",
		},
		{
			name:    "填空题没有空位",
			row:     ImportRow{TypeText: "填空题", ScoreText: "4", Stem: "没有空位", Answer: "一"},
			wantErr: "标出空位",
		},
		{
			name:    "填空题空位不连续",
			row:     ImportRow{TypeText: "填空题", ScoreText: "4", Stem: "甲{1}乙{3}", Answer: "一&二"},
			wantErr: "从 1 开始连续",
		},
		{
			name:    "填空题填了选项",
			row:     ImportRow{TypeText: "填空题", ScoreText: "4", Stem: "甲{1}", Options: [4]string{"甲"}, Answer: "一"},
			wantErr: "填空题不需要填写选项",
		},
		{name: "题型未知", row: ImportRow{TypeText: "简答题", ScoreText: "4", Stem: "题干", Answer: "A"}, wantErr: "题型需填写"},
		{name: "分值为空", row: ImportRow{TypeText: "判断题", Stem: "题干", Answer: "A"}, wantErr: "分值不能为空"},
		{name: "分值三位小数", row: ImportRow{TypeText: "判断题", ScoreText: "1.234", Stem: "题干", Answer: "A"}, wantErr: "最多两位小数"},
		{name: "分值为零", row: ImportRow{TypeText: "判断题", ScoreText: "0", Stem: "题干", Answer: "A"}, wantErr: "大于 0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.row.Build()
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("期望错误包含 %q，实际 %v", c.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.check != nil {
				c.check(t, got)
			}
		})
	}
}

func mustChoices(t *testing.T, q ImportQuestion, want ...string) {
	t.Helper()
	if strings.Join(q.Answer.Choices, "") != strings.Join(want, "") {
		t.Fatalf("答案 %v，期望 %v", q.Answer.Choices, want)
	}
}

func TestGrade(t *testing.T) {
	multi := Answer{Choices: []string{"A", "C"}}
	if !Grade(TypeMulti, multi, UserAnswer{Choices: []string{"C", "A"}}) {
		t.Fatal("多选顺序不同应判对")
	}
	if Grade(TypeMulti, multi, UserAnswer{Choices: []string{"A"}}) || Grade(TypeMulti, multi, UserAnswer{Choices: []string{"A", "B", "C"}}) {
		t.Fatal("多选少选或多选应判错")
	}
	if Grade(TypeSingle, Answer{Choices: []string{"B"}}, UserAnswer{}) {
		t.Fatal("未作答应判错")
	}
	fill := Answer{Blanks: [][]string{{"GPS", "全球定位系统"}, {"30"}}}
	if !Grade(TypeFill, fill, UserAnswer{Blanks: []string{" 全球定位系统 ", "30"}}) {
		t.Fatal("填空题首尾空格应忽略，命中任一可接受答案即对")
	}
	for _, wrong := range [][]string{{"gps", "30"}, {"ＧＰＳ", "30"}, {"G PS", "30"}, {"GPS", "３０"}, {"GPS", ""}, {"GPS"}} {
		if Grade(TypeFill, fill, UserAnswer{Blanks: wrong}) {
			t.Fatalf("填空题需完全相同才判对：%v", wrong)
		}
	}
}

func TestNormalizeUserAnswer(t *testing.T) {
	options := []Option{{Key: "A", Text: "甲"}, {Key: "B", Text: "乙"}}
	if _, err := NormalizeUserAnswer(TypeSingle, "题干", options, UserAnswer{Choices: []string{"A", "B"}}); err == nil {
		t.Fatal("单选不能提交多个选项")
	}
	if _, err := NormalizeUserAnswer(TypeSingle, "题干", options, UserAnswer{Choices: []string{"C"}}); err == nil {
		t.Fatal("不能提交不存在的选项")
	}
	got, err := NormalizeUserAnswer(TypeFill, "甲{1}乙{2}", nil, UserAnswer{Blanks: []string{"一"}})
	if err != nil || len(got.Blanks) != 2 || got.Blanks[1] != "" {
		t.Fatalf("填空作答应按空位数补齐：%+v %v", got, err)
	}
	if !Answered(TypeFill, got) || Answered(TypeFill, UserAnswer{Blanks: []string{" ", ""}}) || Answered(TypeMulti, UserAnswer{}) {
		t.Fatal("作答状态判断错误")
	}
}

func fixedPaper() Paper {
	return Paper{
		Name: "基础理论(二级)", BankID: uuid.New(), TotalScore: 100, GradeScale: ScaleFour,
		ExcellentScore: 90, GoodScore: 80, PassScore: 60, Mode: ModeFixed,
		Questions: []PaperQuestion{{QuestionID: uuid.New(), Score: 60}, {QuestionID: uuid.New(), Score: 40}},
	}
}

func TestValidatePaper(t *testing.T) {
	if err := ValidatePaper(fixedPaper()); err != nil {
		t.Fatal(err)
	}
	p := fixedPaper()
	p.Questions[1].Score = 30
	if err := ValidatePaper(p); err == nil || !strings.Contains(err.Error(), "试题分数总和为 90 分") {
		t.Fatalf("分数总和不等于试卷分值应报错：%v", err)
	}
	p = fixedPaper()
	p.GoodScore = 95
	if err := ValidatePaper(p); err == nil {
		t.Fatal("良好线高于优秀线应报错")
	}
	p = fixedPaper()
	p.Questions[1].QuestionID = p.Questions[0].QuestionID
	if err := ValidatePaper(p); err == nil {
		t.Fatal("重复试题应报错")
	}
	single := TypeSingle
	random := Paper{
		Name: "随机卷", BankID: uuid.New(), TotalScore: 150, GradeScale: ScaleTwo, PassScore: 90, Mode: ModeRandom, DurationSeconds: 3600,
		Rules: []Rule{{QuestionType: &single, PickCount: 10, ScoreEach: 10}, {PickCount: 5, ScoreEach: 10}},
	}
	if err := ValidatePaper(random); err != nil {
		t.Fatal(err)
	}
	random.TotalScore, random.PassScore = 0.3, 0.2
	random.Rules = []Rule{{PickCount: 3, ScoreEach: 0.1}}
	if err := ValidatePaper(random); err != nil {
		t.Fatal(err)
	}
}

func TestLevel(t *testing.T) {
	p := fixedPaper()
	for score, want := range map[float64]string{100: "excellent", 90: "excellent", 89.99: "good", 80: "good", 60: "pass", 59.99: "fail", 0: "fail"} {
		if got := Level(p, score); got != want {
			t.Fatalf("%v 分应为 %s，实际 %s", score, want, got)
		}
	}
	p.GradeScale = ScaleTwo
	p.PassScore = 90
	if Level(p, 90) != "qualified" || Level(p, 89.5) != "unqualified" {
		t.Fatal("两级制换算错误")
	}
}

func TestDraw(t *testing.T) {
	single, multi := TypeSingle, TypeMulti
	speed, light := uuid.New(), uuid.New()
	pool := []PoolQuestion{}
	add := func(n, qtype int, knowledge *uuid.UUID, score float64) {
		for i := 0; i < n; i++ {
			pool = append(pool, PoolQuestion{ID: uuid.New(), Type: qtype, KnowledgeID: knowledge, DefaultScore: score})
		}
	}
	add(12, TypeSingle, &speed, 5)
	add(3, TypeMulti, &light, 5)
	add(3, TypeMulti, &speed, 10)
	add(2, TypeMulti, nil, 10)
	rules := []Rule{
		{QuestionType: &single, DefaultScores: []float64{5}, PickCount: 10, ScoreEach: 10, Sort: 1},
		{QuestionType: &multi, KnowledgeIDs: []uuid.UUID{light, speed}, DefaultScores: []float64{5, 10}, PickCount: 5, ScoreEach: 10, Sort: 2},
	}
	for seed := int64(0); seed < 20; seed++ {
		picked, err := Draw(rules, pool, rand.New(rand.NewSource(seed)))
		if err != nil {
			t.Fatal(err)
		}
		if len(picked[0]) != 10 || len(picked[1]) != 5 {
			t.Fatalf("抽题数量错误：%d %d", len(picked[0]), len(picked[1]))
		}
		seen := map[uuid.UUID]bool{}
		byID := map[uuid.UUID]PoolQuestion{}
		for _, q := range pool {
			byID[q.ID] = q
		}
		for i, ids := range picked {
			for _, id := range ids {
				if seen[id] {
					t.Fatal("同一道题被重复抽到")
				}
				seen[id] = true
				if !rules[i].Match(byID[id]) {
					t.Fatal("抽到不符合规则的题目")
				}
			}
		}
	}
	uncategorized := []Rule{{KnowledgeIDs: []uuid.UUID{uuid.Nil}, PickCount: 2, ScoreEach: 1}}
	if _, err := Draw(uncategorized, pool, nil); err != nil {
		t.Fatal(err)
	}
	uncategorized[0].PickCount = 3
	if _, err := Draw(uncategorized, pool, nil); err == nil || !strings.Contains(err.Error(), "第 1 条抽题规则题量不足") {
		t.Fatalf("题量不足应指出规则：%v", err)
	}
}

func TestDrawOverlap(t *testing.T) {
	single := TypeSingle
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	k := uuid.New()
	pool := []PoolQuestion{
		{ID: a, Type: TypeSingle, KnowledgeID: &k, DefaultScore: 5},
		{ID: b, Type: TypeSingle, DefaultScore: 5},
		{ID: c, Type: TypeMulti, DefaultScore: 5},
	}
	rules := []Rule{
		{PickCount: 2, ScoreEach: 1, Sort: 1},
		{QuestionType: &single, PickCount: 1, ScoreEach: 1, Sort: 2},
	}
	for seed := int64(0); seed < 50; seed++ {
		picked, err := Draw(rules, pool, rand.New(rand.NewSource(seed)))
		if err != nil {
			t.Fatalf("seed %d：存在可行抽法却报错 %v", seed, err)
		}
		if len(picked[0]) != 2 || len(picked[1]) != 1 || picked[1][0] == c {
			t.Fatalf("seed %d：抽题结果错误 %v", seed, picked)
		}
	}
	rules[1].PickCount = 2
	if _, err := Draw(rules, pool, nil); err == nil {
		t.Fatal("总题量不足时必须报错")
	}
}

func TestValidScoreTinyPositiveAndFormatNegative(t *testing.T) {
	for _, bad := range []float64{0, -1, 1e-9, 1e-8, 0.001, 0.004, 10000} {
		if ValidScore(bad) {
			t.Errorf("分值 %v 不应通过 ValidScore 校验", bad)
		}
	}
	for _, okVal := range []float64{0.01, 0.5, 1, 99.99, 9999.99} {
		if !ValidScore(okVal) {
			t.Errorf("分值 %v 应通过 ValidScore 校验", okVal)
		}
	}
	if got := FormatScore(-1.5); got != "-1.5" {
		t.Errorf("FormatScore(-1.5) 期望 -1.5，实际 %q", got)
	}
	if got := FormatScore(-0.5); got != "-0.5" {
		t.Errorf("FormatScore(-0.5) 期望 -0.5，实际 %q", got)
	}
}
