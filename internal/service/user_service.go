package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"exam-theory/internal/db"
	"exam-theory/internal/model"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const (
	minPasswordLength     = 6        // 密码最小字符数
	maxPasswordBytes      = 72       // bcrypt 密码最大字节数上限
	defaultImportPassword = "123456" // Excel 导入未填密码时的兜底初始密码
)

// validatePassword 统一校验密码格式：禁止纯空白、至少 6 个字符且不超过 bcrypt 72 字节上限。
func validatePassword(label, pwd string) error {
	if strings.TrimSpace(pwd) == "" {
		return NewBizError(fmt.Sprintf("%s不能为空或纯空格", label))
	}
	if utf8.RuneCountInString(pwd) < minPasswordLength {
		return NewBizError(fmt.Sprintf("%s长度不能少于 %d 位", label, minPasswordLength))
	}
	if len([]byte(pwd)) > maxPasswordBytes {
		return NewBizError(fmt.Sprintf("%s过长，不能超过 %d 字节", label, maxPasswordBytes))
	}
	return nil
}

// validateUserFieldLengths 统一校验人员基础字段长度，避免超长写入触发底层 SQL 报错。
func validateUserFieldLengths(name, account, identityNo, deptName string) error {
	if utf8.RuneCountInString(name) > 64 {
		return NewBizError("姓名不能超过 64 个字符")
	}
	if utf8.RuneCountInString(account) > 64 {
		return NewBizError("登录账号不能超过 64 个字符")
	}
	if utf8.RuneCountInString(identityNo) > 64 {
		return NewBizError("证件号不能超过 64 个字符")
	}
	if utf8.RuneCountInString(deptName) > 200 {
		return NewBizError("所属部门名称不能超过 200 个字符")
	}
	return nil
}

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

// ChangePassword 校验当前用户原密码并更新为新密码。
func (s *UserService) ChangePassword(ctx context.Context, userID, oldPassword, newPassword string) error {
	if strings.TrimSpace(oldPassword) == "" {
		return NewBizError("请输入原密码")
	}
	if err := validatePassword("新密码", newPassword); err != nil {
		return err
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
	if err := validateUserFieldLengths(name, account, identityNo, deptName); err != nil {
		return nil, err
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
	} else if err := validatePassword("初始密码", password); err != nil {
		return nil, err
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
			if cross, err := s.users.ExistsByIdentityNo(txCtx, account, ""); err != nil {
				return WrapBizError("校验账号与证件号冲突失败", err)
			} else if cross {
				return NewBizError("登录账号与其他人员的证件号冲突")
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
			if cross, err := s.users.ExistsByAccount(txCtx, identityNo, ""); err != nil {
				return WrapBizError("校验证件号与账号冲突失败", err)
			} else if cross {
				return NewBizError("证件号与其他人员的登录账号冲突")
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
	if account == "" && identityNo != "" {
		account = identityNo
	}
	if err := validateUserFieldLengths(name, account, identityNo, deptName); err != nil {
		return nil, err
	}
	if role != "" && !isValidRole(role) {
		return nil, NewBizError("角色不合法，仅支持 admin / manager / examinee")
	}
	if input.Status != nil && !isValidStatus(*input.Status) {
		return nil, NewBizError("状态值不合法，仅支持 0（停用）或 1（正常）")
	}

	var updated *model.User
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		// 先统一按固定顺序锁定全部管理员行，再锁目标用户，防止并发互停/降级绕过最后一个管理员保护。
		admins, err := s.users.ListAdminsForUpdate(txCtx)
		if err != nil {
			return WrapBizError("校验管理员数量失败", err)
		}
		existing, err := s.users.GetByIDForUpdate(txCtx, userID)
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
		if existing.UserID == operator.UserID && targetRole != existing.Role {
			return NewBizError("不能修改当前登录账号的角色")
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
			activeAdmins := 0
			for _, a := range admins {
				if a.Status == model.UserStatusActive {
					activeAdmins++
				}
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
			// 防止账号与他人证件号交叉冲突导致登录错位
			if cross, err := s.users.ExistsByIdentityNo(txCtx, account, existing.UserID); err != nil {
				return WrapBizError("校验账号与证件号冲突失败", err)
			} else if cross {
				return NewBizError("登录账号与其他人员的证件号冲突")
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
			if cross, err := s.users.ExistsByAccount(txCtx, identityNo, existing.UserID); err != nil {
				return WrapBizError("校验证件号与账号冲突失败", err)
			} else if cross {
				return NewBizError("证件号与其他人员的登录账号冲突")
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

		roleOrStatusChanged := targetRole != existing.Role || targetStatus != existing.Status
		existing.Account = account
		existing.IdentityNo = identityNo
		existing.Name = name
		existing.DeptID = deptID
		existing.DeptName = deptName
		existing.Role = targetRole
		existing.Status = targetStatus
		if roleOrStatusChanged {
			if existing.TokenVersion <= 0 {
				existing.TokenVersion = 1
			}
			existing.TokenVersion++
		}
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
		admins, err := s.users.ListAdminsForUpdate(txCtx)
		if err != nil {
			return WrapBizError("校验管理员数量失败", err)
		}
		target, err := s.users.GetByIDForUpdate(txCtx, targetUserID)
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
			if len(admins) <= 1 {
				return NewBizError("不能删除系统最后一个管理员账号")
			}
			if target.Status == model.UserStatusActive {
				activeAdmins := 0
				for _, a := range admins {
					if a.Status == model.UserStatusActive {
						activeAdmins++
					}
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
		admins, err := s.users.ListAdminsForUpdate(txCtx)
		if err != nil {
			return WrapBizError("校验管理员数量失败", err)
		}
		target, err := s.users.GetByIDForUpdate(txCtx, targetUserID)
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
			activeAdmins := 0
			for _, a := range admins {
				if a.Status == model.UserStatusActive {
					activeAdmins++
				}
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
	if newPassword != "" {
		if err := validatePassword("新密码", newPassword); err != nil {
			return err
		}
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
	return s.tx.InTx(ctx, func(txCtx context.Context) error {
		locked, err := s.users.GetByIDForUpdate(txCtx, target.UserID)
		if err != nil {
			if repo.IsNotFound(err) {
				return NewBizError("人员不存在")
			}
			return WrapBizError("查询人员失败", err)
		}
		if locked.Role == port.RoleAdmin && !operator.HasAnyRole(port.RoleAdmin) {
			return NewBizError("无权重置系统管理员密码")
		}
		if err := s.users.UpdatePassword(txCtx, locked.UserID, string(hash)); err != nil {
			return WrapBizError("重置密码失败", err)
		}
		return nil
	})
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
