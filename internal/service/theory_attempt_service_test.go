package service

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"exam-theory/internal/model"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

func TestComputeAttemptDeadline(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)
	endLater := now.Add(2 * time.Hour)
	endEarlier := now.Add(20 * time.Minute)

	// 1. 不限时且不限截止 -> nil
	if d := computeAttemptDeadline(now, 0, nil); d != nil {
		t.Fatalf("不限时且无场次截止应返回 nil，实际 %v", d)
	}
	// 2. 限时 60 分钟且场次截止在 2 小时后 -> 取 now + 60m
	d := computeAttemptDeadline(now, 3600, &endLater)
	if d == nil || !d.Equal(now.Add(time.Hour)) {
		t.Fatalf("应取试卷限时 60 分钟，实际 %v", d)
	}
	// 3. 限时 60 分钟但场次 20 分钟后截止 -> 取较早的场次截止时间
	d2 := computeAttemptDeadline(now, 3600, &endEarlier)
	if d2 == nil || !d2.Equal(endEarlier) {
		t.Fatalf("应受场次截止时间截断，实际 %v", d2)
	}
}

func TestDrawAndGradeAttemptQuestions(t *testing.T) {
	q1 := uuid.New()
	q2 := uuid.New()
	q3 := uuid.New()

	def := theory.Paper{
		PaperID:         uuid.New(),
		Name:            "安全法规测试卷",
		BankID:          uuid.New(),
		TotalScore:      100,
		GradeScale:      theory.ScaleFour,
		ExcellentScore:  90,
		GoodScore:       80,
		PassScore:       60,
		DurationSeconds: 1800,
		Mode:            theory.ModeFixed,
		Questions: []theory.PaperQuestion{
			{QuestionID: q1, Score: 30, Sort: 1},
			{QuestionID: q2, Score: 30, Sort: 2},
			{QuestionID: q3, Score: 40, Sort: 3},
		},
		FrozenQuestions: []theory.FrozenQuestion{
			{
				QuestionID: q1,
				Type:       theory.TypeJudge,
				Stem:       "安全第一是否正确",
				Options:    []theory.Option{{Key: "A", Text: "正确"}, {Key: "B", Text: "错误"}},
				Answer:     theory.Answer{Choices: []string{"A"}},
				Analysis:   "常识题",
			},
			{
				QuestionID: q2,
				Type:       theory.TypeMulti,
				Stem:       "多选题示例",
				Options:    []theory.Option{{Key: "A", Text: "甲"}, {Key: "B", Text: "乙"}, {Key: "C", Text: "丙"}},
				Answer:     theory.Answer{Choices: []string{"A", "B"}},
				Analysis:   "选 AB",
			},
			{
				QuestionID: q3,
				Type:       theory.TypeFill,
				Stem:       "灭火器使用口诀：{1}、{2}",
				Answer:     theory.Answer{Blanks: [][]string{{"提"}, {"拔"}}},
				Analysis:   "一提二拔",
			},
		},
	}

	attemptID := uuid.NewString()
	rows, err := drawAttemptQuestions(def, attemptID)
	if err != nil {
		t.Fatalf("固定卷抽题失败: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("应生成 3 道答卷题，实际 %d", len(rows))
	}

	// 验证进行中不暴露答案与解析
	hiddenDTO := buildAttemptQuestionDTO(rows[0], false)
	if hiddenDTO.Answer != nil || hiddenDTO.AnswerText != "" || hiddenDTO.Analysis != "" {
		t.Fatalf("进行中不应返回答案或解析: %+v", hiddenDTO)
	}

	// 模拟作答：第 1 题答对、第 2 题漏选答错、第 3 题答对
	ua1, _ := json.Marshal(theory.UserAnswer{Choices: []string{"A"}})
	ua2, _ := json.Marshal(theory.UserAnswer{Choices: []string{"A"}})
	ua3, _ := json.Marshal(theory.UserAnswer{Blanks: []string{" 提 ", "拔"}})
	s1, s2, s3 := string(ua1), string(ua2), string(ua3)
	rows[0].UserAnswer = &s1
	rows[1].UserAnswer = &s2
	rows[2].UserAnswer = &s3

	patches, totalScore, correctCount, err := gradeAttemptQuestions(rows)
	if err != nil {
		t.Fatalf("判分失败: %v", err)
	}
	if len(patches) != 3 {
		t.Fatalf("应返回 3 条判分补丁，实际 %d", len(patches))
	}
	if correctCount != 2 || totalScore != 70 {
		t.Fatalf("判分结果应为 2 题对 / 70 分，实际 correct=%d score=%v", correctCount, totalScore)
	}
	if level := theory.Level(def, totalScore); level != "pass" {
		t.Fatalf("70 分在四级制中应为 pass，实际 %s", level)
	}

	// 交卷后展示标准答案与解析
	revealedDTO := buildAttemptQuestionDTO(rows[0], true)
	if revealedDTO.Answer == nil || revealedDTO.Analysis != "常识题" {
		t.Fatalf("交卷后应展示标准答案与解析: %+v", revealedDTO)
	}
}

func TestBuildStudentExamItemStates(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)
	future := now.Add(time.Hour)
	past := now.Add(-time.Hour)
	deadline := now.Add(15 * time.Minute)
	score := 88.5

	baseExam := model.Exam{
		ExamID:     uuid.NewString(),
		Title:      "季度考核",
		EntryCode:  "ABCD2345EFGH",
		AccessMode: model.AccessModeWhitelist,
		IsOpen:     true,
	}
	p := model.ExamParticipant{ParticipantID: uuid.NewString()}

	// 1. 待开考
	item := buildStudentExamItem(baseExam, p, nil, now)
	if item.ExamState != "ready" || !item.CanStart {
		t.Fatalf("应为 ready 可开考，实际 state=%s canStart=%v", item.ExamState, item.CanStart)
	}

	// 2. 未开始
	futureExam := baseExam
	futureExam.StartAt = &future
	item2 := buildStudentExamItem(futureExam, p, nil, now)
	if item2.ExamState != "not_started" || item2.CanStart {
		t.Fatalf("应为 not_started，实际 state=%s", item2.ExamState)
	}

	// 3. 已截止
	endedExam := baseExam
	endedExam.EndAt = &past
	item3 := buildStudentExamItem(endedExam, p, nil, now)
	if item3.ExamState != "ended" || item3.CanStart {
		t.Fatalf("应为 ended，实际 state=%s", item3.ExamState)
	}

	// 4. 进行中
	runningAttempt := &model.Attempt{
		AttemptID:  uuid.NewString(),
		Status:     model.AttemptStatusRunning,
		StartAt:    now.Add(-5 * time.Minute),
		DeadlineAt: &deadline,
	}
	item4 := buildStudentExamItem(baseExam, p, runningAttempt, now)
	if item4.ExamState != "running" || item4.RemainingSeconds != 900 {
		t.Fatalf("应为 running 且剩余 900 秒，实际 state=%s rem=%d", item4.ExamState, item4.RemainingSeconds)
	}

	// 5. 已交卷
	submittedAttempt := &model.Attempt{
		AttemptID:  uuid.NewString(),
		Status:     model.AttemptStatusSubmitted,
		SubmitType: model.SubmitTypeSelf,
		Score:      &score,
		LevelCode:  "good",
	}
	item5 := buildStudentExamItem(baseExam, p, submittedAttempt, now)
	if item5.ExamState != "submitted" || item5.LevelName != "良好" || item5.Score == nil || *item5.Score != 88.5 {
		t.Fatalf("已交卷状态组装异常: %+v", item5)
	}
}

