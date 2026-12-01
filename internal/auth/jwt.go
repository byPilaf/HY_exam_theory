package auth

import (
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
)

type claims struct {
	Principal port.Principal `json:"principal"`
	jwt.RegisteredClaims
}

// LocalJWTAuth 独立模式默认认证实现。
// 后续扩展组件模式时，可新增实现 port.Authenticator 的 SSO/ExternalJWT 适配器并按 config.Mode 切换。
type LocalJWTAuth struct {
	secret []byte
	ttl    time.Duration
}

func NewLocalJWTAuth(secret string, expireHours int) *LocalJWTAuth {
	if expireHours <= 0 {
		expireHours = 24
	}
	return &LocalJWTAuth{
		secret: []byte(secret),
		ttl:    time.Duration(expireHours) * time.Hour,
	}
}

func (a *LocalJWTAuth) IssueToken(p port.Principal) (string, time.Time, error) {
	now := time.Now()
	expiresAt := now.Add(a.ttl)
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Principal: p,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   p.UserID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	})
	signed, err := token.SignedString(a.secret)
	return signed, expiresAt, err
}

func (a *LocalJWTAuth) Authenticate(c *gin.Context) (*port.Principal, error) {
	raw := extractToken(c)
	if raw == "" {
		return nil, ErrMissingToken
	}
	parsed, err := jwt.ParseWithClaims(raw, &claims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return a.secret, nil
	})
	if err != nil || !parsed.Valid {
		return nil, ErrInvalidToken
	}
	cl, ok := parsed.Claims.(*claims)
	if !ok || cl.Principal.UserID == "" {
		return nil, ErrInvalidToken
	}
	p := cl.Principal
	return &p, nil
}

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
