package api

import (
	"strings"

	"exam-theory/internal/auth"
	"exam-theory/internal/model"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

// AuthHandler 认证相关 HTTP 处理器（独立模式登录、自助注册、当前身份查询与个人密码修改）。
type AuthHandler struct {
	users           *repo.UserRepo               // 人员数据访问层
	jwt             *auth.LocalJWTAuth           // 本地 JWT 签发器
	userService     *service.UserService         // 人员业务服务
	registerService *service.UserRegisterService // 自助注册与审批业务服务
}

// NewAuthHandler 创建认证处理器实例。
func NewAuthHandler(
	users *repo.UserRepo,
	jwtAuth *auth.LocalJWTAuth,
	userService *service.UserService,
	registerService *service.UserRegisterService,
) *AuthHandler {
	return &AuthHandler{
		users:           users,
		jwt:             jwtAuth,
		userService:     userService,
		registerService: registerService,
	}
}

// loginRequest 登录请求入参。
type loginRequest struct {
	Account  string `json:"account"`  // 登录账号或证件号
	Password string `json:"password"` // 登录密码
}

// loginResponse 登录成功返回结构。
type loginResponse struct {
	Token     string         `json:"token"`      // JWT 访问凭证
	ExpiresAt string         `json:"expires_at"` // 凭证过期时间（YYYY-MM-DD HH:mm:ss）
	User      port.Principal `json:"user"`       // 当前登录用户身份信息
}

// Login 校验账号密码并签发独立模式 JWT。
func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if !DecodeJSON(c, &req) {
		return
	}
	req.Account = strings.TrimSpace(req.Account)
	if req.Account == "" || req.Password == "" {
		Fail(c, "请输入账号和密码", nil)
		return
	}
	user, err := h.users.FindForLogin(c.Request.Context(), req.Account)
	if err != nil {
		if repo.IsNotFound(err) {
			if h.registerService != nil {
				if hint, ok := h.registerService.CheckLoginHint(c.Request.Context(), req.Account, req.Password); ok {
					Fail(c, hint, nil)
					return
				}
			}
			Fail(c, "账号或密码错误", nil)
			return
		}
		Fail(c, "登录校验失败", err)
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		Fail(c, "账号或密码错误", nil)
		return
	}
	if user.Status != model.UserStatusActive {
		Fail(c, "账号已停用，请联系管理员", nil)
		return
	}

	principal := port.Principal{
		UserID:     user.UserID,
		ExternalID: user.ExternalID,
		IdentityNo: user.IdentityNo,
		Name:       user.Name,
		DeptName:   user.DeptName,
		Roles:      []string{user.Role},
	}
	token, expiresAt, err := h.jwt.IssueTokenWithVersion(principal, user.TokenVersion)
	if err != nil {
		Fail(c, "签发登录凭证失败", err)
		return
	}
	OK(c, loginResponse{
		Token:     token,
		ExpiresAt: expiresAt.Format("2006-01-02 15:04:05"),
		User:      principal,
	})
}

// Register 公开自助注册接口：仅提交待审核申请，不直接签发登录凭证。
func (h *AuthHandler) Register(c *gin.Context) {
	if h.registerService == nil {
		Fail(c, "当前模式未开启自助注册", nil)
		return
	}
	var req service.RegisterInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.registerService.Register(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// Me 返回当前已认证用户的标准身份信息。
func (h *AuthHandler) Me(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	OK(c, principal)
}

// changePasswordRequest 修改个人密码请求入参。
type changePasswordRequest struct {
	OldPassword string `json:"old_password"` // 原密码
	NewPassword string `json:"new_password"` // 新密码（至少 6 位）
}

// ChangePassword 校验原密码并更新当前登录用户密码。
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req changePasswordRequest
	if !DecodeJSON(c, &req) {
		return
	}
	if err := h.userService.ChangePassword(c.Request.Context(), principal.UserID, req.OldPassword, req.NewPassword); err != nil {
		HandleServiceError(c, err)
		return
	}
	// 改密后账号 TokenVersion 已递增，清除本次请求可能写入的旧版本静默续期响应头。
	c.Writer.Header().Del(auth.HeaderNewToken)
	c.Writer.Header().Del(auth.HeaderNewTokenExpiresAt)
	OK(c, gin.H{"updated": true})
}
