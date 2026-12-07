package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"exam-theory/internal/model"
	"exam-theory/internal/repo"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

// ---------- 请求入参 ----------

// ExamParticipantListInput 考生名单分页查询请求入参。
type ExamParticipantListInput struct {
	ExamID   string `json:"exam_id"`   // 所属考核场次 ID（必填）
	Keyword  string `json:"keyword"`   // 关键字（匹配姓名、证件号、考号、部门）
	DeptName string `json:"dept_name"` // 部门名称模糊筛选
	Page     int    `json:"page"`      // 页码（从 1 开始）
	PageSize int    `json:"page_size"` // 每页条数
}

// ExamParticipantManualInput 手工录入单个考生快照的入参项（支持先配名单、考生后续扫码绑定账号）。
type ExamParticipantManualInput struct {
	IdentityNo string `json:"identity_no"` // 证件号/工号（必填，自动转大写）
	UserName   string `json:"user_name"`   // 考生姓名（必填）
	UserCode   string `json:"user_code"`   // 考号/考生编号（选填，为空默认取证件号）
	DeptName   string `json:"dept_name"`   // 所属部门/单位（选填）
}

// ExamParticipantAddInput 向考核场次添加考生名单请求入参（支持从人员库勾选或手工传入）。
type ExamParticipantAddInput struct {
	ExamID  string                       `json:"exam_id"`  // 所属考核场次 ID（必填）
	UserIDs []string                     `json:"user_ids"` // 从人员库勾选的 user_id 列表
	Items   []ExamParticipantManualInput `json:"items"`    // 可选：直接手工传入的考生快照项列表
}

// ExamParticipantDelInput 从考核场次移除考生请求入参（支持单个或批量移除）。
type ExamParticipantDelInput struct {
	ExamID         string   `json:"exam_id"`         // 所属考核场次 ID（必填）
	ParticipantID  string   `json:"participant_id"`  // 单个参试记录 ID（与 participant_ids 二选一）
	ParticipantIDs []string `json:"participant_ids"` // 批量参试记录 ID 列表
}

// ---------- 响应 DTO ----------

// ExamParticipantDTO 考核场次考生名单快照返回结构（含最新答卷状态摘要）。
type ExamParticipantDTO struct {
	ParticipantID     string   `json:"participant_id"`      // 参试记录主键 UUID
	ExamID            string   `json:"exam_id"`             // 所属考核场次 ID
	UserID            string   `json:"user_id"`             // 关联本系统人员 ID（为空表示待扫码绑定）
	IdentityNo        string   `json:"identity_no"`         // 证件号/工号
	UserName          string   `json:"user_name"`           // 考生姓名快照
	UserCode          string   `json:"user_code"`           // 考号/考生编号快照
	DeptName          string   `json:"dept_name"`           // 部门/单位快照
	AttemptID         string   `json:"attempt_id"`          // 最新答卷 ID（未开考为空）
	AttemptStatus     int      `json:"attempt_status"`      // 答卷状态：0 未开考 / 1 进行中 / 2 已交卷 / 3 已作废
	AttemptStatusName string   `json:"attempt_status_name"` // 答卷状态中文名称
	Score             *float64 `json:"score"`               // 得分（已交卷时有值）
	LevelCode         string   `json:"level_code"`          // 评定等级代码
	CreateAt          string   `json:"create_at"`           // 加入名单时间
	UpdateAt          string   `json:"update_at"`           // 更新时间
}

// ExamParticipantAddResult 添加考生名单结果。
type ExamParticipantAddResult struct {
	AddedCount   int                  `json:"added_count"`   // 本次成功加入人数
	SkippedCount int                  `json:"skipped_count"` // 已在名单中跳过人数
	Participants []ExamParticipantDTO `json:"participants"`  // 本次新增的考生记录
}

// ExamParticipantDelResult 移除考生名单结果。
type ExamParticipantDelResult struct {
	DeletedCount           int `json:"deleted_count"`            // 实际移除的考生数
	CleanedRunningAttempts int `json:"cleaned_running_attempts"` // 联动清理的未结束答卷数
}

