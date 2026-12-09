package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"exam-theory/internal/port"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func TestLocalJWTAuth_EmptySecretRejected(t *testing.T) {
	a := NewLocalJWTAuth("   ", 24)
	if _, _, err := a.IssueToken(port.Principal{UserID: "u1", Roles: []string{port.RoleAdmin}}); !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("空密钥签发应返回 ErrEmptySecret，实际 %v", err)
	}

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Request.Header.Set("Authorization", "Bearer anything")
	if _, err := a.Authenticate(c); !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("空密钥验签应返回 ErrEmptySecret，实际 %v", err)
	}
}

func TestLocalJWTAuth_HS256AndValidatorRevocation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := "0123456789abcdef0123456789abcdef"
	a := NewLocalJWTAuth(secret, 2)

	orig := port.Principal{
		UserID:     "u-100",
		IdentityNo: "ID001",
		Name:       "旧姓名",
		Roles:      []string{port.RoleAdmin},
	}
	tokenStr, _, err := a.IssueTokenWithVersion(orig, 2)
	if err != nil {
		t.Fatalf("签发 JWT 失败: %v", err)
	}

	// 1. 算法校验：HS384 应被拒绝（仅允许 HS256）。
	hs384Token, err := jwt.NewWithClaims(jwt.SigningMethodHS384, claims{
		Principal:    orig,
		TokenVersion: 2,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   orig.UserID,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("构造 HS384 测试 token 失败: %v", err)
	}
	w0 := httptest.NewRecorder()
	c0, _ := gin.CreateTestContext(w0)
	c0.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c0.Request.Header.Set("Authorization", "Bearer "+hs384Token)
	if _, err := a.Authenticate(c0); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("非 HS256 算法 token 应被拒绝，实际 %v", err)
	}

	// 2. 注入实时校验器：版本号一致时放行并返回最新资料；版本号递增后旧 token 立即失效。
	currentVersion := 2
	a.SetValidator(func(_ context.Context, p port.Principal, ver int) (*port.Principal, error) {
		if ver != currentVersion {
			return nil, ErrInvalidToken
		}
		return &port.Principal{
			UserID:     p.UserID,
			IdentityNo: p.IdentityNo,
			Name:       "新姓名",
			Roles:      []string{port.RoleManager},
		}, nil
	})

	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c1.Request.Header.Set("Authorization", "Bearer "+tokenStr)
	got, err := a.Authenticate(c1)
	if err != nil {
		t.Fatalf("有效版本 token 应通过鉴权: %v", err)
	}
	if got.Name != "新姓名" || !got.HasAnyRole(port.RoleManager) || got.HasAnyRole(port.RoleAdmin) {
		t.Fatalf("期望返回实时刷新后的身份信息，实际 %+v", got)
	}

	// 模拟改密/停用/降权后版本号递增，旧 token 立即失效。
	currentVersion = 3
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c2.Request.Header.Set("Authorization", "Bearer "+tokenStr)
	if _, err := a.Authenticate(c2); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("版本号变更后旧 token 应立即失效，实际 %v", err)
	}
}

