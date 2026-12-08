package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadByName_EnvOverridesUnsetYAMLKeys(t *testing.T) {
	tmp := t.TempDir()
	confDir := filepath.Join(tmp, "conf")
	if err := os.MkdirAll(confDir, 0o755); err != nil {
		t.Fatalf("创建临时 conf 目录失败: %v", err)
	}
	// 故意省略 server.public_base_url、server.enable_debug_page 与 auth.jwt_secret，验证环境变量覆盖生效。
	yamlContent := `
mode: standalone
server:
  port: 9100
  gin_mode: debug
database:
  host: 127.0.0.1
  port: 5432
`
	if err := os.WriteFile(filepath.Join(confDir, "envtest.yaml"), []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("写入临时配置失败: %v", err)
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("获取当前目录失败: %v", err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("切换工作目录失败: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	t.Setenv("EXAM_THEORY_SERVER_PUBLIC_BASE_URL", "https://exam.example.com")
	t.Setenv("EXAM_THEORY_SERVER_WEB_DIR", "./custom/web")
	t.Setenv("EXAM_THEORY_SERVER_ENABLE_DEBUG_PAGE", "false")
	t.Setenv("EXAM_THEORY_AUTH_JWT_SECRET", "0123456789abcdef0123456789abcdef")

	cfg, err := LoadByName("envtest")
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if cfg.Server.PublicBaseURL != "https://exam.example.com" {
		t.Errorf("期望 public_base_url 被环境变量覆盖，实际 %q", cfg.Server.PublicBaseURL)
	}
	if cfg.Server.WebDir != "./custom/web" {
		t.Errorf("期望 web_dir 被环境变量覆盖，实际 %q", cfg.Server.WebDir)
	}
	if cfg.Server.EnableDebugPage == nil || *cfg.Server.EnableDebugPage {
		t.Errorf("期望 enable_debug_page 被环境变量覆盖为 false，实际 %v", cfg.Server.EnableDebugPage)
	}
	if cfg.Server.DebugPageEnabled() {
		t.Errorf("DebugPageEnabled 应返回 false")
	}
	if cfg.Auth.IsWeakJWTSecret() {
		t.Errorf("32 字节强密钥不应判为弱密钥")
	}
}

func TestConfigSecurityHelpers(t *testing.T) {
	if !(AuthConfig{JWTSecret: "   "}).IsEmptyJWTSecret() {
		t.Errorf("纯空白密钥应判为空密钥")
	}
	if !(AuthConfig{JWTSecret: "short-secret-20bytes"}).IsWeakJWTSecret() {
		t.Errorf("不足 32 字节密钥应判为弱密钥")
	}
	if !(AuthConfig{JWTSecret: "change-me-in-production-exam-theory-secret"}).IsWeakJWTSecret() {
		t.Errorf("默认占位密钥应判为弱密钥")
	}
	if !(ServerConfig{GinMode: " RELEASE "}).IsReleaseMode() {
		t.Errorf("RELEASE（含大小写与空白）应识别为 release 模式")
	}
	if (ServerConfig{GinMode: "Release"}).DebugPageEnabled() {
		t.Errorf("release 模式未显式开启时默认应关闭 debug 页")
	}
}