func TestBuildRecordExportExcelBytes(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 30, 0, 0, time.Local)
	score := 92.5
	rows := []repo.AttemptRecordRow{
		{
			AttemptID:  uuid.NewString(),
			ExamTitle:  "2026安全考核",
			UserName:   "张三",
			IdentityNo: "110101199001011234",
			UserCode:   "2026001",
			DeptName:   "一中队",
			Status:     model.AttemptStatusSubmitted,
			TotalScore: 100,
			StartAt:    now.Add(-20 * time.Minute),
			SubmitAt:   &now,
			SubmitType: model.SubmitTypeSelf,
			Score:      &score,
			LevelCode:  "excellent",
		},
	}

	data, err := buildRecordExportExcelBytes(rows)
	if err != nil {
		t.Fatalf("导出成绩单失败: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("解析导出的成绩单 Excel 失败: %v", err)
	}
	defer func() { _ = f.Close() }()

	sheetRows, err := f.GetRows("成绩单")
	if err != nil || len(sheetRows) != 2 {
		t.Fatalf("成绩单应包含表头与 1 行数据，实际 rows=%d err=%v", len(sheetRows), err)
	}
	if sheetRows[1][3] != "张三" || sheetRows[1][9] != "92.5" || sheetRows[1][11] != "优秀" {
		t.Fatalf("导出数据内容异常: %+v", sheetRows[1])
	}
}

