package service

import (
	"strings"
	"testing"

	"exam-theory/internal/model"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
)

func TestBuildValidatedPaperInputFixed(t *testing.T) {
	bankID := uuid.NewString()
	q1 := uuid.NewString()
	q2 := uuid.NewString()

	// 1. 合法四级制固定卷
	p, err := buildValidatedPaperInput(PaperSaveInput{
		PaperName:       "安全法规固定卷",
		PaperDetail:     "基础测试",
		BankID:          bankID,
		TotalScore:      100,
		GradeScale:      theory.ScaleFour,
		ExcellentScore:  90,
		GoodScore:       80,
		PassScore:       60,
		DurationSeconds: 3600,
		PaperMode:       theory.ModeFixed,
		Questions: []PaperQuestionInput{
			{QuestionID: q1, Score: 40},
			{QuestionID: q2, Score: 60},
		},
	}, false)
	if err != nil {
		t.Fatalf("合法固定卷校验失败: %v", err)
	}
	if len(p.Questions) != 2 || p.Questions[0].Sort != 1 || p.Questions[1].Sort != 2 {
		t.Fatalf("固定卷排序编排异常: %+v", p.Questions)
	}

	// 2. 两级制会自动忽略优秀/良好分数线并归零
	p2, err := buildValidatedPaperInput(PaperSaveInput{
		PaperName:       "两级制固定卷",
		BankID:          bankID,
		TotalScore:      50,
		GradeScale:      theory.ScaleTwo,
		ExcellentScore:  45,
		GoodScore:       40,
		PassScore:       30,
		DurationSeconds: 0,
		PaperMode:       theory.ModeFixed,
		Questions: []PaperQuestionInput{
			{QuestionID: q1, Score: 50},
		},
	}, false)
	if err != nil {
		t.Fatalf("合法两级制固定卷校验失败: %v", err)
	}
	if p2.ExcellentScore != 0 || p2.GoodScore != 0 {
		t.Fatalf("两级制应清空优秀/良好分数线，实际 excellent=%v good=%v", p2.ExcellentScore, p2.GoodScore)
	}

	// 3. 题分之和不等于总分应明确拦截
	_, err = buildValidatedPaperInput(PaperSaveInput{
		PaperName:      "总分不匹配固定卷",
		BankID:         bankID,
		TotalScore:     100,
		GradeScale:     theory.ScaleTwo,
		PassScore:      60,
		PaperMode:      theory.ModeFixed,
		Questions:      []PaperQuestionInput{{QuestionID: q1, Score: 40}},
	}, false)
	if err == nil || !strings.Contains(err.Error(), "需等于试卷分值") {
		t.Fatalf("预期拦截总分不匹配错误，实际: %v", err)
	}

	// 4. 重复试题拦截
	_, err = buildValidatedPaperInput(PaperSaveInput{
		PaperName:  "重复试题卷",
		BankID:     bankID,
		TotalScore: 100,
		GradeScale: theory.ScaleTwo,
		PassScore:  60,
		PaperMode:  theory.ModeFixed,
		Questions: []PaperQuestionInput{
			{QuestionID: q1, Score: 50},
			{QuestionID: q1, Score: 50},
		},
	}, false)
	if err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("预期拦截重复试题错误，实际: %v", err)
	}
}

func TestBuildValidatedPaperInputRandom(t *testing.T) {
	bankID := uuid.NewString()
	k1 := uuid.NewString()
	qTypeSingle := theory.TypeSingle

	p, err := buildValidatedPaperInput(PaperSaveInput{
		PaperName:       "随机抽题测试卷",
		BankID:          bankID,
		TotalScore:      20,
		GradeScale:      theory.ScaleTwo,
		PassScore:       12,
		DurationSeconds: 1800,
		PaperMode:       theory.ModeRandom,
		Rules: []PaperRuleInput{
			{
				QuestionType:  &qTypeSingle,
				KnowledgeIDs:  []string{k1, repo.UnclassifiedKnowledgeID, k1, ""},
				DefaultScores: []float64{2, 2.00, 3},
				PickCount:     5,
				ScoreEach:     4,
			},
		},
	}, false)
	if err != nil {
		t.Fatalf("合法随机卷校验失败: %v", err)
	}
	if len(p.Rules) != 1 {
		t.Fatalf("预期 1 条规则，实际 %d", len(p.Rules))
	}
	// 知识点应去重且将空串/全零归一为 uuid.Nil
	if len(p.Rules[0].KnowledgeIDs) != 2 || p.Rules[0].KnowledgeIDs[1] != uuid.Nil {
		t.Fatalf("知识点去重与未分类归一异常: %+v", p.Rules[0].KnowledgeIDs)
	}
	// 默认分值应去重
	if len(p.Rules[0].DefaultScores) != 2 {
		t.Fatalf("默认分值去重异常: %+v", p.Rules[0].DefaultScores)
	}

	// 编辑模式校验非法 paper_id
	_, err = buildValidatedPaperInput(PaperSaveInput{
		PaperID:    "not-a-uuid",
		PaperName:  "编辑卷",
		BankID:     bankID,
		TotalScore: 20,
		GradeScale: theory.ScaleTwo,
		PassScore:  12,
		PaperMode:  theory.ModeRandom,
		Rules:      []PaperRuleInput{{PickCount: 2, ScoreEach: 10}},
	}, true)
	if err == nil || !strings.Contains(err.Error(), "试卷 ID 格式不正确") {
		t.Fatalf("预期拦截非法 paper_id，实际: %v", err)
	}
}

