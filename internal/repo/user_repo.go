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
)

type UserRepo struct {
	BaseRepo
}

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

// FindForLogin 按账号或证件号（统一按大写匹配）查询未软删用户。
func (r *UserRepo) FindForLogin(ctx context.Context, accountOrIdentity string) (*model.User, error) {
	key := strings.TrimSpace(accountOrIdentity)
	upper := strings.ToUpper(key)
	var user model.User
	err := r.DB(ctx).
		Where("delete_at IS NULL AND (account = ? OR UPPER(identity_no) = ?)", key, upper).
		First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *UserRepo) Create(ctx context.Context, user *model.User) error {
	now := time.Now()
	if user.UserID == "" {
		user.UserID = uuid.NewString()
	}
	if user.CreateAt.IsZero() {
		user.CreateAt = now
	}
	user.UpdateAt = now
	return r.DB(ctx).Create(user).Error
}

// UpdateProfile 使用显式 Select 白名单更新，确保空字符串或 0 值不会被 GORM 忽略。
func (r *UserRepo) UpdateProfile(ctx context.Context, user *model.User) error {
	user.UpdateAt = time.Now()
	return r.DB(ctx).
		Model(&model.User{}).
		Where("user_id = ? AND delete_at IS NULL", user.UserID).
		Select("name", "dept_name", "identity_no", "role", "status", "update_at").
		Updates(user).Error
}

// UpdateStatus 局部状态更新使用 map[string]any，避免 status=0 被忽略。
func (r *UserRepo) UpdateStatus(ctx context.Context, userID string, status int16) error {
	return r.DB(ctx).
		Model(&model.User{}).
		Where("user_id = ? AND delete_at IS NULL", userID).
		Updates(map[string]any{
			"status":    status,
			"update_at": time.Now(),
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

// IsNotFound 判断是否为记录不存在错误。
func IsNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
