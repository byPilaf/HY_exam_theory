package service

import (
	"encoding/json"
	"testing"
	"time"

	"exam-theory/internal/model"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
)

func TestSelectPracticeBankQuestions(t *testing.T) {
	candidates := make([]model.Question, 0, 5)
	for i := 0; i < 5; i++ {
		candidates = append(candidates, model.Question{
			QuestionID: uuid.NewString(),
			Stem:       "题干",
		})
	}

	// 1. 顺序模式截取前 3 题，且不改变原切片顺序
	seq := selectPracticeBankQuestions(candidates, PracticeOrderSequence, 3)
	if len(seq) != 3 {
		t.Fatalf("顺序模式应返回 3 题，实际 %d", len(seq))
	}
	for i := 0; i < 3; i++ {
		if seq[i].QuestionID != candidates[i].QuestionID {
			t.Fatalf("顺序模式第 %d 题顺序不一致", i)
		}
	}

	// 2. 随机模式传 0 表示返回全部（上限 200）
	allRandom := selectPracticeBankQuestions(candidates, PracticeOrderRandom, 0)
	if len(allRandom) != 5 {
		t.Fatalf("传 0 应返回全部 5 题，实际 %d", len(allRandom))
	}
	seen := make(map[string]bool, 5)
	for _, q := range allRandom {
		if seen[q.QuestionID] {
			t.Fatalf("随机抽题出现重复题目 %s", q.QuestionID)
		}
		seen[q.QuestionID] = true
	}
}

func TestNormalizePracticeFilters(t *testing.T) {
	types, err := normalizePracticeQuestionTypes([]int{theory.TypeSingle, theory.TypeJudge, theory.TypeSingle})
	if err != nil {
		t.Fatalf("合法题型不应报错: %v", err)
	}
	if len(types) != 2 || types[0] != theory.TypeSingle || types[1] != theory.TypeJudge {
		t.Fatalf("题型去重结果异常: %+v", types)
	}

	if _, err := normalizePracticeQuestionTypes([]int{99}); err == nil {
		t.Fatalf("非法题型应返回错误")
	}

	kid := uuid.NewString()
	kids := normalizePracticeKnowledgeIDs([]string{"", " ", kid, kid, repo.UnclassifiedKnowledgeID})
	if len(kids) != 2 || kids[0] != repo.UnclassifiedKnowledgeID || kids[1] != kid {
		t.Fatalf("知识点去重与未分类归一化异常: %+v", kids)
	}
}

