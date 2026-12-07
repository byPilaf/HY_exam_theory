package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"exam-theory/internal/port"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

const principalContextKey = "exam_theory_principal"

var (
	ErrMissingToken = errors.New("缺少登录凭证 token")
	ErrInvalidToken = errors.New("无效或已过期的 token")
	ErrEmptySecret  = errors.New("JWT 签名密钥未配置")
)

// PrincipalValidator 可选的实时用户状态校验钩子，用于在验签通过后核对账号未被停用/删除、
// 令牌版本号未失效，并返回最新的标准身份信息。
type PrincipalValidator func(ctx context.Context, principal port.Principal, tokenVersion int) (*port.Principal, error)

// claims JWT 载荷结构。
type claims struct {
	Principal    port.Principal `json:"principal"`     // 标准用户身份信息
	TokenVersion int            `json:"ver,omitempty"` // 签发时的账号令牌版本号
	jwt.RegisteredClaims
}

// LocalJWTAuth 独立模式默认认证实现。
// 后续扩展组件模式时，可新增实现 port.Authenticator 的 SSO/ExternalJWT 适配器并按 config.Mode 切换。
type LocalJWTAuth struct {
	secret    []byte             // HS256 签名密钥
	ttl       time.Duration      // Token 有效时长
	validator PrincipalValidator // 可选实时账号状态与版本号校验钩子
}

// NewLocalJWTAuth 创建本地 JWT 认证器实例。
func NewLocalJWTAuth(secret string, expireHours int) *LocalJWTAuth {
	if expireHours <= 0 {
		expireHours = 24
	}
	return &LocalJWTAuth{
		secret: []byte(strings.TrimSpace(secret)),
		ttl:    time.Duration(expireHours) * time.Hour,
	}
}

// SetValidator 注入实时用户状态校验钩子（独立模式下用于在改密/降权/停用/删号后立即失效旧 Token）。
func (a *LocalJWTAuth) SetValidator(fn PrincipalValidator) {
	a.validator = fn
}

// IssueToken 为指定用户身份签发 HS256 JWT（默认版本号 1），返回 token 字符串及过期时间。
func (a *LocalJWTAuth) IssueToken(p port.Principal) (string, time.Time, error) {
	return a.IssueTokenWithVersion(p, 1)
}

// IssueTokenWithVersion 为指定用户身份及令牌版本号签发 HS256 JWT，返回 token 字符串及过期时间。
func (a *LocalJWTAuth) IssueTokenWithVersion(p port.Principal, tokenVersion int) (string, time.Time, error) {
	if len(a.secret) == 0 {
		return "", time.Time{}, ErrEmptySecret
	}
	now := time.Now()
	expiresAt := now.Add(a.ttl)
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Principal:    p,
		TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   p.UserID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	})
	signed, err := token.SignedString(a.secret)
	return signed, expiresAt, err
}

// Authenticate 从请求头或查询参数提取并校验 JWT，解析出标准 Principal。
func (a *LocalJWTAuth) Authenticate(c *gin.Context) (*port.Principal, error) {
	if len(a.secret) == 0 {
		return nil, ErrEmptySecret
	}
	raw := extractToken(c)
	if raw == "" {
		return nil, ErrMissingToken
	}
	parsed, err := jwt.ParseWithClaims(
		raw,
		&claims{},
		func(t *jwt.Token) (any, error) {
			if t.Method == nil || t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, ErrInvalidToken
			}
			return a.secret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
	)
	if err != nil || !parsed.Valid {
		return nil, ErrInvalidToken
	}
	cl, ok := parsed.Claims.(*claims)
	if !ok || cl.Principal.UserID == "" {
		return nil, ErrInvalidToken
	}
	p := cl.Principal
	if a.validator != nil {
		ctx := context.Background()
		if c != nil && c.Request != nil {
			ctx = c.Request.Context()
		}
		refreshed, err := a.validator(ctx, p, cl.TokenVersion)
		if err != nil || refreshed == nil {
			return nil, ErrInvalidToken
		}
		return refreshed, nil
	}
	return &p, nil
}

// extractToken 按 Authorization Bearer -> Header token -> Query token 顺序提取凭证。
func extractToken(c *gin.Context) string {
	if authz := strings.TrimSpace(c.GetHeader("Authorization")); authz != "" {
		if strings.HasPrefix(strings.ToLower(authz), "bearer ") {
			return strings.TrimSpace(authz[7:])
		}
	}
	if tok := strings.TrimSpace(c.GetHeader("token")); tok != "" {
		return tok
	}
	return strings.TrimSpace(c.Query("token"))
}

// SetPrincipal 将解析出的标准身份存入 Gin Context。
func SetPrincipal(c *gin.Context, p *port.Principal) {
	c.Set(principalContextKey, p)
}

// GetPrincipal 从 Gin Context 读取当前登录身份。
func GetPrincipal(c *gin.Context) (*port.Principal, bool) {
	val, exists := c.Get(principalContextKey)
	if !exists {
		return nil, false
	}
	p, ok := val.(*port.Principal)
	return p, ok && p != nil
}
