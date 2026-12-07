package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"exam-theory/internal/db"
	"exam-theory/internal/model"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// UserRegisterService 自助注册与后台注册审批业务服务。
type UserRegisterService struct {
	tx        db.TxManager           // 事务管理器
	users     *repo.UserRepo         // 正式人员数据访问层
	registers *repo.UserRegisterRepo // 注册申请数据访问层
	depts     *repo.DeptRepo         // 部门数据访问层（用于 dept_id 校验与名称回填）
}

// NewUserRegisterService 创建自助注册与审批服务实例。
func NewUserRegisterService(tx db.TxManager, users *repo.UserRepo, registers *repo.UserRegisterRepo, depts *repo.DeptRepo) *UserRegisterService {
	return &UserRegisterService{tx: tx, users: users, registers: registers, depts: depts}
}

// RegisterInput 公开自助注册请求入参。
type RegisterInput struct {
	Account    string `json:"account"`     // 登录账号（与证件号至少填一项）
	IdentityNo string `json:"identity_no"` // 证件号/工号（自动转大写）
	Password   string `json:"password"`    // 登录密码（6-64 位）
	Name       string `json:"name"`        // 姓名（必填）
	DeptID     string `json:"dept_id"`     // 所属部门 ID（选填，传了自动回填部门名称）
	DeptName   string `json:"dept_name"`   // 所属部门/单位名称（选填）
	Role       string `json:"role"`        // 申请角色：examinee / manager（默认 examinee，禁止自助申请 admin）
}

// RegisterSubmitResult 自助注册提交结果。
type RegisterSubmitResult struct {
	RegisterID      string `json:"register_id"`       // 注册申请主键 UUID
	AuditStatus     int16  `json:"audit_status"`      // 审核状态：0 待审核
	AuditStatusText string `json:"audit_status_text"` // 审核状态中文描述
}

// ListRegisterInput 注册审批列表查询入参。
type ListRegisterInput struct {
	repo.PageQuery
	Keyword     string `json:"keyword"`      // 关键字（姓名/账号/证件号/部门）
	DeptName    string `json:"dept_name"`    // 部门筛选
	Role        string `json:"role"`         // 角色筛选
	AuditStatus *int16 `json:"audit_status"` // 审核状态：默认 0 待审核，-1 查全部，0/1/2 指定状态
}

// ApproveRegisterInput 审批通过请求入参。
type ApproveRegisterInput struct {
	RegisterID string `json:"register_id"` // 注册申请主键 UUID
	Role       string `json:"role"`        // 可选：审批时调整最终分配角色（为空则沿用申请角色）
	Remark     string `json:"remark"`      // 可选：审核备注
}

// ApproveRegisterResult 审批通过返回结果。
type ApproveRegisterResult struct {
	RegisterID  string `json:"register_id"`  // 注册申请主键 UUID
	UserID      string `json:"user_id"`      // 新建正式人员主键 UUID
	AuditStatus int16  `json:"audit_status"` // 审核状态：1 已通过
}

// RejectRegisterInput 审批驳回请求入参。
type RejectRegisterInput struct {
	RegisterID string `json:"register_id"` // 注册申请主键 UUID
	Remark     string `json:"remark"`      // 驳回原因（必填）
}

// UserRegisterDTO 对外返回的注册申请视图结构。
type UserRegisterDTO struct {
	RegisterID      string `json:"register_id"`               // 注册申请主键 UUID
	Account         string `json:"account"`                   // 申请登录账号
	IdentityNo      string `json:"identity_no"`               // 申请证件号/工号
	Name            string `json:"name"`                      // 申请人姓名
	DeptID          string `json:"dept_id"`                   // 申请所属部门 ID
	DeptName        string `json:"dept_name"`                 // 所属部门/单位名称
	Role            string `json:"role"`                      // 申请角色编码
	RoleName        string `json:"role_name"`                 // 申请角色中文名称
	AuditStatus     int16  `json:"audit_status"`              // 审核状态：0 待审核 / 1 已通过 / 2 已驳回
	AuditStatusText string `json:"audit_status_text"`         // 审核状态中文描述
	AuditRemark     string `json:"audit_remark"`              // 审核备注/驳回原因
	AuditUserID     string `json:"audit_user_id,omitempty"`   // 审核人 ID
	AuditUserName   string `json:"audit_user_name,omitempty"` // 审核人姓名
	AuditAt         string `json:"audit_at,omitempty"`        // 审核时间（YYYY-MM-DD HH:mm:ss）
	CreatedUserID   string `json:"created_user_id,omitempty"` // 审核通过后生成的正式人员 ID
	CreateAt        string `json:"create_at"`                 // 提交时间（YYYY-MM-DD HH:mm:ss）
	UpdateAt        string `json:"update_at"`                 // 更新时间（YYYY-MM-DD HH:mm:ss）
}

