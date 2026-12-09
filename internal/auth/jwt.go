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

const (
	principalContextKey = "exam_theory_principal"

	// HeaderNewToken 响应头静默续期时下发的新 JWT 凭证。
	HeaderNewToken = "X-New-Token"
	// HeaderNewTokenExpiresAt 响应头静默续期时下发的新凭证过期时间（YYYY-MM-DD HH:mm:ss）。
	HeaderNewTokenExpiresAt = "X-New-Token-Expires-At"

	tokenTimeLayout = "2006-01-02 15:04:05"
)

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
	Principal    port.Principal `json:"principal"`           // 标准用户身份信息
	TokenVersion int            `json:"ver,omitempty"`       // 签发时的账号令牌版本号
	AuthTime     int64          `json:"auth_time,omitempty"` // 首次登录时间（Unix 秒），用于限制最大连续续期上限
	jwt.RegisteredClaims
}

// LocalJWTAuth 独立模式默认认证实现。
// 后续扩展组件模式时，可新增实现 port.Authenticator 的 SSO/ExternalJWT 适配器并按 config.Mode 切换。
type LocalJWTAuth struct {
	secret      []byte             // HS256 签名密钥
	ttl         time.Duration      // Token 有效时长
	renewWindow time.Duration      // 剩余有效期 <= 该阈值时触发响应头静默续期（<= 0 表示关闭）
	maxSession  time.Duration      // 单次登录会话最长连续续期上限（<= 0 表示不限制）
	validator   PrincipalValidator // 可选实时账号状态与版本号校验钩子
	nowFn       func() time.Time   // 当前时间获取函数（默认 time.Now，便于单元测试注入）
}

// NewLocalJWTAuth 创建本地 JWT 认证器实例。
func NewLocalJWTAuth(secret string, expireHours int) *LocalJWTAuth {
	if expireHours <= 0 {
		expireHours = 24
	}
	return &LocalJWTAuth{
		secret: []byte(strings.TrimSpace(secret)),
		ttl:    time.Duration(expireHours) * time.Hour,
		nowFn:  time.Now,
	}
}

// SetRenewPolicy 配置响应头静默续期策略。
// renewWindow <= 0 表示关闭静默续期；若超过有效期一半则自动收窄为 ttl/2，避免每次请求重复换发。
// maxSession <= 0 表示不限制连续续期总时长。
func (a *LocalJWTAuth) SetRenewPolicy(renewWindow, maxSession time.Duration) {
	if renewWindow <= 0 {
		a.renewWindow = 0
	} else {
		halfTTL := a.ttl / 2
		if halfTTL > 0 && renewWindow > halfTTL {
			renewWindow = halfTTL
		}
		a.renewWindow = renewWindow
	}
	if maxSession <= 0 {
		a.maxSession = 0
	} else {
		a.maxSession = maxSession
	}
}

func (a *LocalJWTAuth) now() time.Time {
	if a.nowFn != nil {
		return a.nowFn()
	}
	return time.Now()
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
	now := a.now()
	return a.signToken(p, tokenVersion, now, now, now.Add(a.ttl))
}

func (a *LocalJWTAuth) signToken(p port.Principal, tokenVersion int, now, authTime, expiresAt time.Time) (string, time.Time, error) {
	if len(a.secret) == 0 {
		return "", time.Time{}, ErrEmptySecret
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Principal:    p,
		TokenVersion: tokenVersion,
		AuthTime:     authTime.Unix(),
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
// 若已开启静默续期且当前凭证剩余有效期落入续期窗口内，则在响应头写入 X-New-Token 与 X-New-Token-Expires-At。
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
		jwt.WithTimeFunc(a.now),
	)
	if err != nil || !parsed.Valid {
		return nil, ErrInvalidToken
	}
	cl, ok := parsed.Claims.(*claims)
	if !ok || cl.Principal.UserID == "" {
		return nil, ErrInvalidToken
	}
	result := &cl.Principal
	if a.validator != nil {
		ctx := context.Background()
		if c != nil && c.Request != nil {
			ctx = c.Request.Context()
		}
		refreshed, err := a.validator(ctx, cl.Principal, cl.TokenVersion)
		if err != nil || refreshed == nil {
			return nil, ErrInvalidToken
		}
		result = refreshed
	}
	a.tryRenew(c, cl, *result)
	return result, nil
}

// tryRenew 在凭证临近过期且未达会话上限时，静默签发新 JWT 并写入响应头。
func (a *LocalJWTAuth) tryRenew(c *gin.Context, cl *claims, latest port.Principal) {
	if c == nil || a.renewWindow <= 0 || cl == nil || cl.ExpiresAt == nil {
		return
	}
	now := a.now()
	oldExp := cl.ExpiresAt.Time
	remaining := oldExp.Sub(now)
	if remaining <= 0 || remaining > a.renewWindow {
		return
	}

	authTime := now
	if cl.AuthTime > 0 {
		authTime = time.Unix(cl.AuthTime, 0)
	} else if cl.IssuedAt != nil {
		authTime = cl.IssuedAt.Time
	}

	nextExp := now.Add(a.ttl)
	if a.maxSession > 0 {
		maxExp := authTime.Add(a.maxSession)
		if nextExp.After(maxExp) {
			nextExp = maxExp
		}
	}
	if !nextExp.After(oldExp) {
		return
	}

	newToken, expiresAt, err := a.signToken(latest, cl.TokenVersion, now, authTime, nextExp)
	if err != nil || newToken == "" {
		return
	}
	c.Header(HeaderNewToken, newToken)
	c.Header(HeaderNewTokenExpiresAt, expiresAt.Format(tokenTimeLayout))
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