func TestBuildCompactPaperSnapshot_StripsFrozenPool(t *testing.T) {
	def := theory.Paper{
		PaperID:         uuid.New(),
		Name:            "大型随机卷",
		BankID:          uuid.New(),
		TotalScore:      100,
		GradeScale:      theory.ScaleFour,
		ExcellentScore:  90,
		GoodScore:       80,
		PassScore:       60,
		DurationSeconds: 3600,
		Mode:            theory.ModeRandom,
		Questions:       []theory.PaperQuestion{{QuestionID: uuid.New(), Score: 10, Sort: 1}},
		Rules:           []theory.Rule{{PickCount: 10, ScoreEach: 10, Sort: 1}},
		FrozenQuestions: []theory.FrozenQuestion{
			{QuestionID: uuid.New(), Type: theory.TypeSingle, Stem: "非常长的题干内容", Analysis: "解析"},
		},
	}

	raw, err := buildCompactPaperSnapshot(def)
	if err != nil {
		t.Fatalf("生成精简快照失败: %v", err)
	}
	var parsed theory.Paper
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("反序列化精简快照失败: %v", err)
	}
	if parsed.Name != "大型随机卷" || parsed.PassScore != 60 || parsed.ExcellentScore != 90 || parsed.TotalScore != 100 {
		t.Fatalf("精简快照丢失了必要元数据: %+v", parsed)
	}
	if len(parsed.FrozenQuestions) != 0 || len(parsed.Questions) != 0 || len(parsed.Rules) != 0 {
		t.Fatalf("精简快照应剥离 FrozenQuestions/Questions/Rules，实际 %+v", parsed)
	}
}

func TestGradeAttemptQuestions_RejectsCorruptJSON(t *testing.T) {
	rows := []model.AttemptQuestion{
		{
			ID:             uuid.NewString(),
			QuestionSort:   1,
			QuestionType:   int16(theory.TypeSingle),
			QuestionAnswer: "{invalid-json",
			Score:          10,
		},
	}
	if _, _, _, err := gradeAttemptQuestions(rows); err == nil {
		t.Fatalf("标准答案 JSON 损坏时必须返回错误，不可静默判 0 分")
	}
}

func TestSanitizeExcelFormulaAndFileName(t *testing.T) {
	if got := sanitizeExcelFormulaCell("=SUM(A1:A2)"); got != "'=SUM(A1:A2)" {
		t.Errorf("公式开头应前置单引号，实际 %q", got)
	}
	if got := sanitizeExcelFormulaCell("+12345"); got != "'+12345" {
		t.Errorf("+ 开头应前置单引号，实际 %q", got)
	}
	if got := sanitizeExcelFormulaCell("张三"); got != "张三" {
		t.Errorf("普通文本不应被修改，实际 %q", got)
	}
	if got := sanitizeExportFileName("2026/安全:考核*第1期\n"); got != "2026_安全_考核_第1期" {
		t.Errorf("非法文件名字符清洗异常，实际 %q", got)
	}
}