// ToUserRegisterDTO 将注册申请模型转换为对外视图对象。
func ToUserRegisterDTO(r model.UserRegister) UserRegisterDTO {
	auditAt := ""
	if r.AuditAt != nil {
		auditAt = FormatTime(*r.AuditAt)
	}
	return UserRegisterDTO{
		RegisterID:      r.RegisterID,
		Account:         r.Account,
		IdentityNo:      r.IdentityNo,
		Name:            r.Name,
		DeptID:          r.DeptID,
		DeptName:        r.DeptName,
		Role:            r.Role,
		RoleName:        port.RoleName(r.Role),
		AuditStatus:     r.AuditStatus,
		AuditStatusText: RegisterAuditStatusText(r.AuditStatus),
		AuditRemark:     r.AuditRemark,
		AuditUserID:     r.AuditUserID,
		AuditUserName:   r.AuditUserName,
		AuditAt:         auditAt,
		CreatedUserID:   r.CreatedUserID,
		CreateAt:        FormatTime(r.CreateAt),
		UpdateAt:        FormatTime(r.UpdateAt),
	}
}

// RegisterAuditStatusText 返回注册审核状态对应的中文文案。
func RegisterAuditStatusText(status int16) string {
	switch status {
	case model.RegisterStatusPending:
		return "待审核"
	case model.RegisterStatusApproved:
		return "已通过"
	case model.RegisterStatusRejected:
		return "已驳回"
	default:
		return "未知"
	}
}

