package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"exam-theory/internal/model"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

const (
	theoryImportMaxRows   = 2000      // 单次导入最多试题数
	theoryImportMaxImage  = 5 << 20   // 单张题目图片最大 5MB
	theoryImportUnzipSize = 200 << 20 // Excel 解压体积上限 200MB
)

// theoryImportAliases 题库导入表头别名映射（按表头名称找列，不依赖列顺序）。
var theoryImportAliases = map[string]string{
	"题型": "题型", "试题类型": "题型", "类型": "题型",
	"知识点": "知识点", "知识点标签": "知识点",
	"分值": "分值", "默认分值": "分值", "分数": "分值",
	"题干": "题干", "题目内容": "题干", "题目": "题干", "试题内容": "题干",
	"图片": "图片", "题目图片": "图片",
	"选项A": "选项A", "A": "选项A", "选项B": "选项B", "B": "选项B",
	"选项C": "选项C", "C": "选项C", "选项D": "选项D", "D": "选项D",
	"答案": "答案", "题目答案": "答案", "正确答案": "答案",
	"解析": "解析", "题目解析": "解析", "答案解析": "解析",
}

// TheoryImportLine 题库导入单行跳过或报错明细。
type TheoryImportLine struct {
	Row    int    `json:"row"`    // Excel 行号（从 2 开始）
	Reason string `json:"reason"` // 跳过或报错原因
}

// TheoryImportReport 题库 Excel 批量导入结果报告。
type TheoryImportReport struct {
	BankID       string             `json:"bank_id"`       // 目标题库 ID
	BankName     string             `json:"bank_name"`     // 目标题库名称
	Total        int                `json:"total"`         // 表格有效数据总行数
	Imported     int                `json:"imported"`      // 成功新增的试题数
	ImageRows    []int              `json:"image_rows"`    // 成功提取并关联配图的行号列表
	NewKnowledge []string           `json:"new_knowledge"` // 本次自动新建的知识点名称列表
	Skipped      []TheoryImportLine `json:"skipped"`       // 因题型+题干重复而跳过的行列表
	Errors       []TheoryImportLine `json:"errors"`        // 校验失败的行列表（非空时整份未导入）
}

type parsedTheoryImportItem struct {
	theory.ImportQuestion
	Image       []byte
	ImageExt    string
	ImageFileID *string
}

