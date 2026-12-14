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

func TestRouter_WebStaticAndSPAFallback(t *testing.T) {
	baseDir := t.TempDir()
	webDir := filepath.Join(baseDir, "web")
	assetsDir := filepath.Join(webDir, "assets")
	debugDir := filepath.Join(baseDir, "debug")
	uploadsDir := filepath.Join(baseDir, "uploads")
	for _, dir := range []string{assetsDir, debugDir, uploadsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("创建测试目录失败: %v", err)
		}
	}

	const indexHTML = "<!doctype html><html><body>exam-theory-spa</body></html>"
	const appJS = "console.log('exam-theory');"
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte(indexHTML), 0o600); err != nil {
		t.Fatalf("写入 index.html 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "app.js"), []byte(appJS), 0o600); err != nil {
		t.Fatalf("写入 app.js 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(debugDir, "index.html"), []byte("debug-secret"), 0o600); err != nil {
		t.Fatalf("写入 debug/index.html 失败: %v", err)
	}

	jwtAuth := auth.NewLocalJWTAuth("0123456789abcdef0123456789abcdef", 2)
	cfg := &config.Config{
		Mode: config.ModeStandalone,
		Server: config.ServerConfig{
			GinMode: "release",
			WebDir:  webDir,
		},
		File: config.FileConfig{
			StorageDir:   uploadsDir,
			PublicPrefix: "/uploads",
		},
	}

	engine := NewEngine(RouterDeps{
		Config:        cfg,
		Logger:        zap.NewNop(),
		Authenticator: jwtAuth,
		LocalJWT:      jwtAuth,
	})

	// 1. 根路径返回 index.html 且禁用缓存。
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "exam-theory-spa") {
		t.Fatalf("GET / 应返回前端 index.html，实际 status=%d body=%q", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("GET / 应设置 Cache-Control: no-cache，实际 %q", w.Header().Get("Cache-Control"))
	}

	// 2. 静态构建产物（如 JS）直接返回文件内容。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if w.Code != http.StatusOK || w.Body.String() != appJS {
		t.Fatalf("GET /assets/app.js 应返回静态脚本，实际 status=%d body=%q", w.Code, w.Body.String())
	}

	// 3. 扫码直考等前端 History 路由回退到 index.html。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/exam/join?entry_code=ABC123456789", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "exam-theory-spa") {
		t.Fatalf("GET /exam/join 应回退返回 index.html，实际 status=%d body=%q", w.Code, w.Body.String())
	}

	// 4. 缺失的静态资源文件返回 404，不误返回 index.html。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/assets/not-found.js", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("缺失的 JS 资源应返回 404，实际 %d", w.Code)
	}

	// 5. 未命中的 /api/* 路由返回 JSON 404，绝不返回 index.html。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/not-exists", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("未命中的 API 应返回 404，实际 %d", w.Code)
	}
	var env Envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("未命中的 API 应返回 JSON 信封，实际 body=%q err=%v", w.Body.String(), err)
	}
	if env.Code != CodeFail {
		t.Fatalf("未命中的 API 业务码应为 -1，实际 %+v", env)
	}

	// 6. release 模式下 /debug 不应回退到前端页，也不应暴露 static/debug。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/debug", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("release 模式下 GET /debug 应返回 404，实际 %d", w.Code)
	}

	// 7. 目录穿越尝试不能读取到 webDir 之外的文件。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/../debug/index.html", nil))
	if strings.Contains(w.Body.String(), "debug-secret") {
		t.Fatalf("目录穿越不应读取到 webDir 外部文件")
	}

	// 8. /uploads 下不存在的文件返回 404，不回退到 index.html。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/uploads/missing.png", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("缺失的上传文件应返回 404，实际 %d", w.Code)
	}
}