// ImportParticipantRowError 考生名单 Excel 导入逐行错误明细。
type ImportParticipantRowError struct {
	Row    int    `json:"row"`    // Excel 行号（从 2 开始）
	Reason string `json:"reason"` // 失败原因说明
}

// ExamParticipantImportResult 考生名单 Excel 批量导入结果。
type ExamParticipantImportResult struct {
	TotalCount   int                         `json:"total_count"`   // Excel 有效数据总行数
	AddedCount   int                         `json:"added_count"`   // 实际新增写入人数
	SkippedCount int                         `json:"skipped_count"` // 已在名单中跳过人数
	Errors       []ImportParticipantRowError `json:"errors"`        // 校验失败明细（为空表示全部合法）
}

// ---------- 业务方法 ----------

// ListParticipants 分页查询指定考核场次的考生名单快照，并附带最新答卷状态。
func (s *TheoryExamService) ListParticipants(ctx context.Context, in ExamParticipantListInput) (*repo.PageResult[ExamParticipantDTO], error) {
	examID := strings.TrimSpace(in.ExamID)
	if examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}
	if _, err := s.exams.GetByID(ctx, examID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("考核场次不存在或已删除")
		}
		return nil, WrapBizError("查询考核场次失败", err)
	}

	res, err := s.participants.List(ctx, repo.ExamParticipantListFilter{
		PageQuery: repo.PageQuery{Page: in.Page, PageSize: in.PageSize},
		ExamID:    examID,
		Keyword:   in.Keyword,
		DeptName:  in.DeptName,
	})
	if err != nil {
		return nil, WrapBizError("查询考生名单失败", err)
	}

	pIDs := make([]string, 0, len(res.List))
	for _, item := range res.List {
		pIDs = append(pIDs, item.ParticipantID)
	}
	attemptMap, err := s.participants.MapLatestAttemptStatusByParticipants(ctx, examID, pIDs)
	if err != nil {
		return nil, WrapBizError("查询考生答卷状态失败", err)
	}

	dtos := make([]ExamParticipantDTO, 0, len(res.List))
	for _, item := range res.List {
		dtos = append(dtos, toExamParticipantDTO(item, attemptMap[item.ParticipantID]))
	}
	return &repo.PageResult[ExamParticipantDTO]{
		List:     dtos,
		Total:    res.Total,
		Page:     res.Page,
		PageSize: res.PageSize,
	}, nil
}

