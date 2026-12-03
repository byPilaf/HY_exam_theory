package service

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"exam-theory/internal/db"
	"exam-theory/internal/model"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"
)

const (
	minPasswordLength     = 6        // 密码最小长度
	defaultImportPassword = "123456" // Excel 导入未填密码时的兜底初始密码
)

// UserService 人员管理与密码维护业务服务。
type UserService struct {
	tx    db.TxManager   // 事务管理器
	users *repo.UserRepo // 人员数据访问层
	depts *repo.DeptRepo // 部门数据访问层（用于 dept_id 校验与子树筛选）
}

// NewUserService 创建人员业务服务实例。
func NewUserService(tx db.TxManager, users *repo.UserRepo, depts *repo.DeptRepo) *UserService {
	return &UserService{tx: tx, users: users, depts: depts}
}

// UserDTO 对外返回的人员视图结构（不含密码哈希，时间统一格式化）。
type UserDTO struct {
	UserID     string `json:"user_id"`               // 人员主键 UUID
	Source     string `json:"source"`                // 人员来源：local / host
	ExternalID string `json:"external_id,omitempty"` // 外部宿主系统用户 ID
	IdentityNo string `json:"identity_no"`           // 证件号/工号（大写）
	Account    string `json:"account"`               // 登录账号
	Name       string `json:"name"`                  // 姓名
	DeptID     string `json:"dept_id"`               // 所属部门 ID
	DeptName   string `json:"dept_name"`             // 所属部门/单位名称
	Role       string `json:"role"`                  // 角色编码：admin / manager / examinee
	RoleName   string `json:"role_name"`             // 角色中文名称：管理员 / 考务教员 / 考生
	Status     int16  `json:"status"`                // 状态：1 正常 / 0 停用
	CreateAt   string `json:"create_at"`             // 创建时间（YYYY-MM-DD HH:mm:ss）
	UpdateAt   string `json:"update_at"`             // 更新时间（YYYY-MM-DD HH:mm:ss）
}

// ToUserDTO 将数据库人员模型转换为对外视图对象。
func ToUserDTO(u model.User) UserDTO {
	return UserDTO{
		UserID:     u.UserID,
		Source:     u.Source,
		ExternalID: u.ExternalID,
		IdentityNo: u.IdentityNo,
		Account:    u.Account,
		Name:       u.Name,
		DeptID:     u.DeptID,
		DeptName:   u.DeptName,
		Role:       u.Role,
		RoleName:   port.RoleName(u.Role),
		Status:     u.Status,
		CreateAt:   FormatTime(u.CreateAt),
		UpdateAt:   FormatTime(u.UpdateAt),
	}
}

// CreateUserInput 新增人员请求参数。
type CreateUserInput struct {
	Account    string `json:"account"`     // 登录账号（与证件号至少填一项）
	Password   string `json:"password"`    // 初始密码（留空时默认取身份证/证件号后 6 位）
	Name       string `json:"name"`        // 姓名（必填）
	IdentityNo string `json:"identity_no"` // 证件号/工号（自动转大写）
	DeptID     string `json:"dept_id"`     // 所属部门 ID（可选，传了自动同步部门名称）
	DeptName   string `json:"dept_name"`   // 所属部门/单位名称（未传 dept_id 时可手填）
	Role       string `json:"role"`        // 角色（默认 examinee）
	Status     *int16 `json:"status"`      // 状态（默认 1 正常）
}

// UpdateUserInput 编辑人员请求参数。
type UpdateUserInput struct {
	UserID     string `json:"user_id"`     // 人员主键 UUID（必填）
	Account    string `json:"account"`     // 登录账号（与证件号至少填一项）
	Name       string `json:"name"`        // 姓名（必填）
	IdentityNo string `json:"identity_no"` // 证件号/工号（自动转大写）
	DeptID     string `json:"dept_id"`     // 所属部门 ID（可选，传了自动同步部门名称）
	DeptName   string `json:"dept_name"`   // 所属部门/单位名称
	Role       string `json:"role"`        // 角色：admin / manager / examinee
	Status     *int16 `json:"status"`      // 状态：1 正常 / 0 停用（nil 时保持原值）
}

// ListUserInput 人员分页查询参数。
type ListUserInput struct {
	repo.PageQuery
	Keyword  string `json:"keyword"`   // 关键字（姓名/账号/证件号/部门）
	DeptID   string `json:"dept_id"`   // 部门 ID 筛选（自动包含子孙部门）
	DeptName string `json:"dept_name"` // 部门名称模糊筛选
	Role     string `json:"role"`      // 角色筛选
	Status   *int16 `json:"status"`    // 状态筛选
}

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