func TestGradePracticeQuestionsAndRevealRules(t *testing.T) {
	optJudge, _ := json.Marshal([]theory.Option{{Key: "A", Text: "正确"}, {Key: "B", Text: "错误"}})
	ansJudge, _ := json.Marshal(theory.Answer{Choices: []string{"A"}})

	optMulti, _ := json.Marshal([]theory.Option{{Key: "A", Text: "甲"}, {Key: "B", Text: "乙"}, {Key: "C", Text: "丙"}})
	ansMulti, _ := json.Marshal(theory.Answer{Choices: []string{"A", "B"}})

	ansFill, _ := json.Marshal(theory.Answer{Blanks: [][]string{{"提"}, {"拔"}}})

	ua1Bytes, _ := json.Marshal(theory.UserAnswer{Choices: []string{"A"}})
	ua2Bytes, _ := json.Marshal(theory.UserAnswer{Choices: []string{"A"}}) // 漏选，应判错
	ua3Bytes, _ := json.Marshal(theory.UserAnswer{Blanks: []string{" 提 ", "拔"}})
	ua1, ua2, ua3 := string(ua1Bytes), string(ua2Bytes), string(ua3Bytes)

	practiceID := uuid.NewString()
	isTrue := true
	got30 := 30.5
	rows := []model.PracticeQuestion{
		{
			ID:              uuid.NewString(),
			PracticeID:      practiceID,
			QuestionID:      uuid.NewString(),
			QuestionSort:    1,
			QuestionType:    int16(theory.TypeJudge),
			KnowledgeName:   "安全常识",
			Stem:            "安全第一是否正确",
			QuestionOptions: string(optJudge),
			QuestionAnswer:  string(ansJudge),
			Analysis:        "基础安全规范",
			Score:           30.5,
			UserAnswer:      &ua1,
			Answered:        true,
			IsCorrect:       &isTrue,
			GotScore:        &got30,
		},
		{
			ID:              uuid.NewString(),
			PracticeID:      practiceID,
			QuestionID:      uuid.NewString(),
			QuestionSort:    2,
			QuestionType:    int16(theory.TypeMulti),
			KnowledgeName:   "法规",
			Stem:            "多选题示例",
			QuestionOptions: string(optMulti),
			QuestionAnswer:  string(ansMulti),
			Analysis:        "必须选 AB",
			Score:           30,
			UserAnswer:      &ua2,
			Answered:        false, // 用于验证题库练习未答题隐藏解析
		},
		{
			ID:             uuid.NewString(),
			PracticeID:     practiceID,
			QuestionID:     uuid.NewString(),
			QuestionSort:   3,
			QuestionType:   int16(theory.TypeFill),
			KnowledgeName:  "消防",
			Stem:           "灭火器口诀：{1}、{2}",
			QuestionAnswer: string(ansFill),
			Analysis:       "一提二拔",
			Score:          39.5,
			UserAnswer:     &ua3,
			Answered:       true,
		},
	}

	// 1. 判分精度与计数验证（30.5 + 39.5 = 70）
	patches, totalScore, answeredCount, correctCount, err := gradePracticeQuestions(rows)
	if err != nil {
		t.Fatalf("模拟练习判分失败: %v", err)
	}
	if len(patches) != 3 {
		t.Fatalf("应返回 3 条判分补丁，实际 %d", len(patches))
	}
	if answeredCount != 3 || correctCount != 2 || totalScore != 70 {
		t.Fatalf("判分结果异常: answered=%d correct=%d score=%v", answeredCount, correctCount, totalScore)
	}

	now := time.Now()
	// 2. 题库练习进行中：第 1 题已答 -> 揭晓答案与解析；第 2 题未答 -> 严格隐藏
	bankPractice := model.Practice{
		PracticeID:    practiceID,
		PracticeType:  model.PracticeTypeBank,
		Status:        model.PracticeStatusRunning,
		QuestionCount: 3,
		AnsweredCount: 2,
		CorrectCount:  1,
		StartAt:       now,
	}
	bankDetail := buildPracticeDetailDTO(bankPractice, rows, now)
	if bankDetail.Questions[0].Answer == nil || bankDetail.Questions[0].Analysis == "" {
		t.Fatalf("题库练习已答题目应返回标准答案与解析")
	}
	if bankDetail.Questions[1].Answer != nil || bankDetail.Questions[1].Analysis != "" || bankDetail.Questions[1].IsCorrect != nil {
		t.Fatalf("题库练习未答题目不应泄露标准答案、解析或判分")
	}
	if bankDetail.RemainingSeconds != -1 {
		t.Fatalf("不限时题库练习剩余秒数应为 -1，实际 %d", bankDetail.RemainingSeconds)
	}
	if bankDetail.CorrectRate != 50 {
		t.Fatalf("正确率应为 50，实际 %v", bankDetail.CorrectRate)
	}

	// 3. 模拟练习进行中：即使已作答也不得暴露答案与解析
	deadline := now.Add(15 * time.Minute)
	mockRunning := model.Practice{
		PracticeID:      practiceID,
		PracticeType:    model.PracticeTypeMock,
		Status:          model.PracticeStatusRunning,
		DurationSeconds: 900,
		StartAt:         now,
		DeadlineAt:      &deadline,
	}
	mockRunningDetail := buildPracticeDetailDTO(mockRunning, rows, now)
	for i, q := range mockRunningDetail.Questions {
		if q.Answer != nil || q.AnswerText != "" || q.Analysis != "" || q.IsCorrect != nil || q.GotScore != nil {
			t.Fatalf("进行中的模拟练习第 %d 题不应暴露答案或解析", i+1)
		}
	}
	if mockRunningDetail.RemainingSeconds <= 0 {
		t.Fatalf("进行中的限时模拟练习剩余秒数应大于 0，实际 %d", mockRunningDetail.RemainingSeconds)
	}

	// 4. 模拟练习结束后：全部题目均揭晓标准答案与解析，剩余秒数归零
	mockFinished := mockRunning
	mockFinished.Status = model.PracticeStatusFinished
	mockFinished.Score = &totalScore
	mockFinished.LevelCode = "pass"
	mockFinishedDetail := buildPracticeDetailDTO(mockFinished, rows, now)
	for i, q := range mockFinishedDetail.Questions {
		if q.Answer == nil || q.AnswerText == "" || q.Analysis == "" {
			t.Fatalf("已结束的模拟练习第 %d 题应展示标准答案与解析", i+1)
		}
	}
	if mockFinishedDetail.RemainingSeconds != 0 {
		t.Fatalf("已结束练习剩余秒数应为 0，实际 %d", mockFinishedDetail.RemainingSeconds)
	}
	if mockFinishedDetail.LevelName != "及格" {
		t.Fatalf("等级中文名称应为 及格，实际 %s", mockFinishedDetail.LevelName)
	}
}

func TestComputePracticeCorrectRateAndRemainingSeconds(t *testing.T) {
	if r := computePracticeCorrectRate(0, 0); r != 0 {
		t.Fatalf("0 题作答正确率应为 0，实际 %v", r)
	}
	if r := computePracticeCorrectRate(2, 3); r != 66.67 {
		t.Fatalf("2/3 正确率应保留两位小数为 66.67，实际 %v", r)
	}

	now := time.Now()
	past := now.Add(-5 * time.Second)
	if sec := computePracticeRemainingSeconds(model.PracticeStatusRunning, &past, now); sec != 0 {
		t.Fatalf("已过期进行中练习剩余秒数应为 0，实际 %d", sec)
	}
	if sec := computePracticeRemainingSeconds(model.PracticeStatusRunning, nil, now); sec != -1 {
		t.Fatalf("不限时进行中练习剩余秒数应为 -1，实际 %d", sec)
	}
	if sec := computePracticeRemainingSeconds(model.PracticeStatusFinished, nil, now); sec != 0 {
		t.Fatalf("已结束练习剩余秒数应为 0，实际 %d", sec)
	}
}
