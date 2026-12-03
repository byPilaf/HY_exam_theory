package service

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"exam-theory/internal/model"

	"github.com/xuri/excelize/v2"
)

// resolveImportDepts 根据部门树为导入人员自动匹配 dept_id。
// 优先按完整层级路径（如 "总队/一大队/一中队"）匹配，其次按整棵树内唯一的部门名匹配；
// 若存在同名歧义则返回逐行提示；若系统中无对应部门则保留纯文本 dept_name。
func resolveImportDepts(parsed []parsedImportUser, allDepts []model.Dept) []ImportUserRowError {
	if len(parsed) == 0 || len(allDepts) == 0 {
		return nil
	}
	tree := buildDeptTree(allDepts)
	byFullPath := make(map[string]*DeptTreeNode, len(allDepts))
	byShortName := make(map[string][]*DeptTreeNode, len(allDepts))

	var walk func(nodes []*DeptTreeNode)
	walk = func(nodes []*DeptTreeNode) {
		for _, n := range nodes {
			byFullPath[normalizeDeptPath(n.DeptNameAll)] = n
			byShortName[strings.TrimSpace(n.DeptName)] = append(byShortName[strings.TrimSpace(n.DeptName)], n)
			walk(n.Children)
		}
	}
	walk(tree)

	errs := make([]ImportUserRowError, 0)
	for i := range parsed {
		raw := strings.TrimSpace(parsed[i].deptName)
		if raw == "" {
			continue
		}
		norm := normalizeDeptPath(raw)
		if node, ok := byFullPath[norm]; ok {
			parsed[i].deptID = node.DeptID
			parsed[i].deptName = node.DeptName
			continue
		}
		if matches := byShortName[raw]; len(matches) == 1 {
			parsed[i].deptID = matches[0].DeptID
			parsed[i].deptName = matches[0].DeptName
			continue
		} else if len(matches) > 1 {
			candidates := make([]string, 0, len(matches))
			for _, m := range matches {
				candidates = append(candidates, m.DeptNameAll)
			}
			errs = append(errs, ImportUserRowError{
				Row:    parsed[i].row,
				Reason: fmt.Sprintf("部门名称 %q 存在重名，请填写完整路径（如：%s）", raw, strings.Join(candidates, " 或 ")),
			})
		}
	}
	return errs
}

func normalizeDeptPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	parts := strings.Split(p, "/")
	cleaned := make([]string, 0, len(parts))
	for _, seg := range parts {
		if s := strings.TrimSpace(seg); s != "" {
			cleaned = append(cleaned, s)
		}
	}
	return strings.Join(cleaned, "/")
}

// BuildImportTemplate 动态生成人员批量导入 Excel 模板（贴近原项目多 Sheet 风格，含当前系统部门参考）。
func (s *UserService) BuildImportTemplate(ctx context.Context) ([]byte, error) {
	var allDepts []model.Dept
	if s.depts != nil {
		list, err := s.depts.ListAll(ctx)
		if err != nil {
			return nil, WrapBizError("读取部门参考列表失败", err)
		}
		allDepts = list
	}
	return BuildUserImportTemplateBytes(allDepts)
}

