package service

import (
	"bytes"
	"testing"

	"exam-theory/internal/model"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/xuri/excelize/v2"
)

func TestGetTheoryMeta(t *testing.T) {
	meta := GetTheoryMeta()
	if len(meta.QuestionTypes) != 4 {
		t.Fatalf("预期 4 种题型，实际 %d", len(meta.QuestionTypes))
	}
	if len(meta.GradeScales) != 2 || len(meta.PaperModes) != 2 {
		t.Fatalf("评定制或组卷模式字典项数量异常: %+v", meta)
	}
	if len(meta.AttemptStatus) != 3 || len(meta.SubmitTypes) != 3 {
		t.Fatalf("答卷状态或交卷方式字典项数量异常: %+v", meta)
	}
}

func TestAggregateBankStats(t *testing.T) {
	k1 := "k-1"
	k2 := "k-2"
	knowledges := []model.Knowledge{
		{KnowledgeID: k1, KnowledgeName: "安全基础", KnowledgeSort: 1},
		{KnowledgeID: k2, KnowledgeName: "应急处置", KnowledgeSort: 2},
	}
	rows := []repo.QuestionStatRow{
		{QuestionType: theory.TypeJudge, KnowledgeID: &k1, DefaultScore: 1},
		{QuestionType: theory.TypeSingle, KnowledgeID: &k1, DefaultScore: 2},
		{QuestionType: theory.TypeSingle, KnowledgeID: nil, DefaultScore: 2},
		{QuestionType: theory.TypeMulti, KnowledgeID: &k2, DefaultScore: 3},
	}

	typeCounts, knowledgeCounts, scoreCounts, typeScoreCounts := aggregateBankStats(rows, knowledges)
	if len(typeCounts) != 3 {
		t.Fatalf("预期 3 种题型统计，实际 %d: %+v", len(typeCounts), typeCounts)
	}
	if len(knowledgeCounts) != 3 {
		t.Fatalf("预期 3 项知识点统计（含未分类），实际 %d: %+v", len(knowledgeCounts), knowledgeCounts)
	}
	if knowledgeCounts[2].KnowledgeID != nil || knowledgeCounts[2].Name != "未分类" || knowledgeCounts[2].Count != 1 {
		t.Fatalf("未分类统计异常: %+v", knowledgeCounts[2])
	}
	if len(scoreCounts) != 3 {
		t.Fatalf("预期 3 档分值统计，实际 %d: %+v", len(scoreCounts), scoreCounts)
	}
	if len(typeScoreCounts) != 3 {
		t.Fatalf("预期 3 项题型分值组合统计，实际 %d: %+v", len(typeScoreCounts), typeScoreCounts)
	}
}

func TestParseTheoryImportExcelSuccessAndErrors(t *testing.T) {
	// 1. 验证标准模板本身可正常生成。
	tplBytes, err := BuildQuestionImportTemplateBytes()
	if err != nil {
		t.Fatalf("生成题库导入模板失败: %v", err)
	}
	if len(tplBytes) == 0 {
		t.Fatalf("生成的题库导入模板为空")
	}

	// 2. 构造包含 4 种题型与“未分类”的合法表格。
	f := excelize.NewFile()
	sheet := f.GetSheetName(0)
	_ = f.SetSheetName(sheet, "模板数据")
	sheet = "模板数据"
	for i, h := range theory.ImportHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
	}
	validRows := [][]string{
		{"判断题", "安全第一。", "", "", "", "", "正确", "", "安全基础", "1", "解析1"},
		{"单选题", "1+1=?", "1", "2", "3", "4", "B", "", "数学", "2", "解析2"},
		{"多选题", "偶数是？", "2", "3", "4", "5", "A&C", "", "未分类", "3", "解析3"},
		{"填空题", "我国首都是{1}。", "", "", "", "", "北京|北京市", "", "", "2.5", "解析4"},
	}
	for idx, row := range validRows {
		for cIdx, val := range row {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, idx+2)
			_ = f.SetCellValue(sheet, cell, val)
		}
	}
	var okBuf bytes.Buffer
	if err := f.Write(&okBuf); err != nil {
		t.Fatalf("写入测试 Excel 失败: %v", err)
	}
	_ = f.Close()

	items, problems, err := parseTheoryImportExcel(bytes.NewReader(okBuf.Bytes()))
	if err != nil {
		t.Fatalf("解析合法导入表格失败: %v", err)
	}
	if len(problems) != 0 {
		t.Fatalf("预期无错误行，实际: %+v", problems)
	}
	if len(items) != 4 {
		t.Fatalf("预期解析 4 道试题，实际 %d", len(items))
	}
	if items[2].Knowledge != "" {
		t.Errorf("导入中的“未分类”应归一为空串，实际 %q", items[2].Knowledge)
	}

	// 3. 构造包含多处错误的表格，验证整表收集逐行原因。
	bad := excelize.NewFile()
	badSheet := bad.GetSheetName(0)
	for i, h := range theory.ImportHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = bad.SetCellValue(badSheet, cell, h)
	}
	badRows := [][]string{
		{"单选题", "缺少答案的题", "选项1", "选项2", "", "", "", "", "", "2", ""},
		{"判断题", "图片列填了文本", "", "", "", "", "对", "http://example.com/a.png", "", "1", ""},
	}
	for idx, row := range badRows {
		for cIdx, val := range row {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, idx+2)
			_ = bad.SetCellValue(badSheet, cell, val)
		}
	}
	var badBuf bytes.Buffer
	if err := bad.Write(&badBuf); err != nil {
		t.Fatalf("写入错误测试 Excel 失败: %v", err)
	}
	_ = bad.Close()

	_, badProblems, err := parseTheoryImportExcel(bytes.NewReader(badBuf.Bytes()))
	if err != nil {
		t.Fatalf("预期返回逐行错误列表而非顶层错误，实际: %v", err)
	}
	if len(badProblems) != 2 {
		t.Fatalf("预期收集到 2 行错误，实际 %d: %+v", len(badProblems), badProblems)
	}
}

func TestValidateKnowledgeNameReserved(t *testing.T) {
	if _, err := validateKnowledgeName("未分类"); err == nil {
		t.Fatalf("预期禁止使用保留名称“未分类”")
	}
	if name, err := validateKnowledgeName("  安全生产  "); err != nil || name != "安全生产" {
		t.Fatalf("正常知识点名称校验异常: name=%q, err=%v", name, err)
	}
}
