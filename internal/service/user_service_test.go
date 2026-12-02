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
		{"张三", "zhangsan", "11010119900101123x", "一中队", "考生", "", ""},
		{"", "", "", "", "", "", ""}, // 空行应自动跳过
		{"李四", "lisi", "110101199001011240", "教研室", "考务教员", "abc12345", "停用"},
		{"王五", "wangwu", "", "司令部", "管理员", "admin123", "正常"},
	})

	parsed, errs, err := parseUserImportExcel(data, "123456", true)
	if err != nil {
		t.Fatalf("预期解析成功，实际报错: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("预期无行级错误，实际: %+v", errs)
	}
	if len(parsed) != 3 {
		t.Fatalf("预期 3 条记录，实际 %d", len(parsed))
	}

	if parsed[0].identityNo != "11010119900101123X" || parsed[0].role != port.RoleExaminee || parsed[0].password != "123456" || parsed[0].status != model.UserStatusActive {
		t.Errorf("第 1 条解析结果异常: %+v", parsed[0])
	}
	if parsed[1].role != port.RoleManager || parsed[1].status != model.UserStatusDisabled || parsed[1].password != "abc12345" {
		t.Errorf("第 2 条解析结果异常: %+v", parsed[1])
	}
	if parsed[2].role != port.RoleAdmin {
		t.Errorf("第 3 条解析结果异常: %+v", parsed[2])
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