// BuildUserImportTemplateBytes 根据传入部门列表构建人员导入 Excel 模板字节流。
func BuildUserImportTemplateBytes(allDepts []model.Dept) ([]byte, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	headers := []string{"姓名*", "身份证号", "登录账号", "所属部门", "人员角色", "初始密码", "状态"}
	colWidths := map[string]float64{
		"A": 14, "B": 24, "C": 20, "D": 28, "E": 14, "F": 16, "G": 10,
	}

	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#1F2937"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E5EEF9"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#CBD5E1", Style: 1},
			{Type: "right", Color: "#CBD5E1", Style: 1},
			{Type: "top", Color: "#CBD5E1", Style: 1},
			{Type: "bottom", Color: "#CBD5E1", Style: 1},
		},
	})
	textStyle, _ := f.NewStyle(&excelize.Style{
		NumFmt: 49, // 文本格式（@），防止 18 位身份证号变成科学计数法
	})
	titleStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Size: 13, Color: "#111827"},
	})

	// Sheet 1: 模板数据（仅保留表头，方便直接填报）
	defaultSheet := f.GetSheetName(0)
	_ = f.SetSheetName(defaultSheet, "模板数据")
	setupUserImportSheet(f, "模板数据", headers, colWidths, headerStyle, textStyle)

	// Sheet 2: 示例数据
	_, _ = f.NewSheet("示例数据")
	setupUserImportSheet(f, "示例数据", headers, colWidths, headerStyle, textStyle)
	sampleRows := [][]string{
		{"张三", "110101199001011234", "", "总队/一大队/一中队", "考生", "", "正常"},
		{"李四", "11010119900101124X", "lisi", "总队/教研室", "考务教员", "Exam@123", "正常"},
	}
	for idx, row := range sampleRows {
		r := idx + 2
		for cIdx, val := range row {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, r)
			_ = f.SetCellValue("示例数据", cell, val)
		}
	}

	// Sheet 3: 填写说明
	_, _ = f.NewSheet("填写说明")
	_ = f.SetColWidth("填写说明", "A", "A", 92)
	_ = f.SetCellValue("填写说明", "A1", "理论考核系统 - 人员批量导入模板说明")
	_ = f.SetCellStyle("填写说明", "A1", "A1", titleStyle)
	notes := []string{
		"1. 请在“模板数据”工作表第 2 行起填写待导入人员信息，请勿删除第 1 行表头。",
		"2. 必填规则：“姓名*”必填；“身份证号”与“登录账号”至少填写一项。",
		"3. 账号与默认密码：未填“登录账号”时默认使用“身份证号”登录；未填“初始密码”时默认取身份证/证件号后 6 位（大写），不足 6 位则兜底为 123456。",
		"4. 所属部门：支持填写部门完整路径（如：总队/一大队/一中队）或系统内唯一的部门名称，导入时会自动关联部门树；可在“部门参考”页直接复制。",
		"5. 人员角色：可选填 考生 / 考务教员 / 管理员（默认 考生；仅系统管理员可导入管理员角色）。",
		"6. 状态：可选填 正常 / 停用（默认 正常）。",
		"7. 整表校验机制：任意一行存在格式错误或账号/证件号重复时，整份文件均不会写入，系统会返回全部错误行号与原因。",
	}
	for i, line := range notes {
		cell := fmt.Sprintf("A%d", i+3)
		_ = f.SetCellValue("填写说明", cell, line)
	}

	// Sheet 4: 部门参考（动态输出当前系统部门树全路径）
	_, _ = f.NewSheet("部门参考")
	_ = f.SetColWidth("部门参考", "A", "A", 24)
	_ = f.SetColWidth("部门参考", "B", "B", 42)
	_ = f.SetCellValue("部门参考", "A1", "部门名称")
	_ = f.SetCellValue("部门参考", "B1", "完整路径（推荐复制到“所属部门”列）")
	_ = f.SetCellStyle("部门参考", "A1", "B1", headerStyle)
	_ = f.SetRowHeight("部门参考", 1, 24)

	tree := buildDeptTree(allDepts)
	rowCursor := 2
	var writeDeptRef func(nodes []*DeptTreeNode)
	writeDeptRef = func(nodes []*DeptTreeNode) {
		for _, n := range nodes {
			_ = f.SetCellValue("部门参考", fmt.Sprintf("A%d", rowCursor), n.DeptName)
			_ = f.SetCellValue("部门参考", fmt.Sprintf("B%d", rowCursor), n.DeptNameAll)
			rowCursor++
			writeDeptRef(n.Children)
		}
	}
	writeDeptRef(tree)
	if rowCursor == 2 {
		_ = f.SetCellValue("部门参考", "A2", "（系统暂未配置部门树，可直接填写部门名称文本或先在后台维护部门树）")
	}

	f.SetActiveSheet(0)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, WrapBizError("生成人员导入模板失败", err)
	}
	return buf.Bytes(), nil
}

func setupUserImportSheet(f *excelize.File, sheet string, headers []string, colWidths map[string]float64, headerStyle, textStyle int) {
	for col, w := range colWidths {
		_ = f.SetColWidth(sheet, col, col, w)
	}
	// 身份证号、登录账号、初始密码列设为文本格式，避免 Excel 自动转为科学计数法。
	_ = f.SetColStyle(sheet, "B:C", textStyle)
	_ = f.SetColStyle(sheet, "F", textStyle)
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
	}
	_ = f.SetCellStyle(sheet, "A1", "G1", headerStyle)
	_ = f.SetRowHeight(sheet, 1, 24)
}