func TestLocalJWTAuth_SilentRenewalAndMaxSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := "0123456789abcdef0123456789abcdef"

	baseTime := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)
	now := baseTime

	a := NewLocalJWTAuth(secret, 24)
	a.nowFn = func() time.Time { return now }
	// 剩余 <= 4h 触发续期，最长连续会话 30h。
	a.SetRenewPolicy(4*time.Hour, 30*time.Hour)
	a.SetValidator(func(_ context.Context, p port.Principal, ver int) (*port.Principal, error) {
		if ver != 5 {
			return nil, ErrInvalidToken
		}
		return &port.Principal{
			UserID:     p.UserID,
			IdentityNo: p.IdentityNo,
			Name:       "最新姓名",
			Roles:      []string{port.RoleExaminee},
		}, nil
	})

	orig := port.Principal{
		UserID:     "u-renew",
		IdentityNo: "ID002",
		Name:       "旧姓名",
		Roles:      []string{port.RoleExaminee},
	}
	tok, exp, err := a.IssueTokenWithVersion(orig, 5)
	if err != nil {
		t.Fatalf("签发初始 token 失败: %v", err)
	}
	if !exp.Equal(baseTime.Add(24 * time.Hour)) {
		t.Fatalf("期望初始过期时间 +24h，实际 %v", exp)
	}

	// 1. 刚登录后 10h（剩余 14h > 4h）：不应触发续期。
	now = baseTime.Add(10 * time.Hour)
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c1.Request.Header.Set("Authorization", "Bearer "+tok)
	if _, err := a.Authenticate(c1); err != nil {
		t.Fatalf("窗口外鉴权失败: %v", err)
	}
	if got := w1.Header().Get(HeaderNewToken); got != "" {
		t.Fatalf("未进入续期窗口不应下发 %s，实际 %q", HeaderNewToken, got)
	}

	// 2. 登录后 21h（剩余 3h <= 4h）：触发静默续期，但受 maxSession=30h 截断（exp = baseTime + 30h）。
	now = baseTime.Add(21 * time.Hour)
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c2.Request.Header.Set("Authorization", "Bearer "+tok)
	if _, err := a.Authenticate(c2); err != nil {
		t.Fatalf("窗口内鉴权失败: %v", err)
	}
	newTok := w2.Header().Get(HeaderNewToken)
	newExpStr := w2.Header().Get(HeaderNewTokenExpiresAt)
	if newTok == "" || newTok == tok {
		t.Fatalf("进入续期窗口应下发新的 %s，实际 %q", HeaderNewToken, newTok)
	}
	wantCappedExp := baseTime.Add(30 * time.Hour).Format(tokenTimeLayout)
	if newExpStr != wantCappedExp {
		t.Fatalf("期望续期过期时间受 maxSession 限制为 %s，实际 %s", wantCappedExp, newExpStr)
	}

	// 验证新 token 继承了首次登录 auth_time、TokenVersion 和刷新后的用户信息。
	parsed, err := jwt.ParseWithClaims(newTok, &claims{}, func(t *jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithTimeFunc(a.now))
	if err != nil || !parsed.Valid {
		t.Fatalf("新签发的 token 无法通过验签: %v", err)
	}
	newClaims := parsed.Claims.(*claims)
	if newClaims.AuthTime != baseTime.Unix() {
		t.Fatalf("期望延续首次登录 auth_time=%d，实际 %d", baseTime.Unix(), newClaims.AuthTime)
	}
	if newClaims.TokenVersion != 5 || newClaims.Principal.Name != "最新姓名" {
		t.Fatalf("新 token 载荷异常: %+v", newClaims)
	}

	// 3. 登录后 28h（新 token 剩余 2h <= 4h，但已触达 maxSession=30h 上限）：不再下发续期头。
	now = baseTime.Add(28 * time.Hour)
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c3.Request.Header.Set("Authorization", "Bearer "+newTok)
	if _, err := a.Authenticate(c3); err != nil {
		t.Fatalf("上限前最后窗口鉴权应通过: %v", err)
	}
	if got := w3.Header().Get(HeaderNewToken); got != "" {
		t.Fatalf("已达最大连续会话上限不应继续续期，实际 %q", got)
	}

	// 4. renewWindow 超过 ttl/2 时自动收窄到 ttl/2，避免刚签发就立即续期。
	a2 := NewLocalJWTAuth(secret, 2)
	a2.nowFn = func() time.Time { return now }
	a2.SetRenewPolicy(10*time.Hour, 0)
	if a2.renewWindow != time.Hour {
		t.Fatalf("期望 renewWindow 收窄为 ttl/2 (1h)，实际 %v", a2.renewWindow)
	}
}
