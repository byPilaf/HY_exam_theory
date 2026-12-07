package repo

import (
	"context"
	"strings"
	"time"

	"exam-theory/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UserRegisterRepo 自助注册申请数据访问层（操作 exam_theory_user_register）。
type UserRegisterRepo struct {
	BaseRepo
}

// NewUserRegisterRepo 创建注册申请 Repository 实例。
func NewUserRegisterRepo(base *gorm.DB) *UserRegisterRepo {
	return &UserRegisterRepo{BaseRepo: NewBaseRepo(base)}
}

// UserRegisterListFilter 注册审批列表筛选条件。
type UserRegisterListFilter struct {
	PageQuery
	Keyword     string // 关键字（匹配姓名、账号、证件号、部门）
	DeptName    string // 部门筛选
	Role        string // 角色筛选
	AuditStatus *int16 // 审核状态：0 待审核 / 1 已通过 / 2 已驳回 / -1 全部
}

// GetByIDForUpdate 在事务内按主键加行锁（SELECT ... FOR UPDATE）查询注册申请。
func (r *UserRegisterRepo) GetByIDForUpdate(ctx context.Context, registerID string) (*model.UserRegister, error) {
	var reg model.UserRegister
	err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("register_id = ?", registerID).
		First(&reg).Error
	if err != nil {
		return nil, err
	}
	return &reg, nil
}

// FindMatchingByAccountOrIdentity 查找与指定账号或证件号匹配的注册申请列表（按更新时间倒序）。
func (r *UserRegisterRepo) FindMatchingByAccountOrIdentity(ctx context.Context, account, identityNo string) ([]model.UserRegister, error) {
	account = strings.TrimSpace(account)
	upperID := strings.ToUpper(strings.TrimSpace(identityNo))
	if account == "" && upperID == "" {
		return nil, nil
	}

	q := r.DB(ctx).Model(&model.UserRegister{})
	switch {
	case account != "" && upperID != "":
		q = q.Where("account = ? OR identity_no = ?", account, upperID)
	case account != "":
		q = q.Where("account = ?", account)
	default:
		q = q.Where("identity_no = ?", upperID)
	}

	var list []model.UserRegister
	if err := q.Order("update_at DESC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// FindForLoginHint 登录失败时按账号或证件号查找最近一条注册申请，用于反馈待审核/驳回原因。
func (r *UserRegisterRepo) FindForLoginHint(ctx context.Context, accountOrIdentity string) (*model.UserRegister, error) {
	key := strings.TrimSpace(accountOrIdentity)
	if key == "" {
		return nil, gorm.ErrRecordNotFound
	}
	upper := strings.ToUpper(key)
	var reg model.UserRegister
	err := r.DB(ctx).
		Where("account = ? OR identity_no = ?", key, upper).
		Order("update_at DESC").
		First(&reg).Error
	if err != nil {
		return nil, err
	}
	return &reg, nil
}

// Create 新增一条待审核注册申请（自动将证件号统一转大写）。
func (r *UserRegisterRepo) Create(ctx context.Context, reg *model.UserRegister) error {
	now := time.Now()
	if reg.RegisterID == "" {
		reg.RegisterID = uuid.NewString()
	}
	reg.IdentityNo = strings.ToUpper(strings.TrimSpace(reg.IdentityNo))
	if reg.CreateAt.IsZero() {
		reg.CreateAt = now
	}
	reg.UpdateAt = now
	return r.DB(ctx).Create(reg).Error
}

// ResetRejectedForResubmit 覆盖已驳回的申请记录并重置为待审核状态，返回受影响行数。
func (r *UserRegisterRepo) ResetRejectedForResubmit(ctx context.Context, reg *model.UserRegister) (int64, error) {
	now := time.Now()
	reg.IdentityNo = strings.ToUpper(strings.TrimSpace(reg.IdentityNo))
	reg.UpdateAt = now
	tx := r.DB(ctx).
		Model(&model.UserRegister{}).
		Where("register_id = ? AND audit_status = ?", reg.RegisterID, model.RegisterStatusRejected).
		Updates(map[string]any{
			"account":         reg.Account,
			"identity_no":     reg.IdentityNo,
			"password_hash":   reg.PasswordHash,
			"name":            reg.Name,
			"dept_id":         reg.DeptID,
			"dept_name":       reg.DeptName,
			"role":            reg.Role,
			"audit_status":    model.RegisterStatusPending,
			"audit_remark":    "",
			"audit_user_id":   "",
			"audit_user_name": "",
			"audit_at":        nil,
			"created_user_id": "",
			"update_at":       now,
		})
	return tx.RowsAffected, tx.Error
}

// UpdateAuditResult 更新待审核申请的审批结果（仅当当前仍为待审核时生效），返回受影响行数。
func (r *UserRegisterRepo) UpdateAuditResult(
	ctx context.Context,
	registerID string,
	status int16,
	auditUserID, auditUserName, remark, createdUserID string,
) (int64, error) {
	now := time.Now()
	tx := r.DB(ctx).
		Model(&model.UserRegister{}).
		Where("register_id = ? AND audit_status = ?", registerID, model.RegisterStatusPending).
		Updates(map[string]any{
			"audit_status":    status,
			"audit_remark":    remark,
			"audit_user_id":   auditUserID,
			"audit_user_name": auditUserName,
			"audit_at":        now,
			"created_user_id": createdUserID,
			"update_at":       now,
		})
	return tx.RowsAffected, tx.Error
}

// List 按条件分页查询注册审批列表。
func (r *UserRegisterRepo) List(ctx context.Context, filter UserRegisterListFilter) (*PageResult[model.UserRegister], error) {
	page, size, offset := filter.PageQuery.Normalize()
	q := r.DB(ctx).Model(&model.UserRegister{})

	if filter.AuditStatus != nil && *filter.AuditStatus >= 0 {
		q = q.Where("audit_status = ?", *filter.AuditStatus)
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := LikePattern(kw)
		q = q.Where(
			"LOWER(name) LIKE ? ESCAPE '!' OR LOWER(account) LIKE ? ESCAPE '!' OR LOWER(identity_no) LIKE ? ESCAPE '!' OR LOWER(dept_name) LIKE ? ESCAPE '!'",
			like, like, like, like,
		)
	}
	if dept := strings.TrimSpace(filter.DeptName); dept != "" {
		like := LikePattern(dept)
		q = q.Where("LOWER(dept_name) LIKE ? ESCAPE '!'", like)
	}
	if role := strings.TrimSpace(filter.Role); role != "" {
		q = q.Where("role = ?", role)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}

	list := make([]model.UserRegister, 0)
	if total > 0 {
		if err := q.Order("create_at DESC, register_id ASC").Offset(offset).Limit(size).Find(&list).Error; err != nil {
			return nil, err
		}
	}
	return &PageResult[model.UserRegister]{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: size,
	}, nil
}
