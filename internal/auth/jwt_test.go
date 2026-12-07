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