// AddParticipants 从人员库勾选或手工批量添加考生到本场考核名单，自动去重并快照姓名/考号/部门。
func (s *TheoryExamService) AddParticipants(ctx context.Context, in ExamParticipantAddInput) (*ExamParticipantAddResult, error) {
	examID := strings.TrimSpace(in.ExamID)
	if examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}

	cleanUserIDs := dedupNonEmptyStrings(in.UserIDs)
	if len(cleanUserIDs) == 0 && len(in.Items) == 0 {
		return nil, NewBizError("请至少选择一名人员或填写考生名单项")
	}

	candidates := make([]model.ExamParticipant, 0, len(cleanUserIDs)+len(in.Items))
	seenUserID := make(map[string]struct{})
	seenIdentity := make(map[string]struct{})

	// 1. 事务外从人员库加载勾选人员并生成快照。
	if len(cleanUserIDs) > 0 {
		userRows, err := s.users.ListByIDs(ctx, cleanUserIDs)
		if err != nil {
			return nil, WrapBizError("查询人员信息失败", err)
		}
		byID := make(map[string]model.User, len(userRows))
		for _, u := range userRows {
			byID[u.UserID] = u
		}
		missing := make([]string, 0)
		for _, uid := range cleanUserIDs {
			u, ok := byID[uid]
			if !ok {
				missing = append(missing, uid)
				continue
			}
			idNo := strings.ToUpper(strings.TrimSpace(u.IdentityNo))
			if idNo != "" {
				if _, dup := seenIdentity[idNo]; dup {
					continue
				}
				seenIdentity[idNo] = struct{}{}
			}
			seenUserID[u.UserID] = struct{}{}

			userCode := strings.TrimSpace(u.Account)
			if userCode == "" {
				userCode = idNo
			}
			candidates = append(candidates, model.ExamParticipant{
				ParticipantID: uuid.NewString(),
				ExamID:        examID,
				UserID:        u.UserID,
				IdentityNo:    idNo,
				UserName:      strings.TrimSpace(u.Name),
				UserCode:      userCode,
				DeptName:      strings.TrimSpace(u.DeptName),
			})
		}
		if len(missing) > 0 {
			return nil, NewBizError(fmt.Sprintf("存在 %d 名已删除或不存在的人员，无法加入名单", len(missing)))
		}
	}

	// 2. 事务外校验并组装手工传入的考生项，若证件号命中系统人员则自动补绑 user_id。
	if len(in.Items) > 0 {
		manualIDNos := make([]string, 0, len(in.Items))
		for i, item := range in.Items {
			name := strings.TrimSpace(item.UserName)
			idNo := strings.ToUpper(strings.TrimSpace(item.IdentityNo))
			if name == "" {
				return nil, NewBizError(fmt.Sprintf("第 %d 条考生记录姓名不能为空", i+1))
			}
			if idNo == "" {
				return nil, NewBizError(fmt.Sprintf("第 %d 条考生记录证件号不能为空", i+1))
			}
			manualIDNos = append(manualIDNos, idNo)
		}
		matchedUsers, err := s.users.ListByIdentityNos(ctx, manualIDNos)
		if err != nil {
			return nil, WrapBizError("按证件号匹配系统人员失败", err)
		}
		userByIDNo := make(map[string]model.User, len(matchedUsers))
		for _, u := range matchedUsers {
			if key := strings.ToUpper(strings.TrimSpace(u.IdentityNo)); key != "" {
				userByIDNo[key] = u
			}
		}

		for _, item := range in.Items {
			idNo := strings.ToUpper(strings.TrimSpace(item.IdentityNo))
			if _, dup := seenIdentity[idNo]; dup {
				continue
			}
			seenIdentity[idNo] = struct{}{}

			userID := ""
			deptName := strings.TrimSpace(item.DeptName)
			userCode := strings.TrimSpace(item.UserCode)
			if u, ok := userByIDNo[idNo]; ok {
				if _, dup := seenUserID[u.UserID]; dup {
					continue
				}
				userID = u.UserID
				seenUserID[u.UserID] = struct{}{}
				if deptName == "" {
					deptName = strings.TrimSpace(u.DeptName)
				}
				if userCode == "" {
					userCode = strings.TrimSpace(u.Account)
				}
			}
			if userCode == "" {
				userCode = idNo
			}
			candidates = append(candidates, model.ExamParticipant{
				ParticipantID: uuid.NewString(),
				ExamID:        examID,
				UserID:        userID,
				IdentityNo:    idNo,
				UserName:      strings.TrimSpace(item.UserName),
				UserCode:      userCode,
				DeptName:      deptName,
			})
		}
	}

	inserted, skipped, err := s.insertParticipantsDedup(ctx, examID, candidates)
	if err != nil {
		return nil, err
	}

	dtos := make([]ExamParticipantDTO, 0, len(inserted))
	for _, p := range inserted {
		dtos = append(dtos, toExamParticipantDTO(p, repo.ParticipantAttemptBrief{}))
	}
	return &ExamParticipantAddResult{
		AddedCount:   len(inserted),
		SkippedCount: skipped,
		Participants: dtos,
	}, nil
}

