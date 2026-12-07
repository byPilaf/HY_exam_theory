package service

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"exam-theory/internal/model"
	"exam-theory/internal/port"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"
)

const (
	maxUserImportRows         = 2000     // 单次人员 Excel 导入最大数据行数
	maxUserImportUnzipBytes   = 50 << 20 // 人员导入 .xlsx 解压后总大小上限（50MB，防 Zip 炸弹）
	maxUserImportUnzipXMLSize = 16 << 20 // 人员导入 .xlsx 单个 XML 解压上限（16MB）
)

// ImportUserRowError Excel 批量导入人员的逐行错误明细。
type ImportUserRowError struct {
	Row    int    `json:"row"`    // Excel 行号（从 2 开始）
	Reason string `json:"reason"` // 失败原因说明
}

// ImportUserResult Excel 批量导入人员结果。
type ImportUserResult struct {
	TotalCount    int                  `json:"total_count"`    // 参与导入的数据总行数
	ImportedCount int                  `json:"imported_count"` // 实际写入成功行数
	Errors        []ImportUserRowError `json:"errors"`         // 校验失败明细（为空表示全部成功）
}

// parsedImportUser Excel 解析后的单行待导入人员记录。
type parsedImportUser struct {
	row        int
	account    string
	identityNo string
	name       string
	deptID     string
	deptName   string
	role       string
	status     int16
	password   string
}

