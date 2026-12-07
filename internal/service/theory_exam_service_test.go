package service

import (
	"bytes"
	"encoding/json"
	"image/png"
	"strings"
	"testing"
	"time"

	"exam-theory/internal/model"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

func TestValidateExamSaveInput(t *testing.T) {
	paperID := uuid.NewString()
	openFalse := false

	// 1. 合法新增入参（默认 whitelist）
	v, err := validateExamSaveInput(ExamSaveInput{
		Title:       "2026年第一季度理论考核",
		Description: "请携带证件准时参加",
		PaperID:     paperID,
		StartAt:     "2026-04-01 09:00:00",
		EndAt:       "2026-04-01 11:00:00",
		IsOpen:      &openFalse,
	}, false)
	if err != nil {
		t.Fatalf("合法考核入参校验失败: %v", err)
	}
	if v.AccessMode != model.AccessModeWhitelist {
		t.Fatalf("默认准入模式应为 whitelist，实际: %s", v.AccessMode)
	}
	if v.StartAt == nil || v.EndAt == nil || !v.EndAt.After(*v.StartAt) {
		t.Fatalf("时间窗解析异常: start=%v end=%v", v.StartAt, v.EndAt)
	}
	if v.IsOpen == nil || *v.IsOpen != false {
		t.Fatalf("IsOpen 指针值应保留 false")
	}

	// 2. 编辑时缺少 exam_id 应拦截
	if _, err := validateExamSaveInput(ExamSaveInput{
		Title:   "编辑考核",
		PaperID: paperID,
	}, true); err == nil || !strings.Contains(err.Error(), "考核场次 ID") {
		t.Fatalf("预期拦截缺少 exam_id 错误，实际: %v", err)
	}

	// 3. 截止时间早于或等于开始时间应拦截
	if _, err := validateExamSaveInput(ExamSaveInput{
		Title:   "时间倒挂考核",
		PaperID: paperID,
		StartAt: "2026-04-01 11:00:00",
		EndAt:   "2026-04-01 09:00:00",
	}, false); err == nil || !strings.Contains(err.Error(), "晚于开始时间") {
		t.Fatalf("预期拦截时间窗倒挂错误，实际: %v", err)
	}

	// 4. 非法准入模式应拦截
	if _, err := validateExamSaveInput(ExamSaveInput{
		Title:      "非法准入模式",
		PaperID:    paperID,
		AccessMode: "invalid_mode",
	}, false); err == nil || !strings.Contains(err.Error(), "准入模式") {
		t.Fatalf("预期拦截非法准入模式错误，实际: %v", err)
	}

	// 5. 非法时间格式应拦截
	if _, err := validateExamSaveInput(ExamSaveInput{
		Title:   "非法时间格式",
		PaperID: paperID,
		StartAt: "2026/04/01",
	}, false); err == nil || !strings.Contains(err.Error(), "格式错误") {
		t.Fatalf("预期拦截非法时间格式错误，实际: %v", err)
	}
}

func TestGenerateEntryCodeAndQRCode(t *testing.T) {
	seen := make(map[string]struct{}, 20)
	for i := 0; i < 20; i++ {
		code, err := generateEntryCode(entryCodeLength)
		if err != nil {
			t.Fatalf("生成短码失败: %v", err)
		}
		if len(code) != entryCodeLength {
			t.Fatalf("短码长度应为 %d，实际 %d", entryCodeLength, len(code))
		}
		for _, ch := range code {
			if !strings.ContainsRune(entryCodeAlphabet, ch) {
				t.Fatalf("短码包含非法字符 %q: %s", ch, code)
			}
		}
		seen[code] = struct{}{}
	}
	if len(seen) < 18 {
		t.Fatalf("随机短码重复率异常，20 次仅生成 %d 个不同值", len(seen))
	}

	svc := &TheoryExamService{publicBaseURL: "https://exam.example.com"}
	if got := svc.resolveExamJoinURL("", "http://127.0.0.1:9100", "", "ABCD2345EFGH"); got != "https://exam.example.com/exam/join?entry_code=ABCD2345EFGH" {
		t.Fatalf("默认配置 URL 拼接异常: %s", got)
	}
	if got := svc.resolveExamJoinURL("https://custom.example.com/", "http://127.0.0.1:9100", "/debug", "abcd2345efgh"); got != "https://custom.example.com/debug?entry_code=ABCD2345EFGH" {
		t.Fatalf("入参 base_url 与 join_path 覆盖异常: %s", got)
	}

	pngBytes, err := encodeQRCodePNG("https://exam.example.com/exam/join?entry_code=ABCD2345EFGH", 256)
	if err != nil {
		t.Fatalf("生成二维码 PNG 失败: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("解码二维码 PNG 失败: %v", err)
	}
	if img.Bounds().Dx() != 256 || img.Bounds().Dy() != 256 {
		t.Fatalf("二维码尺寸应为 256x256，实际 %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
}

func TestParseExamPaperSummary(t *testing.T) {
	pid := uuid.New()
	bid := uuid.New()
	q1 := uuid.New()
	def := theory.Paper{
		PaperID:         pid,
		Name:            "安全规程固定卷",
		Detail:          "年度考核",
		BankID:          bid,
		TotalScore:      100,
		GradeScale:      theory.ScaleFour,
		ExcellentScore:  90,
		GoodScore:       80,
		PassScore:       60,
		DurationSeconds: 3600,
		Mode:            theory.ModeFixed,
		Questions:       []theory.PaperQuestion{{QuestionID: q1, Score: 100, Sort: 1}},
		FrozenQuestions: []theory.FrozenQuestion{{QuestionID: q1, Type: theory.TypeJudge, Stem: "测试题干"}},
	}
	raw, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("序列化快照失败: %v", err)
	}

	summary := parseExamPaperSummary(pid.String(), string(raw))
	if summary.PaperName != "安全规程固定卷" || summary.QuestionCount != 1 || summary.FrozenQuestionCount != 1 {
		t.Fatalf("解析冻结试卷摘要异常: %+v", summary)
	}
	if summary.GradeScaleName != "四级制" || summary.PaperModeName != "固定试题" {
		t.Fatalf("摘要中文名异常: %+v", summary)
	}
}

func TestParticipantImportTemplateAndParse(t *testing.T) {
	// 1. 生成模板并验证可直接被解析器无错读取
	tplBytes, err := BuildParticipantImportTemplate()
	if err != nil {
		t.Fatalf("生成考生名单导入模板失败: %v", err)
	}
	parsed, rowErrors, err := parseParticipantImportExcel(tplBytes)
	if err != nil {
		t.Fatalf("解析生成的导入模板失败: %v", err)
	}
	if len(rowErrors) != 0 || len(parsed) != 2 {
		t.Fatalf("模板示例数据应解析出 2 条无错记录，实际 parsed=%d errors=%+v", len(parsed), rowErrors)
	}
	if parsed[0].userName != "张三" || parsed[0].identityNo != "110101199001011234" || parsed[0].userCode != "2026001" {
		t.Fatalf("模板首行解析字段异常: %+v", parsed[0])
	}

	// 2. 构造含重复证件号与缺必填字段的 Excel，验证逐行错误收集
	f := excelize.NewFile()
	sheet := f.GetSheetName(0)
	_ = f.SetSheetRow(sheet, "A1", &[]string{"姓名*", "证件号*", "考号", "部门"})
	_ = f.SetSheetRow(sheet, "A2", &[]string{"王五", "11010119950101123x", "K001", "一队"})
	_ = f.SetSheetRow(sheet, "A3", &[]string{"赵六", "11010119950101123X", "K002", "二队"}) // 大小写不同但证件号重复
	_ = f.SetSheetRow(sheet, "A4", &[]string{"", "110101199601019999", "", ""})             // 缺姓名
	buf, err := f.WriteToBuffer()
	_ = f.Close()
	if err != nil {
		t.Fatalf("构造测试 Excel 失败: %v", err)
	}

	parsed2, rowErrors2, err := parseParticipantImportExcel(buf.Bytes())
	if err != nil {
		t.Fatalf("解析测试 Excel 异常: %v", err)
	}
	if len(parsed2) != 1 || parsed2[0].identityNo != "11010119950101123X" {
		t.Fatalf("合法行应自动转大写，实际: %+v", parsed2)
	}
	if len(rowErrors2) != 2 {
		t.Fatalf("预期收集 2 条行错误，实际: %+v", rowErrors2)
	}
	if rowErrors2[0].Row != 3 || !strings.Contains(rowErrors2[0].Reason, "重复") {
		t.Fatalf("第 3 行应报证件号重复，实际: %+v", rowErrors2[0])
	}
	if rowErrors2[1].Row != 4 || !strings.Contains(rowErrors2[1].Reason, "姓名不能为空") {
		t.Fatalf("第 4 行应报姓名不能为空，实际: %+v", rowErrors2[1])
	}
}

func TestResolveExamOpenOnCreateAndUpdate(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)
	past := now.Add(-30 * time.Minute)
	future := now.Add(30 * time.Minute)
	later := now.Add(2 * time.Hour)
	expired := now.Add(-5 * time.Minute)
	bFalse := false
	bTrue := true

	// 1. 不填开始时间且未显式指定 -> 默认开放，无需自动开放
	if open, done := resolveExamOpenOnCreate(nil, nil, nil, now); !open || !done {
		t.Fatalf("不限开始时间应默认开放且 done=true，实际 open=%v done=%v", open, done)
	}
	// 2. 开始时间已到（未截止）且未显式指定 -> 默认开放
	if open, done := resolveExamOpenOnCreate(&past, &later, nil, now); !open || !done {
		t.Fatalf("已到开始时间应默认开放且 done=true，实际 open=%v done=%v", open, done)
	}
	// 3. 开始时间在未来且未显式指定 -> 默认暂不开放，等待后台到点自动开放
	if open, done := resolveExamOpenOnCreate(&future, &later, nil, now); open || done {
		t.Fatalf("未到开始时间应暂不开放且 done=false，实际 open=%v done=%v", open, done)
	}
	// 4. 已过截止时间且未显式指定 -> 默认关闭且不再自动开放
	if open, done := resolveExamOpenOnCreate(&past, &expired, nil, now); open || !done {
		t.Fatalf("已过截止时间应关闭且 done=true，实际 open=%v done=%v", open, done)
	}
	// 5. 开始时间在未来但显式传 false -> 仍允许到点自动开放
	if open, done := resolveExamOpenOnCreate(&future, &later, &bFalse, now); open || done {
		t.Fatalf("未来开始时间显式 false 应等待自动开放，实际 open=%v done=%v", open, done)
	}
	// 6. 开始时间已到但显式传 false -> 尊重考务手动关闭，不自动重新打开
	if open, done := resolveExamOpenOnCreate(&past, &later, &bFalse, now); open || !done {
		t.Fatalf("已开始但显式关闭应标记 done=true，实际 open=%v done=%v", open, done)
	}
	// 7. 编辑时将未开放考核的开始时间改为未来 -> 重新纳入自动开放队列
	exam := &model.Exam{IsOpen: false, AutoOpenDone: true, StartAt: &past}
	if open, done := resolveExamOpenOnUpdate(exam, &future, &later, nil, now); open || done {
		t.Fatalf("改期至未来应重置 done=false，实际 open=%v done=%v", open, done)
	}
	// 8. 编辑时显式打开 -> 立即开放且 done=true
	if open, done := resolveExamOpenOnUpdate(exam, &future, &later, &bTrue, now); !open || !done {
		t.Fatalf("显式打开应为 open=true done=true，实际 open=%v done=%v", open, done)
	}
	// 9. 编辑时将原未来开始时间清空（改为不限开始时间）且未截止 -> 自动开放且 done=true
	futureExam := &model.Exam{IsOpen: false, AutoOpenDone: false, StartAt: &future}
	if open, done := resolveExamOpenOnUpdate(futureExam, nil, &later, nil, now); !open || !done {
		t.Fatalf("清空未来开始时间且未截止应自动开放，实际 open=%v done=%v", open, done)
	}
}

func TestSanitizeBaseURLAndJoinRoute(t *testing.T) {
	if got := sanitizeBaseURL("http://192.168.10.20:9100/"); got != "http://192.168.10.20:9100" {
		t.Errorf("内网 http IP+端口地址应放行，实际 %q", got)
	}
	if got := sanitizeBaseURL("javascript:alert(1)"); got != "" {
		t.Errorf("javascript 伪协议应被过滤，实际 %q", got)
	}
	if got := examJoinPathWithRoute("//evil.com/exam", "abc"); got != "/evil.com/exam?entry_code=ABC" {
		t.Errorf("协议相对路径 // 前缀应被规范化，实际 %q", got)
	}
}
