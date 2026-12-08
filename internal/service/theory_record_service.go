package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"exam-theory/internal/model"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"
	"exam-theory/pkg/theory"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

// ---------- 请求入参 ----------

// RecordListInput 管理端答卷记录列表与导出筛选入参。
type RecordListInput struct {
	ExamID     string `json:"exam_id"`     // 考核场次 ID 筛选
	Status     int    `json:"status"`      // 答卷状态筛选（0 不限 / 1 进行中 / 2 已交卷 / 3 已作废）
	SubmitType int    `json:"submit_type"` // 交卷方式筛选（0 不限 / 1 学员交卷 / 2 超时自动 / 3 监考收卷）
	LevelCode  string `json:"level_code"`  // 评定等级代码筛选
	DeptName   string `json:"dept_name"`   // 部门名称模糊筛选
	Keyword    string `json:"keyword"`     // 关键字（匹配考生姓名、证件号、考号、部门、考核名称）
	Page       int    `json:"page"`        // 页码（从 1 开始）
	PageSize   int    `json:"page_size"`   // 每页条数
}

// VoidRecordInput 管理端作废答卷请求入参。
type VoidRecordInput struct {
	AttemptID string `json:"attempt_id"` // 答卷主键 UUID（必填）
	Reason    string `json:"reason"`     // 作废原因（必填，不超过 500 字）
}

// ---------- 响应 DTO ----------

// ExamCollectResult 监考一键强制收卷返回结果。
type ExamCollectResult struct {
	ExamID         string `json:"exam_id"`         // 考核场次 ID
	ExamTitle      string `json:"exam_title"`      // 考核名称
	CollectedCount int    `json:"collected_count"` // 本次强制收卷结算的答卷数量
}

// RecordDTO 管理端答卷记录列表项与概要结构。
type RecordDTO struct {
	AttemptID      string   `json:"attempt_id"`       // 答卷主键 UUID
	ExamID         string   `json:"exam_id"`          // 所属考核场次 ID
	ExamTitle      string   `json:"exam_title"`       // 考核名称
	PaperName      string   `json:"paper_name"`       // 冻结试卷名称
	ParticipantID  string   `json:"participant_id"`   // 参试记录 ID
	UserID         string   `json:"user_id"`          // 人员 ID
	UserName       string   `json:"user_name"`        // 考生姓名快照
	IdentityNo     string   `json:"identity_no"`      // 考生证件号快照
	UserCode       string   `json:"user_code"`        // 考号快照
	DeptName       string   `json:"dept_name"`        // 部门/单位快照
	Status         int      `json:"status"`           // 答卷状态：1 进行中 / 2 已交卷 / 3 已作废
	StatusName     string   `json:"status_name"`      // 答卷状态中文名称
	TotalScore     float64  `json:"total_score"`      // 本卷满分
	QuestionCount  int      `json:"question_count"`   // 题目总数
	StartAt        string   `json:"start_at"`         // 开考时间
	DeadlineAt     string   `json:"deadline_at"`      // 截止交卷时间
	SubmitAt       string   `json:"submit_at"`        // 交卷时间
	SubmitType     int      `json:"submit_type"`      // 交卷方式代码
	SubmitTypeName string   `json:"submit_type_name"` // 交卷方式中文名称
	Score          *float64 `json:"score"`            // 最终得分
	LevelCode      string   `json:"level_code"`       // 评定等级代码
	LevelName      string   `json:"level_name"`       // 评定等级中文名称
	VoidReason     string   `json:"void_reason"`      // 作废原因
	VoidUser       string   `json:"void_user"`        // 作废操作人姓名
	VoidAt         string   `json:"void_at"`          // 作废时间
}

// RecordDetailDTO 管理端答卷逐题详情返回结构（含标准答案、解析与逐题得分）。
type RecordDetailDTO struct {
	RecordDTO
	AnsweredCount int                  `json:"answered_count"` // 已作答题数
	CorrectCount  int                  `json:"correct_count"`  // 答对题数
	Questions     []AttemptQuestionDTO `json:"questions"`      // 完整题目与作答明细
}

// ---------- 管理端监考与成绩记录业务方法 ----------