// ChangePassword 校验当前用户原密码并更新为新密码。
func (s *UserService) ChangePassword(ctx context.Context, userID, oldPassword, newPassword string) error {
	if strings.TrimSpace(oldPassword) == "" {
		return NewBizError("请输入原密码")
	}
	if len(newPassword) < minPasswordLength {
		return NewBizError(fmt.Sprintf("新密码长度不能少于 %d 位", minPasswordLength))
	}
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		if repo.IsNotFound(err) {
			return NewBizError("当前账号不存在")
		}
		return WrapBizError("查询账号信息失败", err)
	}
	if user.Status != model.UserStatusActive {
		return NewBizError("当前账号已停用")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(oldPassword)); err != nil {
		return NewBizError("原密码不正确")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return WrapBizError("加密新密码失败", err)
	}
	if err := s.users.UpdatePassword(ctx, user.UserID, string(hash)); err != nil {
		return WrapBizError("更新密码失败", err)
	}
	return nil
}

// Create 新增人员，执行唯一性校验、角色权限校验与密码加密。
func (s *UserService) Create(ctx context.Context, operator port.Principal, input CreateUserInput) (*UserDTO, error) {
	account := strings.TrimSpace(input.Account)
	identityNo := strings.ToUpper(strings.TrimSpace(input.IdentityNo))
	name := strings.TrimSpace(input.Name)
	deptID := strings.TrimSpace(input.DeptID)
	deptName := strings.TrimSpace(input.DeptName)
	role := strings.TrimSpace(input.Role)
	if role == "" {
		role = port.RoleExaminee
	}
	status := model.UserStatusActive
	if input.Status != nil {
		status = *input.Status
	}

	if name == "" {
		return nil, NewBizError("姓名不能为空")
	}
	if account == "" && identityNo == "" {
		return nil, NewBizError("登录账号与证件号至少填写一项")
	}
	// 默认支持以身份证号/证件号作为登录账号。
	if account == "" && identityNo != "" {
		account = identityNo
	}
	if !isValidRole(role) {
		return nil, NewBizError("角色不合法，仅支持 admin / manager / examinee")
	}
	if !isValidStatus(status) {
		return nil, NewBizError("状态值不合法，仅支持 0（停用）或 1（正常）")
	}
	if role == port.RoleAdmin && !operator.HasAnyRole(port.RoleAdmin) {
		return nil, NewBizError("仅系统管理员可创建管理员账号")
	}
	password := input.Password
	if password == "" {
		if defPwd, ok := defaultPasswordFromIdentity(identityNo); ok {
			password = defPwd
		} else {
			return nil, NewBizError(fmt.Sprintf("请填写至少 %d 位初始密码，或提供至少 6 位身份证号/证件号以默认使用后 6 位", minPasswordLength))
		}
	} else if len(password) < minPasswordLength {
		return nil, NewBizError(fmt.Sprintf("初始密码长度不能少于 %d 位", minPasswordLength))
	}

	// bcrypt 哈希计算放在事务之外，避免拉长事务持锁时间。
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, WrapBizError("加密密码失败", err)
	}

	user := &model.User{
		UserID:       uuid.NewString(),
		Source:       model.UserSourceLocal,
		IdentityNo:   identityNo,
		Account:      account,
		PasswordHash: string(hash),
		Name:         name,
		DeptID:       deptID,
		DeptName:     deptName,
		Role:         role,
		Status:       status,
	}

	err = s.tx.InTx(ctx, func(txCtx context.Context) error {
		if deptID != "" && s.depts != nil {
			dept, err := s.depts.GetByID(txCtx, deptID)
			if err != nil {
				if repo.IsNotFound(err) {
					return NewBizError("所选部门不存在")
				}
				return WrapBizError("查询部门信息失败", err)
			}
			user.DeptName = dept.DeptName
		}
		if account != "" {
			exists, err := s.users.ExistsByAccount(txCtx, account, "")
			if err != nil {
				return WrapBizError("校验账号唯一性失败", err)
			}
			if exists {
				return NewBizError("登录账号已存在")
			}
		}
		if identityNo != "" {
			exists, err := s.users.ExistsByIdentityNo(txCtx, identityNo, "")
			if err != nil {
				return WrapBizError("校验证件号唯一性失败", err)
			}
			if exists {
				return NewBizError("证件号已存在")
			}
		}
		if err := s.users.Create(txCtx, user); err != nil {
			return WrapBizError("保存人员失败", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dto := ToUserDTO(*user)
	return &dto, nil
}

// Update 编辑人员资料，使用显式 Select 白名单更新，防止零值被忽略。
func (s *UserService) Update(ctx context.Context, operator port.Principal, input UpdateUserInput) (*UserDTO, error) {
	userID := strings.TrimSpace(input.UserID)
	account := strings.TrimSpace(input.Account)
	identityNo := strings.ToUpper(strings.TrimSpace(input.IdentityNo))
	name := strings.TrimSpace(input.Name)
	deptID := strings.TrimSpace(input.DeptID)
	deptName := strings.TrimSpace(input.DeptName)
	role := strings.TrimSpace(input.Role)

	if userID == "" {
		return nil, NewBizError("人员 ID 不能为空")
	}
	if name == "" {
		return nil, NewBizError("姓名不能为空")
	}
	if account == "" && identityNo == "" {
		return nil, NewBizError("登录账号与证件号至少填写一项")
	}
	if role != "" && !isValidRole(role) {
		return nil, NewBizError("角色不合法，仅支持 admin / manager / examinee")
	}
	if input.Status != nil && !isValidStatus(*input.Status) {
		return nil, NewBizError("状态值不合法，仅支持 0（停用）或 1（正常）")
	}

	var updated *model.User
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		existing, err := s.users.GetByID(txCtx, userID)
		if err != nil {
			if repo.IsNotFound(err) {
				return NewBizError("人员不存在")
			}
			return WrapBizError("查询人员失败", err)
		}

		isAdminOp := operator.HasAnyRole(port.RoleAdmin)
		if existing.Role == port.RoleAdmin && !isAdminOp {
			return NewBizError("无权编辑系统管理员账号")
		}
		targetRole := existing.Role
		if role != "" {
			targetRole = role
		}
		if targetRole == port.RoleAdmin && !isAdminOp {
			return NewBizError("仅系统管理员可分配管理员角色")
		}

		targetStatus := existing.Status
		if input.Status != nil {
			targetStatus = *input.Status
		}
		if existing.UserID == operator.UserID && targetStatus == model.UserStatusDisabled {
			return NewBizError("不能停用当前登录账号")
		}

		// 若目标原为启用中的管理员，但本次将其降级或停用，须确保至少还剩 1 名启用中的管理员。
		if existing.Role == port.RoleAdmin && existing.Status == model.UserStatusActive &&
			(targetRole != port.RoleAdmin || targetStatus != model.UserStatusActive) {
			activeAdmins, err := s.users.CountAdmins(txCtx, true)
			if err != nil {
				return WrapBizError("校验管理员数量失败", err)
			}
			if activeAdmins <= 1 {
				return NewBizError("系统至少需要保留一名启用中的管理员")
			}
		}

		if account != "" {
			exists, err := s.users.ExistsByAccount(txCtx, account, existing.UserID)
			if err != nil {
				return WrapBizError("校验账号唯一性失败", err)
			}
			if exists {
				return NewBizError("登录账号已被其他人员占用")
			}
		}
		if identityNo != "" {
			exists, err := s.users.ExistsByIdentityNo(txCtx, identityNo, existing.UserID)
			if err != nil {
				return WrapBizError("校验证件号唯一性失败", err)
			}
			if exists {
				return NewBizError("证件号已被其他人员占用")
			}
		}

		if deptID != "" && s.depts != nil {
			dept, err := s.depts.GetByID(txCtx, deptID)
			if err != nil {
				if repo.IsNotFound(err) {
					return NewBizError("所选部门不存在")
				}
				return WrapBizError("查询部门信息失败", err)
			}
			deptName = dept.DeptName
		}

		existing.Account = account
		existing.IdentityNo = identityNo
		existing.Name = name
		existing.DeptID = deptID
		existing.DeptName = deptName
		existing.Role = targetRole
		existing.Status = targetStatus
		if err := s.users.UpdateProfile(txCtx, existing); err != nil {
			return WrapBizError("更新人员信息失败", err)
		}
		updated = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	dto := ToUserDTO(*updated)
	return &dto, nil
}

// Delete 软删除指定人员，禁止删除当前登录人或系统最后一个管理员。
func (s *UserService) Delete(ctx context.Context, operator port.Principal, targetUserID string) error {
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return NewBizError("人员 ID 不能为空")
	}
	if targetUserID == operator.UserID {
		return NewBizError("不能删除当前登录账号")
	}

	return s.tx.InTx(ctx, func(txCtx context.Context) error {
		target, err := s.users.GetByID(txCtx, targetUserID)
		if err != nil {
			if repo.IsNotFound(err) {
				return NewBizError("人员不存在")
			}
			return WrapBizError("查询人员失败", err)
		}
		if target.Role == port.RoleAdmin {
			if !operator.HasAnyRole(port.RoleAdmin) {
				return NewBizError("无权删除系统管理员账号")
			}
			adminCount, err := s.users.CountAdmins(txCtx, false)
			if err != nil {
				return WrapBizError("校验管理员数量失败", err)
			}
			if adminCount <= 1 {
				return NewBizError("不能删除系统最后一个管理员账号")
			}
			if target.Status == model.UserStatusActive {
				activeAdmins, err := s.users.CountAdmins(txCtx, true)
				if err != nil {
					return WrapBizError("校验启用管理员数量失败", err)
				}
				if activeAdmins <= 1 {
					return NewBizError("系统至少需要保留一名启用中的管理员")
				}
			}
		}
		if err := s.users.SoftDelete(txCtx, target.UserID); err != nil {
			return WrapBizError("删除人员失败", err)
		}
		return nil
	})
}

// List 按筛选条件分页查询人员列表。
func (s *UserService) List(ctx context.Context, input ListUserInput) (*repo.PageResult[UserDTO], error) {
	if input.Role != "" && !isValidRole(strings.TrimSpace(input.Role)) {
		return nil, NewBizError("角色筛选参数不合法")
	}
	if input.Status != nil && !isValidStatus(*input.Status) {
		return nil, NewBizError("状态筛选参数不合法")
	}

	var deptIDs []string
	if deptID := strings.TrimSpace(input.DeptID); deptID != "" {
		if s.depts != nil {
			allDepts, err := s.depts.ListAll(ctx)
			if err != nil {
				return nil, WrapBizError("查询部门层级失败", err)
			}
			deptIDs = collectSubtreeIDsFromList(allDepts, deptID)
		} else {
			deptIDs = []string{deptID}
		}
	}

	pageRes, err := s.users.List(ctx, repo.UserListFilter{
		PageQuery: input.PageQuery,
		Keyword:   input.Keyword,
		DeptIDs:   deptIDs,
		DeptName:  input.DeptName,
		Role:      strings.TrimSpace(input.Role),
		Status:    input.Status,
	})
	if err != nil {
		return nil, WrapBizError("查询人员列表失败", err)
	}
	items := make([]UserDTO, 0, len(pageRes.List))
	for _, u := range pageRes.List {
		items = append(items, ToUserDTO(u))
	}
	return &repo.PageResult[UserDTO]{
		List:     items,
		Total:    pageRes.Total,
		Page:     pageRes.Page,
		PageSize: pageRes.PageSize,
	}, nil
}

// Info 查询单个人员详情。
func (s *UserService) Info(ctx context.Context, userID string) (*UserDTO, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, NewBizError("人员 ID 不能为空")
	}
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		if repo.IsNotFound(err) {
			return nil, NewBizError("人员不存在")
		}
		return nil, WrapBizError("查询人员详情失败", err)
	}
	dto := ToUserDTO(*user)
	return &dto, nil
}