// parseTheoryImportExcel 解析并全量校验题库导入 Excel，不访问数据库。
// 任意一行存在问题都记录到 problems，调用方据此拒绝整份导入并返回逐行原因。
func parseTheoryImportExcel(r io.Reader) (items []parsedTheoryImportItem, problems []TheoryImportLine, err error) {
	f, err := excelize.OpenReader(r, excelize.Options{UnzipSizeLimit: theoryImportUnzipSize})
	if err != nil {
		return nil, nil, NewBizError("表格读取失败，请使用 .xlsx 文件")
	}
	defer func() { _ = f.Close() }()

	sheet := "模板数据"
	if index, _ := f.GetSheetIndex(sheet); index < 0 {
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, nil, NewBizError("表格没有工作表")
		}
		sheet = sheets[0]
	}

	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, nil, NewBizError("表格读取失败，请使用 .xlsx 文件")
	}
	if len(rows) == 0 {
		return nil, nil, NewBizError("表格没有内容")
	}

	columns := make(map[string]int)
	for i, cell := range rows[0] {
		header := strings.ToUpper(strings.Join(strings.Fields(cell), ""))
		header = strings.NewReplacer("Ａ", "A", "Ｂ", "B", "Ｃ", "C", "Ｄ", "D", "*", "", "＊", "").Replace(header)
		if name, ok := theoryImportAliases[header]; ok {
			if _, duplicated := columns[name]; duplicated {
				return nil, nil, NewBizError(fmt.Sprintf("表头「%s」重复", name))
			}
			columns[name] = i
			continue
		}
		if strings.HasPrefix(header, "选项") {
			return nil, nil, NewBizError(fmt.Sprintf("表头「%s」不支持，选项只到 D", strings.TrimSpace(cell)))
		}
	}

	missing := make([]string, 0)
	for _, req := range []string{"题型", "分值", "题干", "答案"} {
		if _, ok := columns[req]; !ok {
			missing = append(missing, req)
		}
	}
	if len(missing) > 0 {
		return nil, nil, NewBizError(fmt.Sprintf("表头缺少：%s。请使用题库导入模板", strings.Join(missing, "、")))
	}

	getCell := func(row []string, name string) string {
		idx, ok := columns[name]
		if !ok || idx >= len(row) {
			return ""
		}
		return row[idx]
	}

	// 按图片左上角所在行归属到试题（兼容 WPS 嵌入单元格图片与 Excel 浮动图片）。
	pictureCells, err := f.GetPictureCells(sheet)
	if err != nil {
		return nil, nil, NewBizError("表格中的图片读取失败，请重新插入图片后再导入")
	}
	cellsByRow := make(map[int][]string)
	for _, cellName := range pictureCells {
		_, rowNum, e := excelize.CellNameToCoordinates(cellName)
		if e != nil || rowNum < 2 {
			continue
		}
		cellsByRow[rowNum] = append(cellsByRow[rowNum], cellName)
	}

	fail := func(rowNum int, format string, args ...any) {
		problems = append(problems, TheoryImportLine{
			Row:    rowNum,
			Reason: fmt.Sprintf(format, args...),
		})
	}

	lastRow := len(rows)
	for rowNum := range cellsByRow {
		if rowNum > lastRow {
			lastRow = rowNum
		}
	}

	for rowNum := 2; rowNum <= lastRow; rowNum++ {
		var raw []string
		if rowNum-1 < len(rows) {
			raw = rows[rowNum-1]
		}
		line := theory.ImportRow{
			Row:       rowNum,
			TypeText:  getCell(raw, "题型"),
			Knowledge: getCell(raw, "知识点"),
			ScoreText: getCell(raw, "分值"),
			Stem:      getCell(raw, "题干"),
			Answer:    getCell(raw, "答案"),
			Analysis:  getCell(raw, "解析"),
			Options: [theory.MaxOptions]string{
				getCell(raw, "选项A"),
				getCell(raw, "选项B"),
				getCell(raw, "选项C"),
				getCell(raw, "选项D"),
			},
		}
		if line.Empty() {
			if len(cellsByRow[rowNum]) > 0 {
				fail(rowNum, "该行有图片但没有试题内容，请检查图片是否放在对应试题所在的行")
			}
			continue
		}
		if len(items)+len(problems) >= theoryImportMaxRows {
			return nil, nil, NewBizError(fmt.Sprintf("单次最多导入 %d 道试题，请拆分后分批导入", theoryImportMaxRows))
		}
		q, buildErr := line.Build()
		if buildErr != nil {
			fail(rowNum, "%s", buildErr.Error())
			continue
		}
		if utf8.RuneCountInString(q.Knowledge) > 30 {
			fail(rowNum, "知识点名称不能超过 30 字")
			continue
		}
		if q.Knowledge == "未分类" {
			q.Knowledge = ""
		}
		if utf8.RuneCountInString(q.Analysis) > 2000 {
			fail(rowNum, "解析不能超过 2000 字")
			continue
		}

		item := parsedTheoryImportItem{ImportQuestion: q}
		pictures := make([]excelize.Picture, 0)
		for _, cellName := range cellsByRow[rowNum] {
			found, picErr := f.GetPictures(sheet, cellName)
			if picErr != nil {
				return nil, nil, NewBizError(fmt.Sprintf("第 %d 行的图片读取失败，请重新插入图片后再导入", rowNum))
			}
			pictures = append(pictures, found...)
		}

		imageText := strings.TrimSpace(getCell(raw, "图片"))
		switch {
		case len(pictures) > 1:
			fail(rowNum, "一道试题只能有一张图片，该行有 %d 张", len(pictures))
			continue
		case len(pictures) == 1:
			ext := strings.ToLower(pictures[0].Extension)
			if !theoryImageExts[ext] {
				fail(rowNum, "图片格式 %s 不支持，请使用 png、jpg、gif 或 bmp", ext)
				continue
			}
			if len(pictures[0].File) == 0 || len(pictures[0].File) > theoryImportMaxImage {
				fail(rowNum, "图片为空或超过 5MB")
				continue
			}
			if !checkTheoryImageSignature(pictures[0].File) {
				fail(rowNum, "图片内容无法识别，请重新插入 png、jpg、gif 或 bmp 图片")
				continue
			}
			item.Image = pictures[0].File
			item.ImageExt = ext
		case imageText == "#VALUE!":
			fail(rowNum, "图片是 Excel 的“放置在单元格内”方式，暂不支持读取，请改为浮动图片或用 WPS 的“嵌入单元格”图片")
			continue
		case strings.Contains(strings.ToUpper(imageText), "DISPIMG"):
			fail(rowNum, "嵌入图片读取失败，请删除后重新插入图片")
			continue
		case imageText != "":
			fail(rowNum, "图片列需直接放入图片，不支持填写文字或链接")
			continue
		}
		items = append(items, item)
	}

	if len(items) == 0 && len(problems) == 0 {
		return nil, nil, NewBizError("表格没有试题数据")
	}
	sort.SliceStable(problems, func(i, j int) bool { return problems[i].Row < problems[j].Row })
	return items, problems, nil
}