// CollectExam 监考一键强制收卷：将本场考核中所有进行中答卷立即判分结算。
func (s *TheoryAttemptService) CollectExam(ctx context.Context, examID string) (*ExamCollectResult, error) {
	examID = strings.TrimSpace(examID)
	if examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}
	exam, err := s.exams.GetByID(ctx, examID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("考核场次不存在或已删除")
		}
		return nil, WrapBizError("查询考核场次失败", err)
	}

	runningIDs, err := s.attempts.ListRunningIDsByExam(ctx, exam.ExamID)
	if err != nil {
		return nil, WrapBizError("查询本场进行中答卷失败", err)
	}

	collected := 0
	var firstErr error
	for _, attemptID := range runningIDs {
		_, settled, err := s.settleAttempt(ctx, attemptID, model.SubmitTypeCollect)
		if err != nil {
			if bizErr, ok := AsBizError(err); ok && bizErr.Message == "答卷不存在" {
				continue
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if settled {
			collected++
		}
	}
	if firstErr != nil && collected == 0 {
		return nil, firstErr
	}

	return &ExamCollectResult{
		ExamID:         exam.ExamID,
		ExamTitle:      exam.Title,
		CollectedCount: collected,
	}, nil
}

// ListRecords 管理端按筛选条件分页查询答卷记录。
func (s *TheoryAttemptService) ListRecords(ctx context.Context, in RecordListInput) (*repo.PageResult[RecordDTO], error) {
	res, err := s.attempts.ListRecords(ctx, repo.RecordListFilter{
		PageQuery:  repo.PageQuery{Page: in.Page, PageSize: in.PageSize},
		ExamID:     in.ExamID,
		Status:     in.Status,
		SubmitType: in.SubmitType,
		LevelCode:  in.LevelCode,
		DeptName:   in.DeptName,
		Keyword:    in.Keyword,
	})
	if err != nil {
		return nil, WrapBizError("查询答卷记录失败", err)
	}

	dtos := make([]RecordDTO, 0, len(res.List))
	for _, row := range res.List {
		dtos = append(dtos, toRecordDTO(row))
	}
	return &repo.PageResult[RecordDTO]{
		List:     dtos,
		Total:    res.Total,
		Page:     res.Page,
		PageSize: res.PageSize,
	}, nil
}

// RecordInfo 管理端查看单份答卷的逐题详情（包含标准答案、考生作答、对错与得分）。
func (s *TheoryAttemptService) RecordInfo(ctx context.Context, attemptID string) (*RecordDetailDTO, error) {
	attemptID = strings.TrimSpace(attemptID)
	if attemptID == "" {
		return nil, NewBizError("请提供答卷 ID")
	}
	row, err := s.attempts.GetRecordByID(ctx, attemptID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("答卷记录不存在")
		}
		return nil, WrapBizError("查询答卷记录失败", err)
	}
	qRows, err := s.attempts.ListQuestions(ctx, row.AttemptID)
	if err != nil {
		return nil, WrapBizError("查询答卷题目明细失败", err)
	}

	questions := make([]AttemptQuestionDTO, 0, len(qRows))
	answeredCount := 0
	correctCount := 0
	for _, q := range qRows {
		dto := buildAttemptQuestionDTO(q, true, true)
		if dto.Answered {
			answeredCount++
		}
		if q.IsCorrect != nil && *q.IsCorrect {
			correctCount++
		}
		questions = append(questions, dto)
	}
	return &RecordDetailDTO{
		RecordDTO:     toRecordDTO(*row),
		AnsweredCount: answeredCount,
		CorrectCount:  correctCount,
		Questions:     questions,
	}, nil
}

