package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"exam-theory/internal/auth"
	"exam-theory/internal/config"
	"exam-theory/internal/port"
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestRouter_UploadRoleRestrictionAndStaticHeaders(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "demo.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatalf("写入临时静态文件失败: %v", err)
	}

	jwtAuth := auth.NewLocalJWTAuth("0123456789abcdef0123456789abcdef", 2)
	cfg := &config.Config{
		Mode: config.ModeStandalone,
		Server: config.ServerConfig{
			GinMode: "release",
		},
		File: config.FileConfig{
			StorageDir:   tmpDir,
			PublicPrefix: "/uploads",
		},
	}

	engine := NewEngine(RouterDeps{
		Config:        cfg,
		Logger:        zap.NewNop(),
		Authenticator: jwtAuth,
		LocalJWT:      jwtAuth,
		FileService:   service.NewFileService(nil, nil),
	})

	// 1. examinee 角色调用 /api/upload_file 必须被角色中间件拦截。
	examineeTok, _, err := jwtAuth.IssueToken(port.Principal{
		UserID: "u-examinee",
		Name:   "考生甲",
		Roles:  []string{port.RoleExaminee},
	})
	if err != nil {
		t.Fatalf("签发考生 token 失败: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/upload_file", nil)
	req.Header.Set("Authorization", "Bearer "+examineeTok)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	var env Envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if env.Code != CodeFail || !strings.Contains(env.Message, "无权") {
		t.Fatalf("考生调用 /api/upload_file 应被拦截，实际 %+v", env)
	}

	// 2. 静态目录必须返回防嗅探与沙箱安全响应头。
	staticReq := httptest.NewRequest(http.MethodGet, "/uploads/demo.txt", nil)
	staticW := httptest.NewRecorder()
	engine.ServeHTTP(staticW, staticReq)
	if staticW.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("缺少 X-Content-Type-Options: nosniff 头")
	}
	if !strings.Contains(staticW.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("缺少 Content-Security-Policy sandbox 头，实际 %q", staticW.Header().Get("Content-Security-Policy"))
	}
}

func TestResponse_HidesInternalErrorInReleaseMode(t *testing.T) {
	gin.SetMode(gin.ReleaseMode)
	t.Cleanup(func() { gin.SetMode(gin.TestMode) })

	r := gin.New()
	r.Use(requestContextAndLoggerMiddleware(zap.NewNop(), true))
	r.POST("/boom", func(c *gin.Context) {
		Fail(c, "操作失败", errors.New("pq: duplicate key value violates unique constraint"))
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/boom", nil))

	var env Envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if env.Code != CodeFail || env.Error != "" {
		t.Fatalf("release 模式应隐藏底层错误详情，实际 %+v", env)
	}
}

func TestDecodeJSON_MaxBytesLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/big", func(c *gin.Context) {
		var body map[string]any
		if !DecodeJSON(c, &body) {
			return
		}
		OK(c, body)
	})

	oversized := `{"data":"` + strings.Repeat("a", (2<<20)+1024) + `"}`
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/big", bytes.NewBufferString(oversized)))

	var env Envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if env.Code != CodeFail || !strings.Contains(env.Message, "超过大小限制") {
		t.Fatalf("超 2MB 请求体应返回明确大小限制提示，实际 %+v", env)
	}
}