// ImportBankExcel 从 Excel 批量导入试题：bankID 为空时按 bankName 新建题库；
// 任意一行存在校验错误时整份不导入并返回逐行原因；同题型+题干重复项自动跳过。
func (s *TheoryBankService) ImportBankExcel(ctx context.Context, bankID, bankName, bankDetail string, r io.Reader) (*TheoryImportReport, error) {
	report := &TheoryImportReport{
		ImageRows:    []int{},
		NewKnowledge: []string{},
		Skipped:      []TheoryImportLine{},
		Errors:       []TheoryImportLine{},
	}

	bankID = strings.TrimSpace(bankID)
	name, detail := "", ""
	var err error
	if bankID == "" {
		if name, err = validateText(bankName, "题库名称", 50, true); err != nil {
			return report, err
		}
		if detail, err = validateText(bankDetail, "题库说明", 500, false); err != nil {
			return report, err
		}
	}

	// 1. 事务外完成 Excel 解析与全量校验，缩短数据库持锁时间。
	items, problems, err := parseTheoryImportExcel(r)
	if err != nil {
		return report, err
	}
	report.Total = len(items) + len(problems)
	if len(problems) > 0 {
		report.Errors = problems
		return report, NewBizDataError(
			fmt.Sprintf("表格有 %d 行存在问题，未导入任何试题，请修改后重新导入", len(problems)),
			report,
		)
	}

	// 2. 事务外先通过 FileService 按 SHA256 去重保存提取的配图（纯磁盘/文件服务 IO）。
	imageCache := make(map[string]string)
	for i := range items {
		if len(items[i].Image) == 0 {
			continue
		}
		sum := sha256.Sum256(items[i].Image)
		hashKey := hex.EncodeToString(sum[:])
		if cachedID, ok := imageCache[hashKey]; ok {
			id := cachedID
			items[i].ImageFileID = &id
			continue
		}
		fileName := fmt.Sprintf("题库导入_第%d行%s", items[i].Row, items[i].ImageExt)
		uploaded, upErr := s.fileService.Upload(ctx, "question", fileName, items[i].Image)
		if upErr != nil {
			return report, upErr
		}
		imageCache[hashKey] = uploaded.FileID
		id := uploaded.FileID
		items[i].ImageFileID = &id
	}

	// 3. 事务内只做纯 DB 校验与批量写入。
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		targetBankID := bankID
		if targetBankID == "" {
			exists, e := s.banks.ExistsByName(ctx, name, "")
			if e != nil {
				return WrapBizError("校验题库名称失败", e)
			}
			if exists {
				return NewBizError("题库名称已存在，如需追加试题请在该题库中导入")
			}
			newBank := &model.Bank{
				BankID:     uuid.NewString(),
				BankName:   name,
				BankDetail: detail,
			}
			if e := s.banks.Create(ctx, newBank); e != nil {
				return WrapBizError("创建题库失败", e)
			}
			targetBankID = newBank.BankID
		}

		bank, e := s.banks.GetByIDForUpdate(ctx, targetBankID)
		if e != nil {
			if repo.IsNotFound(e) {
				return NewBizError("题库不存在或已删除")
			}
			return WrapBizError("锁定题库失败", e)
		}
		report.BankID = bank.BankID
		report.BankName = bank.BankName

		stems, e := s.questions.ListStemsByBank(ctx, bank.BankID)
		if e != nil {
			return WrapBizError("读取已有试题查重失败", e)
		}
		seen := make(map[string]int, len(stems)+len(items))
		for _, st := range stems {
			seen[theoryStemKey(int(st.QuestionType), st.Stem)] = 0
		}

		knowledges, e := s.knowledges.ListByBank(ctx, bank.BankID)
		if e != nil {
			return WrapBizError("读取已有知识点失败", e)
		}
		knowledgeIDByName := make(map[string]string, len(knowledges))
		for _, k := range knowledges {
			knowledgeIDByName[k.KnowledgeName] = k.KnowledgeID
		}
		nextSort, e := s.knowledges.NextSort(ctx, bank.BankID)
		if e != nil {
			return WrapBizError("计算知识点排序号失败", e)
		}

		newKnowledges := make([]model.Knowledge, 0)
		newQuestions := make([]model.Question, 0, len(items))
		for _, item := range items {
			key := theoryStemKey(item.Type, item.Stem)
			if prevRow, duplicated := seen[key]; duplicated {
				reason := "题库中已有相同题型和题干的试题"
				if prevRow > 0 {
					reason = fmt.Sprintf("与第 %d 行的题型和题干相同", prevRow)
				}
				report.Skipped = append(report.Skipped, TheoryImportLine{
					Row:    item.Row,
					Reason: reason,
				})
				continue
			}
			seen[key] = item.Row

			var kID *string
			if item.Knowledge != "" {
				id, ok := knowledgeIDByName[item.Knowledge]
				if !ok {
					id = uuid.NewString()
					newKnowledges = append(newKnowledges, model.Knowledge{
						KnowledgeID:   id,
						BankID:        bank.BankID,
						KnowledgeName: item.Knowledge,
						KnowledgeSort: nextSort,
					})
					nextSort++
					knowledgeIDByName[item.Knowledge] = id
					report.NewKnowledge = append(report.NewKnowledge, item.Knowledge)
				}
				idCopy := id
				kID = &idCopy
			}

			if item.ImageFileID != nil {
				report.ImageRows = append(report.ImageRows, item.Row)
			}

			optionsJSON, e := json.Marshal(item.Options)
			if e != nil {
				return WrapBizError("序列化导入试题选项失败", e)
			}
			answerJSON, e := json.Marshal(item.Answer)
			if e != nil {
				return WrapBizError("序列化导入试题答案失败", e)
			}

			newQuestions = append(newQuestions, model.Question{
				QuestionID:      uuid.NewString(),
				BankID:          bank.BankID,
				QuestionType:    int16(item.Type),
				KnowledgeID:     kID,
				DefaultScore:    item.Score,
				Stem:            item.Stem,
				ImageFileID:     item.ImageFileID,
				QuestionOptions: string(optionsJSON),
				QuestionAnswer:  string(answerJSON),
				Analysis:        item.Analysis,
			})
			report.Imported++
		}

		if e := s.knowledges.CreateBatch(ctx, newKnowledges); e != nil {
			return WrapBizError("批量写入新知识点失败", e)
		}
		if e := s.questions.CreateBatch(ctx, newQuestions); e != nil {
			return WrapBizError("批量写入导入试题失败", e)
		}
		return nil
	})
	if err != nil {
		report.Imported = 0
		report.ImageRows = []int{}
		report.NewKnowledge = []string{}
		report.Skipped = []TheoryImportLine{}
		return report, err
	}
	return report, nil
}