// DeleteParticipants 从考核场次移除指定考生：
// 若存在已交卷（status=2）答卷则拦截并提示；若仅有未结束（status=1）答卷则联动清理后移除。
func (s *TheoryExamService) DeleteParticipants(ctx context.Context, in ExamParticipantDelInput) (*ExamParticipantDelResult, error) {
	examID := strings.TrimSpace(in.ExamID)
	if examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}
	rawIDs := make([]string, 0, len(in.ParticipantIDs)+1)
	if strings.TrimSpace(in.ParticipantID) != "" {
		rawIDs = append(rawIDs, in.ParticipantID)
	}
	rawIDs = append(rawIDs, in.ParticipantIDs...)
	targetIDs := dedupNonEmptyStrings(rawIDs)
	if len(targetIDs) == 0 {
		return nil, NewBizError("请提供待移除的考生记录 ID")
	}

	var deletedCount int
	var cleanedRunning int
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		// 严格遵循固定锁顺序：exam -> participant -> attempt，杜绝与考生交卷并发竞态。
		if _, err := s.exams.GetByIDForUpdate(txCtx, examID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("考核场次不存在或已删除")
			}
			return WrapBizError("锁定考核场次失败", err)
		}

		existing, err := s.participants.LockParticipantsByIDs(txCtx, examID, targetIDs)
		if err != nil {
			return WrapBizError("锁定待移除考生失败", err)
		}
		if len(existing) == 0 {
			return NewBizError("未找到对应的本场考生记录")
		}

		foundIDs := make([]string, 0, len(existing))
		nameByID := make(map[string]string, len(existing))
		for _, p := range existing {
			foundIDs = append(foundIDs, p.ParticipantID)
			nameByID[p.ParticipantID] = p.UserName
		}

		lockedAttempts, err := s.participants.LockAttemptsByParticipants(txCtx, examID, foundIDs)
		if err != nil {
			return WrapBizError("锁定考生答卷状态失败", err)
		}

		submittedSet := make(map[string]struct{})
		voidedSet := make(map[string]struct{})
		runningIDs := make([]string, 0)
		for _, a := range lockedAttempts {
			switch a.Status {
			case model.AttemptStatusSubmitted:
				submittedSet[a.ParticipantID] = struct{}{}
			case model.AttemptStatusVoided:
				voidedSet[a.ParticipantID] = struct{}{}
			case model.AttemptStatusRunning:
				runningIDs = append(runningIDs, a.AttemptID)
			}
		}

		if len(submittedSet) > 0 {
			blockedNames := make([]string, 0, len(submittedSet))
			for _, pid := range foundIDs {
				if _, ok := submittedSet[pid]; ok {
					name := nameByID[pid]
					if name == "" {
						name = pid
					}
					blockedNames = append(blockedNames, name)
				}
			}
			return NewBizError(fmt.Sprintf("以下考生已交卷，禁止移除：%s（如需移除请先作废其答卷）", strings.Join(blockedNames, "、")))
		}
		if len(voidedSet) > 0 {
			blockedNames := make([]string, 0, len(voidedSet))
			for _, pid := range foundIDs {
				if _, ok := voidedSet[pid]; ok {
					name := nameByID[pid]
					if name == "" {
						name = pid
					}
					blockedNames = append(blockedNames, name)
				}
			}
			return NewBizError(fmt.Sprintf("以下考生存在历史作废答卷，为保留成绩审计快照禁止移除：%s", strings.Join(blockedNames, "、")))
		}

		cleanedRunning, err = s.participants.DeleteLockedRunningAttempts(txCtx, runningIDs)
		if err != nil {
			return WrapBizError("清理考生进行中答卷失败", err)
		}
		if err := s.participants.DeleteByIDs(txCtx, examID, foundIDs); err != nil {
			return WrapBizError("移除考生名单失败", err)
		}
		deletedCount = len(foundIDs)
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &ExamParticipantDelResult{
		DeletedCount:           deletedCount,
		CleanedRunningAttempts: cleanedRunning,
	}, nil
}