// UpdateStatus 切换人员启用/停用状态。
func (s *UserService) UpdateStatus(ctx context.Context, operator port.Principal, targetUserID string, status int16) error {
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return NewBizError("人员 ID 不能为空")
	}
	if !isValidStatus(status) {
		return NewBizError("状态值不合法，仅支持 0（停用）或 1（正常）")
	}
	if targetUserID == operator.UserID && status == model.UserStatusDisabled {
		return NewBizError("不能停用当前登录账号")
	}

	return s.tx.InTx(ctx, func(txCtx context.Context) error {
		target, err := s.users.GetByID(txCtx, targetUserID)
		if err != nil {
			if repo.IsNotFound(err) {
				return NewBizError("人员不存在")
			}
			return WrapBizError("查询人员失败", err)
		}
		if target.Role == port.RoleAdmin && !operator.HasAnyRole(port.RoleAdmin) {
			return NewBizError("无权修改系统管理员状态")
		}
		if target.Role == port.RoleAdmin && target.Status == model.UserStatusActive && status == model.UserStatusDisabled {
			activeAdmins, err := s.users.CountAdmins(txCtx, true)
			if err != nil {
				return WrapBizError("校验管理员数量失败", err)
			}
			if activeAdmins <= 1 {
				return NewBizError("系统至少需要保留一名启用中的管理员")
			}
		}
		if err := s.users.UpdateStatus(txCtx, target.UserID, status); err != nil {
			return WrapBizError("更新账号状态失败", err)
		}
		return nil
	})
}