// BuildQuestionImportTemplateBytes 生成标准题库批量导入 Excel 模板字节流（含示例与填写说明）。
func BuildQuestionImportTemplateBytes() ([]byte, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	headers := theory.ImportHeaders
	colWidths := map[string]float64{
		"A": 12, "B": 42, "C": 22, "D": 22, "E": 22, "F": 22,
		"G": 18, "H": 16, "I": 18, "J": 10, "K": 36,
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
	titleStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Size: 13, Color: "#111827"},
	})

	// Sheet 1: 模板数据
	defaultSheet := f.GetSheetName(0)
	_ = f.SetSheetName(defaultSheet, "模板数据")
	setupQuestionImportSheet(f, "模板数据", headers, colWidths, headerStyle)

	// Sheet 2: 示例数据
	_, _ = f.NewSheet("示例数据")
	setupQuestionImportSheet(f, "示例数据", headers, colWidths, headerStyle)
	samples := [][]string{
		{"判断题", "安全第一、预防为主是安全生产的基本方针。", "", "", "", "", "正确", "", "安全基础", "1", "判断题系统固定 A 为正确、B 为错误。"},
		{"单选题", "发现电气设备起火时，首先应当采取的措施是？", "立即切断电源", "用水直接扑救", "用手拉开电线", "原地等待", "A", "", "应急处置", "2", "电气火灾应先断电，严禁直接用水扑救。"},
		{"多选题", "以下哪些属于常见消防器材？", "干粉灭火器", "二氧化碳灭火器", "消火栓", "普通塑料桶", "A&B&C", "", "消防常识", "3", "多选题答案可用 & 或直接连写，如 ABC。"},
		{"填空题", "我国消防工作贯彻{1}、{2}的方针。", "", "", "", "", "预防为主&防消结合", "", "消防常识", "2", "多空答案用 & 分隔；同一空多个可接受答案用 | 分隔。"},
	}
	for idx, row := range samples {
		r := idx + 2
		for cIdx, val := range row {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, r)
			_ = f.SetCellValue("示例数据", cell, val)
		}
	}

	// Sheet 3: 填写说明
	_, _ = f.NewSheet("填写说明")
	_ = f.SetColWidth("填写说明", "A", "A", 96)
	_ = f.SetCellValue("填写说明", "A1", "理论考核系统 - 题库批量导入模板说明")
	_ = f.SetCellStyle("填写说明", "A1", "A1", titleStyle)
	notes := []string{
		"1. 请在“模板数据”工作表第 2 行起填写试题，请勿删除第 1 行表头。",
		"2. 必填列：题型、题干、答案、分值。题型支持：判断题 / 单选题 / 多选题 / 填空题。",
		"3. 判断题：无需填写选项（系统固定 A=正确、B=错误），答案可填 正确/错误、对/错、A/B。",
		"4. 单选题/多选题：选项从 A 开始连续填写（最多 A–D 四个选项）；多选题答案至少两个选项（如 ABC 或 A&B&C）。",
		"5. 填空题：题干中用 {1}、{2} 标出连续空位；答案按空位顺序用 & 分隔，单空多个同义答案用 | 分隔。",
		"6. 图片列：如需为试题配图，请直接插入 png/jpg/gif/bmp 图片（支持 WPS 嵌入单元格图片或 Excel 浮动图片，单张不超过 5MB），请勿填写文字或链接。",
		"7. 知识点：填写的知识点若题库中不存在，导入时会自动创建；留空或填“未分类”将归为未分类。",
		"8. 整表校验：任意一行存在格式错误时，整份文件均不会导入并返回全部报错行号与原因；同题库内相同题型和题干的试题会自动跳过。",
	}
	for i, line := range notes {
		_ = f.SetCellValue("填写说明", fmt.Sprintf("A%d", i+3), line)
	}

	f.SetActiveSheet(0)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, WrapBizError("生成题库导入模板失败", err)
	}
	return buf.Bytes(), nil
}

func setupQuestionImportSheet(f *excelize.File, sheet string, headers []string, colWidths map[string]float64, headerStyle int) {
	for col, w := range colWidths {
		_ = f.SetColWidth(sheet, col, col, w)
	}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
	}
	lastCol, _ := excelize.CoordinatesToCellName(len(headers), 1)
	_ = f.SetCellStyle(sheet, "A1", lastCol, headerStyle)
	_ = f.SetRowHeight(sheet, 1, 24)
}

func theoryStemKey(qtype int, stem string) string {
	return fmt.Sprintf("%d\x00%s", qtype, stem)
}

// checkTheoryImageSignature 按文件头魔数校验内容确为常见图片格式，防止伪装扩展名。
func checkTheoryImageSignature(content []byte) bool {
	signatures := [][]byte{
		{0x89, 'P', 'N', 'G'},
		{0xFF, 0xD8, 0xFF},
		[]byte("GIF8"),
		[]byte("BM"),
	}
	for _, sig := range signatures {
		if bytes.HasPrefix(content, sig) {
			return true
		}
	}
	return false
}