// VoidRecord 管理端作废指定答卷（作废后考生可重新参加本场考试，同时向 ResultSink 发布 voided 事件）。
func (s *TheoryAttemptService) VoidRecord(ctx context.Context, operator port.Principal, in VoidRecordInput) (*RecordDTO, error) {
	attemptID := strings.TrimSpace(in.AttemptID)
	if attemptID == "" {
		return nil, NewBizError("请提供答卷 ID")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, NewBizError("请填写作废原因")
	}
	if utf8.RuneCountInString(reason) > 500 {
		return nil, NewBizError("作废原因不能超过 500 字")
	}

	var event *port.AttemptResultEvent
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		attempt, err := s.attempts.GetByIDForUpdate(txCtx, attemptID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("答卷记录不存在")
			}
			return WrapBizError("锁定答卷失败", err)
		}
		if attempt.Status == model.AttemptStatusVoided {
			return NewBizError("该答卷已作废，无需重复操作")
		}
		now := time.Now()
		voidUser := strings.TrimSpace(operator.Name)
		if voidUser == "" {
			voidUser = operator.UserID
		}
		affected, err := s.attempts.MarkVoided(txCtx, attempt.AttemptID, reason, voidUser, now)
		if err != nil {
			return WrapBizError("作废答卷失败", err)
		}
		if affected == 0 {
			return NewBizError("该答卷已作废，无需重复操作")
		}

		ev := &port.AttemptResultEvent{
			EventType:     "voided",
			ExamID:        attempt.ExamID,
			AttemptID:     attempt.AttemptID,
			ParticipantID: attempt.ParticipantID,
			UserID:        attempt.UserID,
			Score:         attempt.Score,
			TotalScore:    attempt.TotalScore,
			LevelCode:     attempt.LevelCode,
			SubmitAt:      attempt.SubmitAt,
		}
		if exam, eErr := s.exams.GetByID(txCtx, attempt.ExamID); eErr == nil {
			ev.ExternalExamID = exam.ExternalExamID
			ev.CallbackURL = exam.CallbackURL
		}
		if pList, pErr := s.participants.ListByIDs(txCtx, attempt.ExamID, []string{attempt.ParticipantID}); pErr == nil && len(pList) > 0 {
			ev.IdentityNo = pList[0].IdentityNo
			ev.ExternalUserID = pList[0].ExternalUserID
		}
		event = ev
		return nil
	})
	if err != nil {
		return nil, err
	}
	if event != nil && s.resultSink != nil {
		_ = s.resultSink.PublishAttemptResult(ctx, *event)
	}

	row, err := s.attempts.GetRecordByID(ctx, attemptID)
	if err != nil {
		return nil, WrapBizError("查询更新后的答卷失败", err)
	}
	dto := toRecordDTO(*row)
	return &dto, nil
}

// ExportRecordsExcel 按筛选条件导出答卷成绩单 Excel 字节流（返回字节内容与建议文件名）。
func (s *TheoryAttemptService) ExportRecordsExcel(ctx context.Context, in RecordListInput) ([]byte, string, error) {
	const maxExportRows = 10000
	rows, err := s.attempts.ListRecordsAll(ctx, repo.RecordListFilter{
		ExamID:     in.ExamID,
		Status:     in.Status,
		SubmitType: in.SubmitType,
		LevelCode:  in.LevelCode,
		DeptName:   in.DeptName,
		Keyword:    in.Keyword,
	}, maxExportRows+1)
	if err != nil {
		return nil, "", WrapBizError("查询导出答卷记录失败", err)
	}
	if len(rows) > maxExportRows {
		return nil, "", NewBizError(fmt.Sprintf("单次导出最多支持 %d 条记录，请先缩小筛选范围后再导出", maxExportRows))
	}

	data, err := buildRecordExportExcelBytes(rows)
	if err != nil {
		return nil, "", err
	}

	fileName := fmt.Sprintf("理论考核成绩单_%s.xlsx", time.Now().Format("20060102_150405"))
	if strings.TrimSpace(in.ExamID) != "" {
		if exam, eErr := s.exams.GetByID(ctx, strings.TrimSpace(in.ExamID)); eErr == nil && strings.TrimSpace(exam.Title) != "" {
			if cleanTitle := sanitizeExportFileName(exam.Title); cleanTitle != "" {
				fileName = fmt.Sprintf("%s_成绩单.xlsx", cleanTitle)
			}
		}
	}
	return data, fileName, nil
}