// ResetPassword 管理员重置指定人员的登录密码；未传 newPassword 时默认重置为身份证/证件号后 6 位。
func (s *UserService) ResetPassword(ctx context.Context, operator port.Principal, targetUserID, newPassword string) error {
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return NewBizError("人员 ID 不能为空")
	}
	if newPassword != "" && len(newPassword) < minPasswordLength {
		return NewBizError(fmt.Sprintf("新密码长度不能少于 %d 位", minPasswordLength))
	}

	target, err := s.users.GetByID(ctx, targetUserID)
	if err != nil {
		if repo.IsNotFound(err) {
			return NewBizError("人员不存在")
		}
		return WrapBizError("查询人员失败", err)
	}
	if target.Role == port.RoleAdmin && !operator.HasAnyRole(port.RoleAdmin) {
		return NewBizError("无权重置系统管理员密码")
	}

	password := newPassword
	if password == "" {
		defPwd, ok := defaultPasswordFromIdentity(target.IdentityNo)
		if !ok {
			return NewBizError(fmt.Sprintf("该人员未配置有效证件号，请填写至少 %d 位新密码", minPasswordLength))
		}
		password = defPwd
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return WrapBizError("加密新密码失败", err)
	}
	if err := s.users.UpdatePassword(ctx, target.UserID, string(hash)); err != nil {
		return WrapBizError("重置密码失败", err)
	}
	return nil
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
	if fallbackPwd != "" && len(fallbackPwd) < minPasswordLength {
		return nil, NewBizError(fmt.Sprintf("默认密码长度不能少于 %d 位", minPasswordLength))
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

// checkImportConflicts 检查待导入数据与数据库中未软删记录的账号/证件号冲突。
func (s *UserService) checkImportConflicts(ctx context.Context, parsed []parsedImportUser, accounts, identityNos []string) ([]ImportUserRowError, error) {
	existedAccounts, err := s.users.FindExistingAccounts(ctx, accounts)
	if err != nil {
		return nil, WrapBizError("校验账号冲突失败", err)
	}
	existedIDs, err := s.users.FindExistingIdentityNos(ctx, identityNos)
	if err != nil {
		return nil, WrapBizError("校验证件号冲突失败", err)
	}
	conflicts := make([]ImportUserRowError, 0)
	for _, item := range parsed {
		reasons := make([]string, 0, 2)
		if item.account != "" {
			if _, ok := existedAccounts[item.account]; ok {
				reasons = append(reasons, fmt.Sprintf("登录账号 %q 已存在", item.account))
			}
		}
		if item.identityNo != "" {
			if _, ok := existedIDs[item.identityNo]; ok {
				reasons = append(reasons, fmt.Sprintf("证件号 %q 已存在", item.identityNo))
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

	for i := 1; i < len(rows); i++ {
		excelRow := i + 1
		row := rows[i]
		if isBlankRow(row) {
			continue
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
		}
		if account == "" && identityNo == "" {
			reasons = append(reasons, "账号与证件号至少填写一项")
		}
		if account == "" && identityNo != "" {
			account = identityNo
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
		if len(pwd) < minPasswordLength {
			reasons = append(reasons, fmt.Sprintf("密码长度不能少于 %d 位", minPasswordLength))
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

func isValidRole(role string) bool {
	return role == port.RoleAdmin || role == port.RoleManager || role == port.RoleExaminee
}

func isValidStatus(status int16) bool {
	return status == model.UserStatusDisabled || status == model.UserStatusActive
}

// defaultPasswordFromIdentity 从身份证号/证件号提取后 6 位作为默认密码（统一大写）。
func defaultPasswordFromIdentity(identityNo string) (string, bool) {
	upper := strings.ToUpper(strings.TrimSpace(identityNo))
	if len(upper) < minPasswordLength {
		return "", false
	}
	return upper[len(upper)-minPasswordLength:], true
}