// ImportParticipantsFromExcel 从 Excel 批量导入本场考核考生名单（事务外全量校验 + 匹配系统人员，事务内幂等去重写入）。
func (s *TheoryExamService) ImportParticipantsFromExcel(ctx context.Context, examID string, fileBytes []byte) (*ExamParticipantImportResult, error) {
	examID = strings.TrimSpace(examID)
	if examID == "" {
		return nil, NewBizError("请提供考核场次 ID")
	}
	if len(fileBytes) == 0 {
		return nil, NewBizError("上传的 Excel 文件为空")
	}
	if _, err := s.exams.GetByID(ctx, examID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewBizError("考核场次不存在或已删除")
		}
		return nil, WrapBizError("查询考核场次失败", err)
	}

	parsed, rowErrors, err := parseParticipantImportExcel(fileBytes)
	if err != nil {
		return nil, err
	}
	if len(parsed) == 0 && len(rowErrors) == 0 {
		return nil, NewBizError("Excel 中没有可导入的考生数据")
	}
	totalCount := len(parsed) + len(rowErrors)
	if len(rowErrors) > 0 {
		return nil, NewBizDataError("Excel 名单校验未通过，未导入任何记录", ExamParticipantImportResult{
			TotalCount:   totalCount,
			AddedCount:   0,
			SkippedCount: 0,
			Errors:       rowErrors,
		})
	}

	// 事务外按证件号批量匹配系统已有人员，自动回填 user_id 与缺省部门。
	identityNos := make([]string, 0, len(parsed))
	for _, row := range parsed {
		identityNos = append(identityNos, row.identityNo)
	}
	matchedUsers, err := s.users.ListByIdentityNos(ctx, identityNos)
	if err != nil {
		return nil, WrapBizError("按证件号匹配系统人员失败", err)
	}
	userByIDNo := make(map[string]model.User, len(matchedUsers))
	for _, u := range matchedUsers {
		if key := strings.ToUpper(strings.TrimSpace(u.IdentityNo)); key != "" {
			userByIDNo[key] = u
		}
	}

	candidates := make([]model.ExamParticipant, 0, len(parsed))
	for _, item := range parsed {
		userID := ""
		deptName := item.deptName
		userCode := item.userCode
		if u, ok := userByIDNo[item.identityNo]; ok {
			userID = u.UserID
			if deptName == "" {
				deptName = strings.TrimSpace(u.DeptName)
			}
			if userCode == "" {
				userCode = strings.TrimSpace(u.Account)
			}
		}
		if userCode == "" {
			userCode = item.identityNo
		}
		candidates = append(candidates, model.ExamParticipant{
			ParticipantID: uuid.NewString(),
			ExamID:        examID,
			UserID:        userID,
			IdentityNo:    item.identityNo,
			UserName:      item.userName,
			UserCode:      userCode,
			DeptName:      deptName,
		})
	}

	inserted, skipped, err := s.insertParticipantsDedup(ctx, examID, candidates)
	if err != nil {
		return nil, err
	}
	return &ExamParticipantImportResult{
		TotalCount:   len(parsed),
		AddedCount:   len(inserted),
		SkippedCount: skipped,
		Errors:       []ImportParticipantRowError{},
	}, nil
}

// insertParticipantsDedup 在事务内锁定考核场次，过滤已存在考生后批量写入新考生快照。
func (s *TheoryExamService) insertParticipantsDedup(ctx context.Context, examID string, candidates []model.ExamParticipant) ([]model.ExamParticipant, int, error) {
	var toInsert []model.ExamParticipant
	var skipped int

	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		if _, err := s.exams.GetByIDForUpdate(txCtx, examID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NewBizError("考核场次不存在或已删除")
			}
			return WrapBizError("锁定考核场次失败", err)
		}

		userIDs := make([]string, 0, len(candidates))
		identityNos := make([]string, 0, len(candidates))
		for _, c := range candidates {
			if c.UserID != "" {
				userIDs = append(userIDs, c.UserID)
			}
			if c.IdentityNo != "" {
				identityNos = append(identityNos, c.IdentityNo)
			}
		}

		existedUsers, err := s.participants.FindExistingUserIDs(txCtx, examID, userIDs)
		if err != nil {
			return WrapBizError("校验已有考生名单失败", err)
		}
		existedIDs, err := s.participants.FindExistingIdentityNos(txCtx, examID, identityNos)
		if err != nil {
			return WrapBizError("校验已有考生证件号失败", err)
		}

		toInsert = make([]model.ExamParticipant, 0, len(candidates))
		skipped = 0
		for _, c := range candidates {
			if c.UserID != "" {
				if _, ok := existedUsers[c.UserID]; ok {
					skipped++
					continue
				}
			}
			if c.IdentityNo != "" {
				if _, ok := existedIDs[c.IdentityNo]; ok {
					skipped++
					continue
				}
			}
			if c.UserID != "" {
				existedUsers[c.UserID] = struct{}{}
			}
			if c.IdentityNo != "" {
				existedIDs[c.IdentityNo] = struct{}{}
			}
			toInsert = append(toInsert, c)
		}

		if err := s.participants.CreateInBatches(txCtx, toInsert, 100); err != nil {
			return WrapBizError("批量写入考生名单失败", err)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return toInsert, skipped, nil
}

