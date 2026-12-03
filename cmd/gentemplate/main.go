package main

import (
	"fmt"
	"os"
	"path/filepath"

	"exam-theory/internal/model"
	"exam-theory/internal/service"
)

// 生成静态参考 Excel 导入模板至 static/excel/ 目录（便于离线查阅与前端联调）。
func main() {
	sampleDepts := []model.Dept{
		{DeptID: "sample-1", ParentID: "", DeptName: "总队", DeptSort: 1},
		{DeptID: "sample-2", ParentID: "sample-1", DeptName: "一大队", DeptSort: 1},
		{DeptID: "sample-3", ParentID: "sample-2", DeptName: "一中队", DeptSort: 1},
		{DeptID: "sample-4", ParentID: "sample-1", DeptName: "教研室", DeptSort: 2},
	}
	data, err := service.BuildUserImportTemplateBytes(sampleDepts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "生成人员导入模板失败: %v\n", err)
		os.Exit(1)
	}
	outPath := filepath.Join("static", "excel", "人员导入模板.xlsx")
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "创建目录失败: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "写入模板文件失败: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("已生成模板:", outPath)
}
