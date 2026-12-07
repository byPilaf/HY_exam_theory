package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	"exam-theory/internal/model"
	"exam-theory/internal/port"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UserRepo 人员数据访问层（操作 exam_theory_user）。
type UserRepo struct {
	BaseRepo
}

// NewUserRepo 创建人员 Repository 实例。
func NewUserRepo(base *gorm.DB) *UserRepo {
	return &UserRepo{BaseRepo: NewBaseRepo(base)}
}

// GetByID 按主键查询未软删用户。
func (r *UserRepo) GetByID(ctx context.Context, userID string) (*model.User, error) {
	var user model.User
	err := r.DB(ctx).Where("user_id = ? AND delete_at IS NULL", userID).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// GetByIDForUpdate 在事务内锁定并查询未软删用户。
func (r *UserRepo) GetByIDForUpdate(ctx context.Context, userID string) (*model.User, error) {
	var user model.User
	err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND delete_at IS NULL", userID).
		First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// ListAdminsForUpdate 在事务内按主键升序锁定全部未软删管理员行，用于防并发破坏“至少保留一名启用管理员”保护。
func (r *UserRepo) ListAdminsForUpdate(ctx context.Context) ([]model.User, error) {
	list := make([]model.User, 0)
	err := r.DB(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("delete_at IS NULL AND role = ?", port.RoleAdmin).
		Order("user_id ASC").
		Find(&list).Error
	if err != nil {
		return nil, err
	}
	return list, nil
}

// ListByIDs 批量按主键查询未软删人员列表。
func (r *UserRepo) ListByIDs(ctx context.Context, userIDs []string) ([]model.User, error) {
	list := make([]model.User, 0)
	if len(userIDs) == 0 {
		return list, nil
	}
	if err := r.DB(ctx).Where("user_id IN ? AND delete_at IS NULL", userIDs).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// ListByIdentityNos 批量按证件号（自动转大写）查询未软删人员列表。
func (r *UserRepo) ListByIdentityNos(ctx context.Context, identityNos []string) ([]model.User, error) {
	list := make([]model.User, 0)
	if len(identityNos) == 0 {
		return list, nil
	}
	upperList := make([]string, 0, len(identityNos))
	for _, idNo := range identityNos {
		if u := strings.ToUpper(strings.TrimSpace(idNo)); u != "" {
			upperList = append(upperList, u)
		}
	}
	if len(upperList) == 0 {
		return list, nil
	}
	if err := r.DB(ctx).Where("identity_no IN ? AND delete_at IS NULL", upperList).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// FindForLogin 按账号或证件号（优先精确匹配账号，其次按大写匹配证件号）查询未软删用户。
func (r *UserRepo) FindForLogin(ctx context.Context, accountOrIdentity string) (*model.User, error) {
	key := strings.TrimSpace(accountOrIdentity)
	if key == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var user model.User
	err := r.DB(ctx).
		Where("delete_at IS NULL AND account <> '' AND account = ?", key).
		Order("user_id ASC").
		First(&user).Error
	if err == nil {
		return &user, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	upper := strings.ToUpper(key)
	err = r.DB(ctx).
		Where("delete_at IS NULL AND identity_no <> '' AND identity_no = ?", upper).
		Order("user_id ASC").
		First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// UserListFilter 人员列表筛选与分页条件。
type UserListFilter struct {
	PageQuery
	Keyword  string   // 关键字（匹配姓名、账号、证件号、部门）
	DeptIDs  []string // 部门 ID 集合筛选（包含选定部门及其子孙部门）
	DeptName string   // 部门名称模糊筛选
	Role     string   // 角色筛选：admin / manager / examinee
	Status   *int16   // 状态筛选：1 正常 / 0 停用（nil 表示不限）
}

// List 按条件分页查询未软删人员列表。
func (r *UserRepo) List(ctx context.Context, filter UserListFilter) (*PageResult[model.User], error) {
	page, size, offset := filter.PageQuery.Normalize()
	q := r.DB(ctx).Model(&model.User{}).Where("delete_at IS NULL")

	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := LikePattern(kw)
		q = q.Where(
			"LOWER(name) LIKE ? ESCAPE '!' OR LOWER(account) LIKE ? ESCAPE '!' OR LOWER(identity_no) LIKE ? ESCAPE '!' OR LOWER(dept_name) LIKE ? ESCAPE '!'",
			like, like, like, like,
		)
	}
	if len(filter.DeptIDs) > 0 {
		q = q.Where("dept_id IN ?", filter.DeptIDs)
	}
	if dept := strings.TrimSpace(filter.DeptName); dept != "" {
		like := LikePattern(dept)
		q = q.Where("LOWER(dept_name) LIKE ? ESCAPE '!'", like)
	}
	if role := strings.TrimSpace(filter.Role); role != "" {
		q = q.Where("role = ?", role)
	}
	if filter.Status != nil {
		q = q.Where("status = ?", *filter.Status)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}

	list := make([]model.User, 0)
	if total > 0 {
		if err := q.Order("create_at DESC, user_id ASC").Offset(offset).Limit(size).Find(&list).Error; err != nil {
			return nil, err
		}
	}
	return &PageResult[model.User]{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: size,
	}, nil
}

// ExistsByAccount 检查未软删人员中是否已存在指定账号（可排除指定 userID）。
func (r *UserRepo) ExistsByAccount(ctx context.Context, account, excludeUserID string) (bool, error) {
	account = strings.TrimSpace(account)
	if account == "" {
		return false, nil
	}
	q := r.DB(ctx).Model(&model.User{}).Where("delete_at IS NULL AND account = ?", account)
	if excludeUserID != "" {
		q = q.Where("user_id <> ?", excludeUserID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// ExistsByIdentityNo 检查未软删人员中是否已存在指定证件号（不区分大小写，可排除指定 userID）。
func (r *UserRepo) ExistsByIdentityNo(ctx context.Context, identityNo, excludeUserID string) (bool, error) {
	upper := strings.ToUpper(strings.TrimSpace(identityNo))
	if upper == "" {
		return false, nil
	}
	q := r.DB(ctx).Model(&model.User{}).Where("delete_at IS NULL AND identity_no = ?", upper)
	if excludeUserID != "" {
		q = q.Where("user_id <> ?", excludeUserID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// FindExistingAccounts 批量查询未软删人员中已存在的登录账号集合（按 500 条分片避免超长 IN）。
func (r *UserRepo) FindExistingAccounts(ctx context.Context, accounts []string) (map[string]struct{}, error) {
	result := make(map[string]struct{})
	if len(accounts) == 0 {
		return result, nil
	}
	for _, chunk := range ChunkStrings(accounts, 500) {
		var existed []string
		if err := r.DB(ctx).Model(&model.User{}).
			Where("delete_at IS NULL AND account IN ?", chunk).
			Pluck("account", &existed).Error; err != nil {
			return nil, err
		}
		for _, acc := range existed {
			result[acc] = struct{}{}
		}
	}
	return result, nil
}

// FindExistingIdentityNos 批量查询未软删人员中已存在的证件号集合（返回大写键，按 500 条分片）。
func (r *UserRepo) FindExistingIdentityNos(ctx context.Context, identityNos []string) (map[string]struct{}, error) {
	result := make(map[string]struct{})
	if len(identityNos) == 0 {
		return result, nil
	}
	upperList := make([]string, 0, len(identityNos))
	for _, idNo := range identityNos {
		if u := strings.ToUpper(strings.TrimSpace(idNo)); u != "" {
			upperList = append(upperList, u)
		}
	}
	if len(upperList) == 0 {
		return result, nil
	}
	for _, chunk := range ChunkStrings(upperList, 500) {
		var existed []string
		if err := r.DB(ctx).Model(&model.User{}).
			Where("delete_at IS NULL AND identity_no IN ?", chunk).
			Pluck("identity_no", &existed).Error; err != nil {
			return nil, err
		}
		for _, idNo := range existed {
			result[strings.ToUpper(strings.TrimSpace(idNo))] = struct{}{}
		}
	}
	return result, nil
}

// CountAdmins 统计未软删的管理员数量；activeOnly 为 true 时仅统计启用中的管理员。
func (r *UserRepo) CountAdmins(ctx context.Context, activeOnly bool) (int64, error) {
	q := r.DB(ctx).Model(&model.User{}).Where("delete_at IS NULL AND role = ?", port.RoleAdmin)
	if activeOnly {
		q = q.Where("status = ?", model.UserStatusActive)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// Create 新增人员记录，自动补全 UUID、初始令牌版本号、时间戳并将证件号统一转大写。
func (r *UserRepo) Create(ctx context.Context, user *model.User) error {
	now := time.Now()
	if user.UserID == "" {
		user.UserID = uuid.NewString()
	}
	user.IdentityNo = strings.ToUpper(strings.TrimSpace(user.IdentityNo))
	if user.TokenVersion <= 0 {
		user.TokenVersion = 1
	}
	if user.CreateAt.IsZero() {
		user.CreateAt = now
	}
	user.UpdateAt = now
	return r.DB(ctx).Create(user).Error
}

// CreateInBatches 批量新增人员记录，自动补全 UUID、初始令牌版本号、时间戳并将证件号统一转大写。
func (r *UserRepo) CreateInBatches(ctx context.Context, users []model.User, batchSize int) error {
	if len(users) == 0 {
		return nil
	}
	if batchSize <= 0 {
		batchSize = 100
	}
	now := time.Now()
	for i := range users {
		if users[i].UserID == "" {
			users[i].UserID = uuid.NewString()
		}
		users[i].IdentityNo = strings.ToUpper(strings.TrimSpace(users[i].IdentityNo))
		if users[i].TokenVersion <= 0 {
			users[i].TokenVersion = 1
		}
		if users[i].CreateAt.IsZero() {
			users[i].CreateAt = now
		}
		users[i].UpdateAt = now
	}
	return r.DB(ctx).CreateInBatches(users, batchSize).Error
}

// UpdateProfile 使用显式 Select 白名单更新人员资料，确保空字符串或 0 值不会被 GORM 忽略。
func (r *UserRepo) UpdateProfile(ctx context.Context, user *model.User) error {
	user.IdentityNo = strings.ToUpper(strings.TrimSpace(user.IdentityNo))
	if user.TokenVersion <= 0 {
		user.TokenVersion = 1
	}
	user.UpdateAt = time.Now()
	return r.DB(ctx).
		Model(&model.User{}).
		Where("user_id = ? AND delete_at IS NULL", user.UserID).
		Select("account", "name", "dept_id", "dept_name", "identity_no", "role", "status", "token_version", "update_at").
		Updates(user).Error
}

// CountByDeptID 统计归属指定部门的未软删人员数量（删除部门前的引用保护）。
func (r *UserRepo) CountByDeptID(ctx context.Context, deptID string) (int64, error) {
	var count int64
	if err := r.DB(ctx).Model(&model.User{}).
		Where("delete_at IS NULL AND dept_id = ?", deptID).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// UpdateDeptNameByDeptID 部门改名时同步刷新关联人员的冗余 dept_name。
func (r *UserRepo) UpdateDeptNameByDeptID(ctx context.Context, deptID, deptName string) error {
	return r.DB(ctx).
		Model(&model.User{}).
		Where("delete_at IS NULL AND dept_id = ?", deptID).
		Updates(map[string]any{
			"dept_name": deptName,
			"update_at": time.Now(),
		}).Error
}

// UpdateStatus 局部更新账号启用/停用状态并递增令牌版本号（使用 map 避免 status=0 被忽略）。
func (r *UserRepo) UpdateStatus(ctx context.Context, userID string, status int16) error {
	return r.DB(ctx).
		Model(&model.User{}).
		Where("user_id = ? AND delete_at IS NULL", userID).
		Updates(map[string]any{
			"status":        status,
			"token_version": gorm.Expr("token_version + 1"),
			"update_at":     time.Now(),
		}).Error
}

// UpdatePassword 更新指定人员的密码哈希并递增令牌版本号以使旧 JWT 立即失效。
func (r *UserRepo) UpdatePassword(ctx context.Context, userID, passwordHash string) error {
	return r.DB(ctx).
		Model(&model.User{}).
		Where("user_id = ? AND delete_at IS NULL", userID).
		Updates(map[string]any{
			"password_hash": passwordHash,
			"token_version": gorm.Expr("token_version + 1"),
			"update_at":     time.Now(),
		}).Error
}

// SoftDelete 软删除指定人员记录并递增令牌版本号。
func (r *UserRepo) SoftDelete(ctx context.Context, userID string) error {
	now := time.Now()
	return r.DB(ctx).
		Model(&model.User{}).
		Where("user_id = ? AND delete_at IS NULL", userID).
		Updates(map[string]any{
			"delete_at":     now,
			"token_version": gorm.Expr("token_version + 1"),
			"update_at":     now,
		}).Error
}

// EnsureInitAdmin 若系统尚无任何管理员账号，则按配置创建一个默认管理员。
func (r *UserRepo) EnsureInitAdmin(ctx context.Context, account, password, name string) (bool, error) {
	account = strings.TrimSpace(account)
	if account == "" || password == "" {
		return false, nil
	}
	var count int64
	if err := r.DB(ctx).
		Model(&model.User{}).
		Where("role = ? AND delete_at IS NULL", port.RoleAdmin).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(name) == "" {
		name = "系统管理员"
	}
	user := &model.User{
		UserID:       uuid.NewString(),
		Source:       model.UserSourceLocal,
		Account:      account,
		PasswordHash: string(hash),
		Name:         name,
		Role:         port.RoleAdmin,
		Status:       model.UserStatusActive,
	}
	if err := r.Create(ctx, user); err != nil {
		return false, err
	}
	return true, nil
}

// IsNotFound 判断是否为 GORM 记录不存在错误。
func IsNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