// ---------- Excel 解析与导入模板生成 ----------

// parsedImportParticipant Excel 解析后的单行考生记录。
type parsedImportParticipant struct {
	row        int
	userName   string
	identityNo string
	userCode   string
	deptName   string
}

// parseParticipantImportExcel 解析考生名单导入 Excel 并完成逐行字段与文件内去重校验。
func parseParticipantImportExcel(fileBytes []byte) ([]parsedImportParticipant, []ImportParticipantRowError, error) {
	f, err := excelize.OpenReader(bytes.NewReader(fileBytes))
	if err != nil {
		return nil, nil, NewBizError("无法解析 Excel 文件，请确认上传的是有效的 .xlsx 文件")
	}
	defer func() { _ = f.Close() }()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, nil, NewBizError("Excel 中不包含工作表")
	}
	targetSheet := sheets[0]
	for _, name := range sheets {
		if strings.TrimSpace(name) == "模板数据" {
			targetSheet = name
			break
		}
	}
	rows, err := f.GetRows(targetSheet)
	if err != nil {
		return nil, nil, WrapBizError("读取 Excel 数据失败", err)
	}
	if len(rows) < 2 {
		return nil, nil, NewBizError("Excel 缺少表头或数据行")
	}

	colIdx := mapParticipantImportHeaders(rows[0])
	if _, ok := colIdx["user_name"]; !ok {
		return nil, nil, NewBizError("Excel 表头缺少必填列：姓名")
	}
	if _, ok := colIdx["identity_no"]; !ok {
		return nil, nil, NewBizError("Excel 表头缺少必填列：证件号（或身份证号/工号）")
	}

	parsed := make([]parsedImportParticipant, 0, len(rows)-1)
	rowErrors := make([]ImportParticipantRowError, 0)
	seenIdentity := make(map[string]int)

	for i := 1; i < len(rows); i++ {
		excelRow := i + 1
		row := rows[i]
		if isBlankRow(row) {
			continue
		}

		userName := cellValue(row, colIdx, "user_name")
		identityNo := strings.ToUpper(cellValue(row, colIdx, "identity_no"))
		userCode := cellValue(row, colIdx, "user_code")
		deptName := cellValue(row, colIdx, "dept_name")

		reasons := make([]string, 0)
		if userName == "" {
			reasons = append(reasons, "姓名不能为空")
		}
		if identityNo == "" {
			reasons = append(reasons, "证件号不能为空")
		} else if prevRow, dup := seenIdentity[identityNo]; dup {
			reasons = append(reasons, fmt.Sprintf("证件号 %q 与第 %d 行重复", identityNo, prevRow))
		} else {
			seenIdentity[identityNo] = excelRow
		}

		if len(reasons) > 0 {
			rowErrors = append(rowErrors, ImportParticipantRowError{
				Row:    excelRow,
				Reason: strings.Join(reasons, "；"),
			})
			continue
		}

		parsed = append(parsed, parsedImportParticipant{
			row:        excelRow,
			userName:   userName,
			identityNo: identityNo,
			userCode:   userCode,
			deptName:   deptName,
		})
	}
	return parsed, rowErrors, nil
}

// mapParticipantImportHeaders 将考生名单 Excel 表头映射为标准字段键。
func mapParticipantImportHeaders(header []string) map[string]int {
	idx := make(map[string]int)
	for i, raw := range header {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff")))
		key = strings.TrimRight(key, "*＊")
		key = strings.TrimSpace(key)
		switch key {
		case "姓名", "考生姓名", "name", "user_name":
			idx["user_name"] = i
		case "证件号", "身份证号", "工号", "identity_no":
			idx["identity_no"] = i
		case "考号", "考生编号", "准考证号", "编号", "user_code":
			idx["user_code"] = i
		case "部门", "单位", "所属部门", "所属单位", "dept_name":
			idx["dept_name"] = i
		}
	}
	return idx
}