func TestRouter_WebStaticSubPathPrefix(t *testing.T) {
	baseDir := t.TempDir()
	examDir := filepath.Join(baseDir, "exam")
	assetsDir := filepath.Join(examDir, "assets")
	debugDir := filepath.Join(baseDir, "debug")
	uploadsDir := filepath.Join(baseDir, "uploads")
	for _, dir := range []string{assetsDir, debugDir, uploadsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("创建测试目录失败: %v", err)
		}
	}

	const indexHTML = `<!doctype html><html><head><script src="/exam/assets/app.js"></script></head><body>exam-subpath-spa</body></html>`
	const appJS = "console.log('exam-subpath');"
	if err := os.WriteFile(filepath.Join(examDir, "index.html"), []byte(indexHTML), 0o600); err != nil {
		t.Fatalf("写入 index.html 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "app.js"), []byte(appJS), 0o600); err != nil {
		t.Fatalf("写入 app.js 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(debugDir, "index.html"), []byte("debug-secret"), 0o600); err != nil {
		t.Fatalf("写入 debug/index.html 失败: %v", err)
	}

	jwtAuth := auth.NewLocalJWTAuth("0123456789abcdef0123456789abcdef", 2)
	cfg := &config.Config{
		Mode: config.ModeStandalone,
		Server: config.ServerConfig{
			GinMode:   "release",
			WebDir:    examDir,
			WebPrefix: "/exam",
		},
		File: config.FileConfig{
			StorageDir:   uploadsDir,
			PublicPrefix: "/uploads",
		},
	}

	engine := NewEngine(RouterDeps{
		Config:        cfg,
		Logger:        zap.NewNop(),
		Authenticator: jwtAuth,
		LocalJWT:      jwtAuth,
	})

	// 1. 访问根路径 / 自动 302 重定向到 /exam/ 并保留查询参数。
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/?from=root", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/exam/?from=root" {
		t.Fatalf("GET / 应 302 重定向到 /exam/?from=root，实际 status=%d location=%q", w.Code, w.Header().Get("Location"))
	}

	// 2. 访问 /exam（无尾斜杠）自动 302 重定向到 /exam/。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/exam", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/exam/" {
		t.Fatalf("GET /exam 应 302 重定向到 /exam/，实际 status=%d location=%q", w.Code, w.Header().Get("Location"))
	}

	// 3. 访问 /exam/ 返回 index.html 且禁用缓存。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/exam/", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "exam-subpath-spa") {
		t.Fatalf("GET /exam/ 应返回前端 index.html，实际 status=%d body=%q", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("GET /exam/ 应设置 Cache-Control: no-cache，实际 %q", w.Header().Get("Cache-Control"))
	}

	// 4. 静态资源 /exam/assets/app.js 准确直出。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/exam/assets/app.js", nil))
	if w.Code != http.StatusOK || w.Body.String() != appJS {
		t.Fatalf("GET /exam/assets/app.js 应返回静态脚本，实际 status=%d body=%q", w.Code, w.Body.String())
	}

	// 5. 扫码直考路由 /exam/join?entry_code=... 回退返回 index.html。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/exam/join?entry_code=ABC123456789", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "exam-subpath-spa") {
		t.Fatalf("GET /exam/join 应回退返回 index.html，实际 status=%d body=%q", w.Code, w.Body.String())
	}

	// 6. 缺失的静态资源 /exam/assets/missing.js 返回 404，不回退 index.html。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/exam/assets/missing.js", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("缺失的 JS 资源应返回 404，实际 %d", w.Code)
	}

	// 7. 非 /exam 前缀的未知路径返回 404。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/other/page", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("非 /exam 前缀的未知路径应返回 404，实际 %d", w.Code)
	}

	// 8. 目录穿越尝试不能读取到 webDir 之外的文件。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/exam/../debug/index.html", nil))
	if strings.Contains(w.Body.String(), "debug-secret") {
		t.Fatalf("目录穿越不应读取到 webDir 外部文件")
	}

	// 9. /api/* 404 依然返回 JSON 信封。
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/not-exists", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("未命中的 API 应返回 404，实际 %d", w.Code)
	}
}

func TestRouter_CORSExposesRenewalHeaders(t *testing.T) {
	jwtAuth := auth.NewLocalJWTAuth("0123456789abcdef0123456789abcdef", 24)
	cfg := &config.Config{
		Mode: config.ModeStandalone,
		Server: config.ServerConfig{
			GinMode: "test",
		},
		File: config.FileConfig{
			StorageDir:   t.TempDir(),
			PublicPrefix: "/uploads",
		},
	}

	engine := NewEngine(RouterDeps{
		Config:        cfg,
		Logger:        zap.NewNop(),
		Authenticator: jwtAuth,
		LocalJWT:      jwtAuth,
	})

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://frontend.example.com")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	exposed := w.Header().Get("Access-Control-Expose-Headers")
	if !strings.Contains(exposed, auth.HeaderNewToken) || !strings.Contains(exposed, auth.HeaderNewTokenExpiresAt) {
		t.Fatalf("CORS 应暴露静默续期响应头，实际 Access-Control-Expose-Headers=%q", exposed)
	}
}