func TestComputePaperHasSurplusAndDecodeModelRules(t *testing.T) {
	k1 := uuid.New()
	qTypeSingle := int16(theory.TypeSingle)

	rows := []model.PaperRule{
		{
			RuleID:        uuid.NewString(),
			PaperID:       uuid.NewString(),
			QuestionType:  &qTypeSingle,
			KnowledgeIDs:  `["` + k1.String() + `"]`,
			DefaultScores: `[2]`,
			PickCount:     2,
			ScoreEach:     5,
			RuleSort:      1,
		},
	}
	rules, err := decodeModelRules(rows)
	if err != nil {
		t.Fatalf("解码模型规则失败: %v", err)
	}
	if len(rules) != 1 || rules[0].QuestionType == nil || *rules[0].QuestionType != theory.TypeSingle {
		t.Fatalf("解码规则题型异常: %+v", rules)
	}

	// 题池刚好 2 道候选：无余量（人人同卷）
	poolExact := []theory.PoolQuestion{
		{ID: uuid.New(), Type: theory.TypeSingle, KnowledgeID: &k1, DefaultScore: 2},
		{ID: uuid.New(), Type: theory.TypeSingle, KnowledgeID: &k1, DefaultScore: 2},
	}
	if computePaperHasSurplus(theory.ModeRandom, rules, poolExact) {
		t.Fatalf("候选数等于抽取数时不应有余量")
	}

	// 题池 3 道候选：有余量
	poolMore := append(poolExact, theory.PoolQuestion{ID: uuid.New(), Type: theory.TypeSingle, KnowledgeID: &k1, DefaultScore: 2})
	if !computePaperHasSurplus(theory.ModeRandom, rules, poolMore) {
		t.Fatalf("候选数大于抽取数时应标记有余量")
	}

	// 固定卷恒为 false
	if computePaperHasSurplus(theory.ModeFixed, rules, poolMore) {
		t.Fatalf("固定卷不应标记 has_surplus")
	}

	// 规则候选池重叠但总并集题数等于总抽取数时：人人同卷，必须返回 false（不能误判有余量）
	k2 := uuid.New()
	single := theory.TypeSingle
	overlapRules := []theory.Rule{
		{QuestionType: &single, PickCount: 2, ScoreEach: 5, Sort: 1},                              // 命中全部 4 题
		{QuestionType: &single, KnowledgeIDs: []uuid.UUID{k2}, PickCount: 2, ScoreEach: 5, Sort: 2}, // 仅命中 k2 的 2 题
	}
	overlapPool := []theory.PoolQuestion{
		{ID: uuid.New(), Type: theory.TypeSingle, KnowledgeID: &k1, DefaultScore: 5},
		{ID: uuid.New(), Type: theory.TypeSingle, KnowledgeID: &k1, DefaultScore: 5},
		{ID: uuid.New(), Type: theory.TypeSingle, KnowledgeID: &k2, DefaultScore: 5},
		{ID: uuid.New(), Type: theory.TypeSingle, KnowledgeID: &k2, DefaultScore: 5},
	}
	if computePaperHasSurplus(theory.ModeRandom, overlapRules, overlapPool) {
		t.Fatalf("规则重叠且总并集(4题) == 总抽取(4题) 时不存在余量，不应误判 has_surplus=true")
	}
}

func TestBuildValidatedPaperInput_RejectsMoreThanTwoDecimalsAndKeepsSort(t *testing.T) {
	bankID := uuid.NewString()
	q1 := uuid.NewString()
	// 超过两位小数（100.123）不得在校验前被静默 Round2 放行
	if _, err := buildValidatedPaperInput(PaperSaveInput{
		BankID:     bankID,
		PaperName:  "小数精度校验卷",
		TotalScore: 100.123,
		GradeScale: theory.ScaleTwo,
		PassScore:  60,
		PaperMode:  theory.ModeFixed,
		Questions:  []PaperQuestionInput{{QuestionID: q1, Score: 100.123}},
	}, false); err == nil {
		t.Fatalf("超过两位小数的分值应被校验拒绝")
	}

	// 自定义 Sort > 0 时应保留调用方传入的排序号
	p, err := buildValidatedPaperInput(PaperSaveInput{
		BankID:     bankID,
		PaperName:  "自定义排序卷",
		TotalScore: 10,
		GradeScale: theory.ScaleTwo,
		PassScore:  6,
		PaperMode:  theory.ModeFixed,
		Questions:  []PaperQuestionInput{{QuestionID: q1, Score: 10, Sort: 5}},
	}, false)
	if err != nil {
		t.Fatalf("合法试卷校验失败: %v", err)
	}
	if len(p.Questions) != 1 || p.Questions[0].Sort != 5 {
		t.Fatalf("期望保留自定义 Sort=5，实际 %+v", p.Questions)
	}
}