// BuildParticipantImportTemplate 生成考核考生名单 Excel 导入模板字节流。
func BuildParticipantImportTemplate() ([]byte, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	const guideSheet = "填写说明"
	const dataSheet = "模板数据"

	defaultSheet := f.GetSheetName(0)
	if err := f.SetSheetName(defaultSheet, guideSheet); err != nil {
		return nil, WrapBizError("创建导入模板失败", err)
	}
	dataIdx, err := f.NewSheet(dataSheet)
	if err != nil {
		return nil, WrapBizError("创建导入模板失败", err)
	}

	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#1F2937"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E8F1FF"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	textStyle, _ := f.NewStyle(&excelize.Style{
		NumFmt:    49, // 文本格式，避免长身份证号被科学计数法截断
		Alignment: &excelize.Alignment{Vertical: "center"},
	})

	// 填写说明页
	_ = f.SetCellValue(guideSheet, "A1", "考核考生名单导入模板填写说明")
	_ = f.SetCellValue(guideSheet, "A2", "1. 请在「模板数据」工作表第 2 行起填写考生信息，第 1 行表头请勿修改。")
	_ = f.SetCellValue(guideSheet, "A3", "2. 姓名*、证件号* 为必填项；证件号自动转大写，用于扫码登录后精准匹配考生身份。")
	_ = f.SetCellValue(guideSheet, "A4", "3. 考号、部门为选填项；若证件号在系统人员库中已存在，导入时会自动关联系统账号并补全缺省部门。")
	_ = f.SetCellValue(guideSheet, "A5", "4. 重复导入已在名单中的考生会自动跳过，不会重复创建。")
	_ = f.SetColWidth(guideSheet, "A", "A", 90)

	// 模板数据页
	headers := []string{"姓名*", "证件号*", "考号", "部门"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(dataSheet, cell, h)
		_ = f.SetCellStyle(dataSheet, cell, cell, headerStyle)
	}
	examples := [][]string{
		{"张三", "110101199001011234", "2026001", "一中队"},
		{"李四", "110101199202025678", "2026002", "二中队"},
	}
	for r, row := range examples {
		for c, val := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+2)
			_ = f.SetCellValue(dataSheet, cell, val)
			_ = f.SetCellStyle(dataSheet, cell, cell, textStyle)
		}
	}
	_ = f.SetColWidth(dataSheet, "A", "A", 16)
	_ = f.SetColWidth(dataSheet, "B", "B", 26)
	_ = f.SetColWidth(dataSheet, "C", "C", 18)
	_ = f.SetColWidth(dataSheet, "D", "D", 24)
	_ = f.SetRowHeight(dataSheet, 1, 24)
	f.SetActiveSheet(dataIdx)

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, WrapBizError("生成考生名单导入模板失败", err)
	}
	return buf.Bytes(), nil
}

// ---------- 辅助函数 ----------

// dedupNonEmptyStrings 去除空白并保持原始顺序去重。
func dedupNonEmptyStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// attemptStatusName 返回答卷状态的中文名称（0 表示未开考）。
func attemptStatusName(status int16) string {
	switch status {
	case 0:
		return "未开考"
	case model.AttemptStatusRunning:
		return "进行中"
	case model.AttemptStatusSubmitted:
		return "已交卷"
	case model.AttemptStatusVoided:
		return "已作废"
	default:
		return "未知"
	}
}

// toExamParticipantDTO 将考生快照模型与最新答卷摘要组装为 ExamParticipantDTO。
func toExamParticipantDTO(p model.ExamParticipant, brief repo.ParticipantAttemptBrief) ExamParticipantDTO {
	return ExamParticipantDTO{
		ParticipantID:     p.ParticipantID,
		ExamID:            p.ExamID,
		UserID:            p.UserID,
		IdentityNo:        p.IdentityNo,
		UserName:          p.UserName,
		UserCode:          p.UserCode,
		DeptName:          p.DeptName,
		AttemptID:         brief.AttemptID,
		AttemptStatus:     int(brief.Status),
		AttemptStatusName: attemptStatusName(brief.Status),
		Score:             brief.Score,
		LevelCode:         brief.LevelCode,
		CreateAt:          FormatTime(p.CreateAt),
		UpdateAt:          FormatTime(p.UpdateAt),
	}
}