// Register 提交公开自助注册申请；若曾被驳回允许修改后覆盖重提，待审核状态禁止重复提交。
func (s *UserRegisterService) Register(ctx context.Context, input RegisterInput) (*RegisterSubmitResult, error) {
	name := strings.TrimSpace(input.Name)
	account := strings.TrimSpace(input.Account)
	identityNo := strings.ToUpper(strings.TrimSpace(input.IdentityNo))
	deptID := strings.TrimSpace(input.DeptID)
	deptName := strings.TrimSpace(input.DeptName)
	role := strings.TrimSpace(input.Role)
	if role == "" {
		role = port.RoleExaminee
	}

	if name == "" {
		return nil, NewBizError("姓名不能为空")
	}
	if utf8.RuneCountInString(name) > 64 {
		return nil, NewBizError("姓名不能超过 64 个字符")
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
	if role != port.RoleExaminee && role != port.RoleManager {
		return nil, NewBizError("自助注册仅支持申请考生（examinee）或考务教员（manager）角色")
	}
	if err := validatePassword("密码", input.Password); err != nil {
		return nil, err
	}

	// bcrypt 哈希计算放在事务之外，缩短持锁时间。
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, WrapBizError("加密密码失败", err)
	}

	var registerID string
	err = s.tx.InTx(ctx, func(txCtx context.Context) error {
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
		if account != "" {
			exists, err := s.users.ExistsByAccount(txCtx, account, "")
			if err != nil {
				return WrapBizError("校验账号唯一性失败", err)
			}
			if exists {
				return NewBizError("该登录账号已注册，请直接登录")
			}
			if cross, err := s.users.ExistsByIdentityNo(txCtx, account, ""); err != nil {
				return WrapBizError("校验账号与证件号冲突失败", err)
			} else if cross {
				return NewBizError("该登录账号与系统已有证件号冲突")
			}
		}
		if identityNo != "" {
			exists, err := s.users.ExistsByIdentityNo(txCtx, identityNo, "")
			if err != nil {
				return WrapBizError("校验证件号唯一性失败", err)
			}
			if exists {
				return NewBizError("该证件号已注册，请直接登录")
			}
			if cross, err := s.users.ExistsByAccount(txCtx, identityNo, ""); err != nil {
				return WrapBizError("校验证件号与账号冲突失败", err)
			} else if cross {
				return NewBizError("该证件号与系统已有账号冲突")
			}
		}

		matched, err := s.registers.FindMatchingByAccountOrIdentity(txCtx, account, identityNo)
		if err != nil {
			return WrapBizError("查询历史注册申请失败", err)
		}

		var rejectedToReuse *model.UserRegister
		for i := range matched {
			item := &matched[i]
			if item.AuditStatus == model.RegisterStatusPending {
				return NewBizError("该账号或证件号已提交注册申请，请等待管理员审核")
			}
			// 仅当账号与证件号完全一致时才复用原驳回申请重提，防止误覆写他人的历史驳回记录。
			if item.AuditStatus == model.RegisterStatusRejected &&
				rejectedToReuse == nil &&
				item.Account == account &&
				item.IdentityNo == identityNo {
				rejectedToReuse = item
			}
		}

		if rejectedToReuse != nil {
			rejectedToReuse.Account = account
			rejectedToReuse.IdentityNo = identityNo
			rejectedToReuse.PasswordHash = string(hash)
			rejectedToReuse.Name = name
			rejectedToReuse.DeptID = deptID
			rejectedToReuse.DeptName = deptName
			rejectedToReuse.Role = role
			rows, err := s.registers.ResetRejectedForResubmit(txCtx, rejectedToReuse)
			if err != nil {
				return WrapBizError("重新提交注册申请失败", err)
			}
			if rows == 0 {
				return NewBizError("该注册申请状态已变化，请刷新后重试")
			}
			registerID = rejectedToReuse.RegisterID
			return nil
		}

		reg := &model.UserRegister{
			RegisterID:   uuid.NewString(),
			Account:      account,
			IdentityNo:   identityNo,
			PasswordHash: string(hash),
			Name:         name,
			DeptID:       deptID,
			DeptName:     deptName,
			Role:         role,
			AuditStatus:  model.RegisterStatusPending,
		}
		if err := s.registers.Create(txCtx, reg); err != nil {
			return WrapBizError("提交注册申请失败", err)
		}
		registerID = reg.RegisterID
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &RegisterSubmitResult{
		RegisterID:      registerID,
		AuditStatus:     model.RegisterStatusPending,
		AuditStatusText: RegisterAuditStatusText(model.RegisterStatusPending),
	}, nil
}

// CheckLoginHint 登录时未找到正式账号时调用：仅当密码匹配注册申请密码时返回审核状态提示，避免泄露他人状态。
func (s *UserRegisterService) CheckLoginHint(ctx context.Context, accountOrIdentity, rawPassword string) (string, bool) {
	reg, err := s.registers.FindForLoginHint(ctx, accountOrIdentity)
	if err != nil {
		return "", false
	}
	if err := bcrypt.CompareHashAndPassword([]byte(reg.PasswordHash), []byte(rawPassword)); err != nil {
		return "", false
	}
	switch reg.AuditStatus {
	case model.RegisterStatusPending:
		return "注册申请正在审核中，请等待管理员审核", true
	case model.RegisterStatusRejected:
		if strings.TrimSpace(reg.AuditRemark) != "" {
			return "注册申请未通过审核：" + reg.AuditRemark, true
		}
		return "注册申请未通过审核，请修改信息后重新提交", true
	case model.RegisterStatusApproved:
		return "注册申请已通过审核，但账号不存在或已删除，请联系管理员", true
	default:
		return "注册申请状态异常，请联系管理员", true
	}
}

// List 查询注册审批列表；audit_status 未传时默认查待审核（0），传 -1 查全部。
func (s *UserRegisterService) List(ctx context.Context, input ListRegisterInput) (*repo.PageResult[UserRegisterDTO], error) {
	status := input.AuditStatus
	if status == nil {
		pending := model.RegisterStatusPending
		status = &pending
	} else if *status != -1 && *status != model.RegisterStatusPending && *status != model.RegisterStatusApproved && *status != model.RegisterStatusRejected {
		return nil, NewBizError("审核状态筛选参数不合法，仅支持 -1（全部）/ 0（待审核）/ 1（已通过）/ 2（已驳回）")
	}
	if input.Role != "" && !isValidRole(strings.TrimSpace(input.Role)) {
		return nil, NewBizError("角色筛选参数不合法")
	}

	pageRes, err := s.registers.List(ctx, repo.UserRegisterListFilter{
		PageQuery:   input.PageQuery,
		Keyword:     input.Keyword,
		DeptName:    input.DeptName,
		Role:        strings.TrimSpace(input.Role),
		AuditStatus: status,
	})
	if err != nil {
		return nil, WrapBizError("查询注册审批列表失败", err)
	}
	items := make([]UserRegisterDTO, 0, len(pageRes.List))
	for _, r := range pageRes.List {
		items = append(items, ToUserRegisterDTO(r))
	}
	return &repo.PageResult[UserRegisterDTO]{
		List:     items,
		Total:    pageRes.Total,
		Page:     pageRes.Page,
		PageSize: pageRes.PageSize,
	}, nil
}

// Approve 审核通过：事务内加行锁校验状态，创建正式人员账号并标记申请已通过。
func (s *UserRegisterService) Approve(ctx context.Context, operator port.Principal, input ApproveRegisterInput) (*ApproveRegisterResult, error) {
	registerID := strings.TrimSpace(input.RegisterID)
	if registerID == "" {
		return nil, NewBizError("请选择要审核的注册申请")
	}
	overrideRole := strings.TrimSpace(input.Role)
	if overrideRole != "" && !isValidRole(overrideRole) {
		return nil, NewBizError("指定角色不合法，仅支持 admin / manager / examinee")
	}
	remark := strings.TrimSpace(input.Remark)

	var createdUserID string
	err := s.tx.InTx(ctx, func(txCtx context.Context) error {
		reg, err := s.registers.GetByIDForUpdate(txCtx, registerID)
		if err != nil {
			if repo.IsNotFound(err) {
				return NewBizError("注册申请不存在")
			}
			return WrapBizError("查询注册申请失败", err)
		}
		if reg.AuditStatus != model.RegisterStatusPending {
			return NewBizError("该注册申请已审核，请刷新列表")
		}

		finalRole := reg.Role
		if overrideRole != "" {
			finalRole = overrideRole
		}
		if !isValidRole(finalRole) {
			return NewBizError("注册申请的角色不合法，请驳回后重新提交")
		}
		if finalRole == port.RoleAdmin && !operator.HasAnyRole(port.RoleAdmin) {
			return NewBizError("仅系统管理员可审批分配管理员角色")
		}

		// 审批期间可能已由管理员手工建号，先查重防重复人员。
		if reg.Account != "" {
			exists, err := s.users.ExistsByAccount(txCtx, reg.Account, "")
			if err != nil {
				return WrapBizError("校验账号唯一性失败", err)
			}
			if exists {
				return NewBizError("该登录账号已存在正式人员，无法重复审核通过")
			}
		}
		if reg.IdentityNo != "" {
			exists, err := s.users.ExistsByIdentityNo(txCtx, reg.IdentityNo, "")
			if err != nil {
				return WrapBizError("校验证件号唯一性失败", err)
			}
			if exists {
				return NewBizError("该证件号已存在正式人员，无法重复审核通过")
			}
		}

		// 审批建号前复核申请所属部门是否仍存在并同步最新部门名，避免写入悬空 dept_id。
		finalDeptID := reg.DeptID
		finalDeptName := reg.DeptName
		if finalDeptID != "" && s.depts != nil {
			dept, err := s.depts.GetByID(txCtx, finalDeptID)
			if err != nil {
				if repo.IsNotFound(err) {
					finalDeptID = ""
				} else {
					return WrapBizError("校验申请部门信息失败", err)
				}
			} else {
				finalDeptName = dept.DeptName
			}
		}

		user := &model.User{
			UserID:       uuid.NewString(),
			Source:       model.UserSourceLocal,
			IdentityNo:   reg.IdentityNo,
			Account:      reg.Account,
			PasswordHash: reg.PasswordHash,
			Name:         reg.Name,
			DeptID:       finalDeptID,
			DeptName:     finalDeptName,
			Role:         finalRole,
			Status:       model.UserStatusActive,
		}
		if err := s.users.Create(txCtx, user); err != nil {
			return WrapBizError("创建正式人员账号失败", err)
		}

		rows, err := s.registers.UpdateAuditResult(
			txCtx,
			reg.RegisterID,
			model.RegisterStatusApproved,
			operator.UserID,
			operator.Name,
			remark,
			user.UserID,
		)
		if err != nil {
			return WrapBizError("更新注册审核状态失败", err)
		}
		if rows == 0 {
			return NewBizError("该注册申请已审核，请刷新列表")
		}
		createdUserID = user.UserID
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &ApproveRegisterResult{
		RegisterID:  registerID,
		UserID:      createdUserID,
		AuditStatus: model.RegisterStatusApproved,
	}, nil
}

// Reject 审核驳回：必须填写驳回原因，申请保留供本人修改信息后重新提交。
func (s *UserRegisterService) Reject(ctx context.Context, operator port.Principal, input RejectRegisterInput) error {
	registerID := strings.TrimSpace(input.RegisterID)
	if registerID == "" {
		return NewBizError("请选择要驳回的注册申请")
	}
	remark := strings.TrimSpace(input.Remark)
	if remark == "" {
		return NewBizError("请填写驳回原因")
	}

	return s.tx.InTx(ctx, func(txCtx context.Context) error {
		reg, err := s.registers.GetByIDForUpdate(txCtx, registerID)
		if err != nil {
			if repo.IsNotFound(err) {
				return NewBizError("注册申请不存在")
			}
			return WrapBizError("查询注册申请失败", err)
		}
		if reg.AuditStatus != model.RegisterStatusPending {
			return NewBizError("该注册申请已审核，请刷新列表")
		}
		rows, err := s.registers.UpdateAuditResult(
			txCtx,
			reg.RegisterID,
			model.RegisterStatusRejected,
			operator.UserID,
			operator.Name,
			remark,
			"",
		)
		if err != nil {
			return WrapBizError("更新注册审核状态失败", err)
		}
		if rows == 0 {
			return NewBizError("该注册申请已审核，请刷新列表")
		}
		return nil
	})
}
