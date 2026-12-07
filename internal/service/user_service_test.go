package service

import (
	"bytes"
	"testing"

	"exam-theory/internal/model"
	"exam-theory/internal/port"

	"github.com/xuri/excelize/v2"
)

func buildTestExcel(t *testing.T, rows [][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := f.GetSheetName(0)
	for rIdx, row := range rows {
		for cIdx, val := range row {
			cell, err := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
			if err != nil {
				t.Fatalf("坐标转换失败: %v", err)
			}
			if err := f.SetCellValue(sheet, cell, val); err != nil {
				t.Fatalf("写入单元格失败: %v", err)
			}
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatalf("导出测试 Excel 失败: %v", err)
	}
	return buf.Bytes()
}

func TestParseUserImportExcel_Success(t *testing.T) {
	data := buildTestExcel(t, [][]string{
		{"姓名*", "登录账号", "身份证号", "所属部门", "角色", "初始密码", "状态"},
		{"张三", "", "11010119900101123x", "一中队", "考生", "", ""},
		{"", "", "", "", "", "", ""}, // 空行应自动跳过
		{"李四", "lisi", "110101199001011240", "教研室", "考务教员", "abc12345", "停用"},
		{"王五", "wangwu", "", "司令部", "管理员", "", "正常"},
	})

	parsed, errs, err := parseUserImportExcel(data, "", true)
	if err != nil {
		t.Fatalf("预期解析成功，实际报错: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("预期无行级错误，实际: %+v", errs)
	}
	if len(parsed) != 3 {
		t.Fatalf("预期 3 条记录，实际 %d", len(parsed))
	}

	if parsed[0].account != "11010119900101123X" || parsed[0].identityNo != "11010119900101123X" || parsed[0].role != port.RoleExaminee || parsed[0].password != "01123X" || parsed[0].status != model.UserStatusActive {
		t.Errorf("第 1 条解析结果异常（期望默认账号为身份证号、密码为后 6 位 01123X）: %+v", parsed[0])
	}
	if parsed[1].role != port.RoleManager || parsed[1].status != model.UserStatusDisabled || parsed[1].password != "abc12345" {
		t.Errorf("第 2 条解析结果异常: %+v", parsed[1])
	}
	if parsed[2].role != port.RoleAdmin || parsed[2].password != "123456" {
		t.Errorf("第 3 条解析结果异常（无身份证号且未填密码期望兜底 123456）: %+v", parsed[2])
	}
}

func TestDefaultPasswordFromIdentity(t *testing.T) {
	if got, ok := defaultPasswordFromIdentity("11010119900101123x"); !ok || got != "01123X" {
		t.Errorf("期望 01123X, 实际 got=%q ok=%v", got, ok)
	}
	if _, ok := defaultPasswordFromIdentity("12345"); ok {
		t.Errorf("不足 6 位不应提取默认密码")
	}
}

func TestResolveImportDepts(t *testing.T) {
	depts := []model.Dept{
		{DeptID: "d1", ParentID: "", DeptName: "总队"},
		{DeptID: "d2", ParentID: "d1", DeptName: "一大队"},
		{DeptID: "d3", ParentID: "d2", DeptName: "一中队"},
		{DeptID: "d4", ParentID: "d1", DeptName: "二大队"},
		{DeptID: "d5", ParentID: "d4", DeptName: "一中队"}, // 与 d3 同名
		{DeptID: "d6", ParentID: "d1", DeptName: "教研室"}, // 唯一名称
	}

	parsed := []parsedImportUser{
		{row: 2, deptName: "总队/一大队/一中队"},
		{row: 3, deptName: "教研室"},
		{row: 4, deptName: "外部临时单位"},
	}
	errs := resolveImportDepts(parsed, depts)
	if len(errs) != 0 {
		t.Fatalf("预期无歧义错误，实际: %+v", errs)
	}
	if parsed[0].deptID != "d3" || parsed[0].deptName != "一中队" {
		t.Errorf("按全路径匹配失败: %+v", parsed[0])
	}
	if parsed[1].deptID != "d6" || parsed[1].deptName != "教研室" {
		t.Errorf("按唯一短名匹配失败: %+v", parsed[1])
	}
	if parsed[2].deptID != "" || parsed[2].deptName != "外部临时单位" {
		t.Errorf("未命中部门应保留原文本: %+v", parsed[2])
	}

	ambiguous := []parsedImportUser{{row: 5, deptName: "一中队"}}
	ambErrs := resolveImportDepts(ambiguous, depts)
	if len(ambErrs) != 1 || ambErrs[0].Row != 5 {
		t.Errorf("同名部门应触发歧义提示，实际: %+v", ambErrs)
	}
}

func TestBuildUserImportTemplateBytes(t *testing.T) {
	data, err := BuildUserImportTemplateBytes([]model.Dept{
		{DeptID: "d1", ParentID: "", DeptName: "总队"},
		{DeptID: "d2", ParentID: "d1", DeptName: "一大队"},
	})
	if err != nil {
		t.Fatalf("生成模板失败: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("读取生成的模板失败: %v", err)
	}
	defer func() { _ = f.Close() }()

	sheets := f.GetSheetList()
	if len(sheets) != 4 || sheets[0] != "模板数据" || sheets[1] != "示例数据" || sheets[2] != "填写说明" || sheets[3] != "部门参考" {
		t.Fatalf("模板工作表结构不符合预期: %+v", sheets)
	}
	refRows, _ := f.GetRows("部门参考")
	if len(refRows) < 3 || refRows[2][1] != "总队/一大队" {
		t.Errorf("部门参考页内容异常: %+v", refRows)
	}
}

func TestParseUserImportExcel_ValidationErrors(t *testing.T) {
	data := buildTestExcel(t, [][]string{
		{"姓名", "账号", "证件号", "角色", "密码", "状态"},
		{"张三", "u1", "id001", "考生", "123456", "正常"},
		{"李四", "u1", "ID001", "管理员", "123", "未知"},
		{"", "", "", "非法角色", "123456", "正常"},
	})

	parsed, errs, err := parseUserImportExcel(data, "123456", false)
	if err != nil {
		t.Fatalf("预期返回行级错误而非结构错误: %v", err)
	}
	if len(parsed) != 1 {
		t.Fatalf("预期 1 条有效记录，实际 %d", len(parsed))
	}
	if len(errs) != 2 {
		t.Fatalf("预期 2 条行级错误，实际 %d: %+v", len(errs), errs)
	}
	if errs[0].Row != 3 || errs[1].Row != 4 {
		t.Errorf("错误行号不符合预期: %+v", errs)
	}
}

func TestSanitizeFileTip(t *testing.T) {
	cases := map[string]string{
		"":              "common",
		"  ":            "common",
		"question":      "question",
		"../etc/passwd": "etcpasswd",
		"img_2026-01":   "img_2026-01",
		"///...":        "common",
	}
	for input, want := range cases {
		if got := sanitizeFileTip(input); got != want {
			t.Errorf("sanitizeFileTip(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	if err := validatePassword("密码", "      "); err == nil {
		t.Errorf("纯空格密码应被拦截")
	}
	if err := validatePassword("密码", "12345"); err == nil {
		t.Errorf("少于 6 位密码应被拦截")
	}
	// 25 个中文字符 = 75 字节 > bcrypt 72 字节上限
	if err := validatePassword("密码", "密码测试一二三四五六七八九十甲乙丙丁戊己庚辛壬癸子"); err == nil {
		t.Errorf("超过 bcrypt 72 字节上限的中文密码应被拦截")
	}
	if err := validatePassword("密码", "Abc12345!"); err != nil {
		t.Errorf("合法密码不应报错: %v", err)
	}
}
