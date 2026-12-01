package api

import (
	"strings"

	"exam-theory/internal/auth"
	"exam-theory/internal/model"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	users *repo.UserRepo
	jwt   *auth.LocalJWTAuth
}

func NewAuthHandler(users *repo.UserRepo, jwtAuth *auth.LocalJWTAuth) *AuthHandler {
	return &AuthHandler{users: users, jwt: jwtAuth}
}

type loginRequest struct {
	Account  string `json:"account"`
	Password string `json:"password"`
}

type loginResponse struct {
	Token     string         `json:"token"`
	ExpiresAt string         `json:"expires_at"`
	User      port.Principal `json:"user"`
}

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
			Fail(c, "账号或密码错误", nil)
			return
		}
		Fail(c, "登录校验失败", err)
		return
	}
	if user.Status != model.UserStatusActive {
		Fail(c, "账号已停用，请联系管理员", nil)
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		Fail(c, "账号或密码错误", nil)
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
	token, expiresAt, err := h.jwt.IssueToken(principal)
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

func (h *AuthHandler) Me(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	OK(c, principal)
}