// buildRecordExportExcelBytes 将答卷记录列表渲染为标准成绩单 Excel 字节流。
func buildRecordExportExcelBytes(rows []repo.AttemptRecordRow) ([]byte, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	const sheet = "成绩单"
	defaultSheet := f.GetSheetName(0)
	if err := f.SetSheetName(defaultSheet, sheet); err != nil {
		return nil, WrapBizError("生成成绩单失败", err)
	}

	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#1F2937"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E8F1FF"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	textStyle, _ := f.NewStyle(&excelize.Style{
		NumFmt:    49,
		Alignment: &excelize.Alignment{Vertical: "center"},
	})

	headers := []string{
		"序号", "考核名称", "试卷名称", "考生姓名", "证件号", "考号", "所属部门",
		"答卷状态", "交卷方式", "得分", "满分", "评定等级", "开考时间", "交卷时间", "作废原因",
	}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
		_ = f.SetCellStyle(sheet, cell, cell, headerStyle)
	}

	for idx, row := range rows {
		dto := toRecordDTO(row)
		scoreText := "—"
		if dto.Score != nil {
			scoreText = theory.FormatScore(*dto.Score)
		}
		values := []any{
			idx + 1,
			sanitizeExcelFormulaCell(dto.ExamTitle),
			sanitizeExcelFormulaCell(dto.PaperName),
			sanitizeExcelFormulaCell(dto.UserName),
			sanitizeExcelFormulaCell(dto.IdentityNo),
			sanitizeExcelFormulaCell(dto.UserCode),
			sanitizeExcelFormulaCell(dto.DeptName),
			dto.StatusName,
			dto.SubmitTypeName,
			scoreText,
			theory.FormatScore(dto.TotalScore),
			dto.LevelName,
			dto.StartAt,
			dto.SubmitAt,
			sanitizeExcelFormulaCell(dto.VoidReason),
		}
		for c, val := range values {
			cell, _ := excelize.CoordinatesToCellName(c+1, idx+2)
			_ = f.SetCellValue(sheet, cell, val)
			if c == 4 || c == 5 {
				_ = f.SetCellStyle(sheet, cell, cell, textStyle)
			}
		}
	}

	widths := map[string]float64{
		"A": 8, "B": 26, "C": 24, "D": 14, "E": 22, "F": 16, "G": 20,
		"H": 12, "I": 14, "J": 10, "K": 10, "L": 12, "M": 20, "N": 20, "O": 26,
	}
	for col, w := range widths {
		_ = f.SetColWidth(sheet, col, col, w)
	}
	_ = f.SetRowHeight(sheet, 1, 24)

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, WrapBizError("导出成绩单 Excel 失败", err)
	}
	return buf.Bytes(), nil
}

// toRecordDTO 将联查答卷行转换为 RecordDTO。
func toRecordDTO(row repo.AttemptRecordRow) RecordDTO {
	summary := parseExamPaperSummary("", row.PaperSnapshot)
	return RecordDTO{
		AttemptID:      row.AttemptID,
		ExamID:         row.ExamID,
		ExamTitle:      row.ExamTitle,
		PaperName:      summary.PaperName,
		ParticipantID:  row.ParticipantID,
		UserID:         row.UserID,
		UserName:       row.UserName,
		IdentityNo:     row.IdentityNo,
		UserCode:       row.UserCode,
		DeptName:       row.DeptName,
		Status:         int(row.Status),
		StatusName:     attemptStatusName(row.Status),
		TotalScore:     row.TotalScore,
		QuestionCount:  row.QuestionCount,
		StartAt:        FormatTime(row.StartAt),
		DeadlineAt:     formatOptionalTimePtr(row.DeadlineAt),
		SubmitAt:       formatOptionalTimePtr(row.SubmitAt),
		SubmitType:     int(row.SubmitType),
		SubmitTypeName: submitTypeName(row.SubmitType),
		Score:          row.Score,
		LevelCode:      row.LevelCode,
		LevelName:      theory.LevelLabel(row.LevelCode),
		VoidReason:     row.VoidReason,
		VoidUser:       row.VoidUser,
		VoidAt:         formatOptionalTimePtr(row.VoidAt),
	}
}

// sanitizeExcelFormulaCell 防止单元格以公式触发符（= + - @ \t \r）开头引起 Excel/CSV 公式注入。
func sanitizeExcelFormulaCell(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	default:
		return s
	}
}

// sanitizeExportFileName 清洗导出文件名中的系统非法字符及换行符。
func sanitizeExportFileName(name string) string {
	replacer := strings.NewReplacer(
		"/", "_",
		"\\", "_",
		":", "_",
		"*", "_",
		"?", "_",
		"\"", "_",
		"<", "_",
		">", "_",
		"|", "_",
		"\r", "",
		"\n", "",
	)
	return strings.TrimSpace(replacer.Replace(name))
}