// ImportFromExcel 从 Excel 文件批量导入人员：先在事务外全量解析与校验，全部通过后再事务批量写入。
func (s *UserService) ImportFromExcel(ctx context.Context, operator port.Principal, fileBytes []byte, defaultPassword string) (*ImportUserResult, error) {
	if len(fileBytes) == 0 {
		return nil, NewBizError("上传的 Excel 文件为空")
	}
	fallbackPwd := strings.TrimSpace(defaultPassword)
	if fallbackPwd != "" {
		if err := validatePassword("默认密码", fallbackPwd); err != nil {
			return nil, err
		}
	}

	parsed, rowErrors, err := parseUserImportExcel(fileBytes, fallbackPwd, operator.HasAnyRole(port.RoleAdmin))
	if err != nil {
		return nil, err
	}
	if len(parsed) == 0 && len(rowErrors) == 0 {
		return nil, NewBizError("Excel 中没有可导入的人员数据")
	}

	totalCount := len(parsed) + len(rowErrors)
	if len(rowErrors) > 0 {
		return nil, NewBizDataError("Excel 数据校验未通过，未导入任何记录", ImportUserResult{
			TotalCount:    totalCount,
			ImportedCount: 0,
			Errors:        rowErrors,
		})
	}

	accounts := make([]string, 0, len(parsed))
	identityNos := make([]string, 0, len(parsed))
	for _, item := range parsed {
		if item.account != "" {
			accounts = append(accounts, item.account)
		}
		if item.identityNo != "" {
			identityNos = append(identityNos, item.identityNo)
		}
	}

	// 事务外预检数据库冲突，避免存在冲突时浪费 bcrypt 计算耗时。
	if conflicts, err := s.checkImportConflicts(ctx, parsed, accounts, identityNos); err != nil {
		return nil, err
	} else if len(conflicts) > 0 {
		return nil, NewBizDataError("存在与系统已有人员冲突的数据，未导入任何记录", ImportUserResult{
			TotalCount:    len(parsed),
			ImportedCount: 0,
			Errors:        conflicts,
		})
	}

	// 若配置了部门树，尝试按全路径或唯一部门名自动回填 dept_id（重名时提示填写全路径）。
	if s.depts != nil {
		allDepts, err := s.depts.ListAll(ctx)
		if err != nil {
			return nil, WrapBizError("查询部门树失败", err)
		}
		if deptErrors := resolveImportDepts(parsed, allDepts); len(deptErrors) > 0 {
			return nil, NewBizDataError("Excel 部门信息存在歧义，未导入任何记录", ImportUserResult{
				TotalCount:    len(parsed),
				ImportedCount: 0,
				Errors:        deptErrors,
			})
		}
	}

	// 在事务外完成全部密码哈希计算，缩短事务持锁时间。
	usersToCreate := make([]model.User, 0, len(parsed))
	for _, item := range parsed {
		hash, err := bcrypt.GenerateFromPassword([]byte(item.password), bcrypt.DefaultCost)
		if err != nil {
			return nil, WrapBizError(fmt.Sprintf("第 %d 行密码加密失败", item.row), err)
		}
		usersToCreate = append(usersToCreate, model.User{
			UserID:       uuid.NewString(),
			Source:       model.UserSourceLocal,
			IdentityNo:   item.identityNo,
			Account:      item.account,
			PasswordHash: string(hash),
			Name:         item.name,
			DeptID:       item.deptID,
			DeptName:     item.deptName,
			Role:         item.role,
			Status:       item.status,
		})
	}

	err = s.tx.InTx(ctx, func(txCtx context.Context) error {
		conflicts, err := s.checkImportConflicts(txCtx, parsed, accounts, identityNos)
		if err != nil {
			return err
		}
		if len(conflicts) > 0 {
			return NewBizDataError("存在与系统已有人员冲突的数据，未导入任何记录", ImportUserResult{
				TotalCount:    len(parsed),
				ImportedCount: 0,
				Errors:        conflicts,
			})
		}
		if err := s.users.CreateInBatches(txCtx, usersToCreate, 100); err != nil {
			return WrapBizError("批量写入人员失败", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &ImportUserResult{
		TotalCount:    len(usersToCreate),
		ImportedCount: len(usersToCreate),
		Errors:        []ImportUserRowError{},
	}, nil
}

// checkImportConflicts 检查待导入数据与数据库中未软删记录的账号/证件号冲突（含跨字段冲突）。
func (s *UserService) checkImportConflicts(ctx context.Context, parsed []parsedImportUser, accounts, identityNos []string) ([]ImportUserRowError, error) {
	allAccountsQuery := make([]string, 0, len(accounts)+len(identityNos))
	allAccountsQuery = append(allAccountsQuery, accounts...)
	allAccountsQuery = append(allAccountsQuery, identityNos...)

	allIdentityQuery := make([]string, 0, len(identityNos)+len(accounts))
	allIdentityQuery = append(allIdentityQuery, identityNos...)
	for _, acc := range accounts {
		allIdentityQuery = append(allIdentityQuery, strings.ToUpper(acc))
	}

	existedAccounts, err := s.users.FindExistingAccounts(ctx, allAccountsQuery)
	if err != nil {
		return nil, WrapBizError("校验账号冲突失败", err)
	}
	existedIDs, err := s.users.FindExistingIdentityNos(ctx, allIdentityQuery)
	if err != nil {
		return nil, WrapBizError("校验证件号冲突失败", err)
	}
	conflicts := make([]ImportUserRowError, 0)
	for _, item := range parsed {
		reasons := make([]string, 0, 2)
		if item.account != "" {
			if _, ok := existedAccounts[item.account]; ok {
				reasons = append(reasons, fmt.Sprintf("登录账号 %q 已存在", item.account))
			} else if _, ok := existedIDs[strings.ToUpper(item.account)]; ok {
				reasons = append(reasons, fmt.Sprintf("登录账号 %q 与已有人员证件号冲突", item.account))
			}
		}
		if item.identityNo != "" {
			if _, ok := existedIDs[item.identityNo]; ok {
				reasons = append(reasons, fmt.Sprintf("证件号 %q 已存在", item.identityNo))
			} else if _, ok := existedAccounts[item.identityNo]; ok {
				reasons = append(reasons, fmt.Sprintf("证件号 %q 与已有人员登录账号冲突", item.identityNo))
			}
		}
		if len(reasons) > 0 {
			conflicts = append(conflicts, ImportUserRowError{
				Row:    item.row,
				Reason: strings.Join(reasons, "；"),
			})
		}
	}
	return conflicts, nil
}

// parseUserImportExcel 解析人员导入 Excel 并完成逐行字段与文件内去重校验。
func parseUserImportExcel(fileBytes []byte, fallbackPwd string, canAssignAdmin bool) ([]parsedImportUser, []ImportUserRowError, error) {
	f, err := excelize.OpenReader(bytes.NewReader(fileBytes), excelize.Options{
		UnzipSizeLimit:    maxUserImportUnzipBytes,
		UnzipXMLSizeLimit: maxUserImportUnzipXMLSize,
	})
	if err != nil {
		return nil, nil, NewBizError("无法解析 Excel 文件，请确认上传的是有效的 .xlsx 文件且体积未超限")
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

	colIdx := mapUserImportHeaders(rows[0])
	if _, ok := colIdx["name"]; !ok {
		return nil, nil, NewBizError("Excel 表头缺少必填列：姓名")
	}
	_, hasAccount := colIdx["account"]
	_, hasIdentity := colIdx["identity_no"]
	if !hasAccount && !hasIdentity {
		return nil, nil, NewBizError("Excel 表头至少需要包含“账号”或“证件号”列")
	}

	parsed := make([]parsedImportUser, 0, len(rows)-1)
	rowErrors := make([]ImportUserRowError, 0)
	seenAccount := make(map[string]int)
	seenIdentity := make(map[string]int)
	nonBlankRows := 0

	for i := 1; i < len(rows); i++ {
		excelRow := i + 1
		row := rows[i]
		if isBlankRow(row) {
			continue
		}
		nonBlankRows++
		if nonBlankRows > maxUserImportRows {
			return nil, nil, NewBizError(fmt.Sprintf("单次最多导入 %d 名人员，请拆分 Excel 后分批导入", maxUserImportRows))
		}

		name := cellValue(row, colIdx, "name")
		account := cellValue(row, colIdx, "account")
		identityNo := strings.ToUpper(cellValue(row, colIdx, "identity_no"))
		deptName := cellValue(row, colIdx, "dept_name")
		roleRaw := cellValue(row, colIdx, "role")
		pwdRaw := cellValue(row, colIdx, "password")
		statusRaw := cellValue(row, colIdx, "status")

		reasons := make([]string, 0)
		if name == "" {
			reasons = append(reasons, "姓名不能为空")
		} else if utf8.RuneCountInString(name) > 64 {
			reasons = append(reasons, "姓名不能超过 64 个字符")
		}
		if account == "" && identityNo == "" {
			reasons = append(reasons, "账号与证件号至少填写一项")
		}
		if account == "" && identityNo != "" {
			account = identityNo
		}
		if utf8.RuneCountInString(account) > 64 {
			reasons = append(reasons, "登录账号不能超过 64 个字符")
		}
		if utf8.RuneCountInString(identityNo) > 64 {
			reasons = append(reasons, "证件号不能超过 64 个字符")
		}
		if utf8.RuneCountInString(deptName) > 200 {
			reasons = append(reasons, "所属部门不能超过 200 个字符")
		}

		role, ok := parseImportRole(roleRaw)
		if !ok {
			reasons = append(reasons, fmt.Sprintf("角色 %q 不合法", roleRaw))
		} else if role == port.RoleAdmin && !canAssignAdmin {
			reasons = append(reasons, "仅系统管理员可导入管理员角色")
		}

		status, ok := parseImportStatus(statusRaw)
		if !ok {
			reasons = append(reasons, fmt.Sprintf("状态 %q 不合法", statusRaw))
		}

		// 密码优先级：行内密码 > 显式指定的默认密码 > 身份证/证件号后 6 位 > 兜底默认密码 123456。
		pwd := pwdRaw
		if pwd == "" {
			if fallbackPwd != "" {
				pwd = fallbackPwd
			} else if defPwd, ok := defaultPasswordFromIdentity(identityNo); ok {
				pwd = defPwd
			} else {
				pwd = defaultImportPassword
			}
		}
		if err := validatePassword("密码", pwd); err != nil {
			reasons = append(reasons, err.Error())
		}

		if account != "" {
			if prevRow, dup := seenAccount[account]; dup {
				reasons = append(reasons, fmt.Sprintf("账号 %q 与第 %d 行重复", account, prevRow))
			} else {
				seenAccount[account] = excelRow
			}
		}
		if identityNo != "" {
			if prevRow, dup := seenIdentity[identityNo]; dup {
				reasons = append(reasons, fmt.Sprintf("证件号 %q 与第 %d 行重复", identityNo, prevRow))
			} else {
				seenIdentity[identityNo] = excelRow
			}
		}

		if len(reasons) > 0 {
			rowErrors = append(rowErrors, ImportUserRowError{
				Row:    excelRow,
				Reason: strings.Join(reasons, "；"),
			})
			continue
		}

		parsed = append(parsed, parsedImportUser{
			row:        excelRow,
			account:    account,
			identityNo: identityNo,
			name:       name,
			deptName:   deptName,
			role:       role,
			status:     status,
			password:   pwd,
		})
	}
	return parsed, rowErrors, nil
}

// mapUserImportHeaders 将表头名称映射为标准字段键。
func mapUserImportHeaders(header []string) map[string]int {
	idx := make(map[string]int)
	for i, raw := range header {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff")))
		key = strings.TrimRight(key, "*＊")
		key = strings.TrimSpace(key)
		switch key {
		case "姓名", "name":
			idx["name"] = i
		case "账号", "登录账号", "用户名", "account":
			idx["account"] = i
		case "证件号", "身份证号", "工号", "考号", "identity_no":
			idx["identity_no"] = i
		case "部门", "单位", "所属部门", "所属单位", "dept_name":
			idx["dept_name"] = i
		case "角色", "人员角色", "role":
			idx["role"] = i
		case "密码", "初始密码", "password":
			idx["password"] = i
		case "状态", "status":
			idx["status"] = i
		}
	}
	return idx
}

func cellValue(row []string, colIdx map[string]int, key string) string {
	pos, ok := colIdx[key]
	if !ok || pos < 0 || pos >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[pos])
}

func isBlankRow(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

func parseImportRole(raw string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "考生", "学员", "examinee":
		return port.RoleExaminee, true
	case "考务", "教员", "考务教员", "管理员(考务)", "manager":
		return port.RoleManager, true
	case "管理员", "系统管理员", "admin":
		return port.RoleAdmin, true
	default:
		return "", false
	}
}

func parseImportStatus(raw string) (int16, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "1", "正常", "启用", "active":
		return model.UserStatusActive, true
	case "0", "停用", "禁用", "disabled":
		return model.UserStatusDisabled, true
	default:
		return 0, false
	}
}
