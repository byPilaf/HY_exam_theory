package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadByName_OnlySecretEnvOverrides(t *testing.T) {
	tmp := t.TempDir()
	confDir := filepath.Join(tmp, "conf")
	if err := os.MkdirAll(confDir, 0o755); err != nil {
		t.Fatalf("创建临时 conf 目录失败: %v", err)
	}
	// 验证：敏感密码/密钥支持环境变量覆盖；普通配置项不受环境变量影响。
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

	// 敏感字段：应生效
	t.Setenv("EXAM_THEORY_DATABASE_PASSWORD", "env-db-pass")
	t.Setenv("EXAM_THEORY_AUTH_JWT_SECRET", "0123456789abcdef0123456789abcdef")
	t.Setenv("EXAM_THEORY_AUTH_INIT_ADMIN_PASSWORD", "EnvAdmin#123")
	// 非敏感字段：应被忽略
	t.Setenv("EXAM_THEORY_SERVER_PORT", "9999")
	t.Setenv("EXAM_THEORY_SERVER_WEB_DIR", "./custom/web")
	t.Setenv("EXAM_THEORY_SERVER_WEB_PREFIX", "/custom")

	cfg, err := LoadByName("envtest")
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if cfg.ConfName != "envtest" {
		t.Errorf("期望 ConfName 为 envtest，实际 %q", cfg.ConfName)
	}
	if cfg.Database.Password != "env-db-pass" {
		t.Errorf("期望 database.password 被环境变量覆盖，实际 %q", cfg.Database.Password)
	}
	if cfg.Auth.IsWeakJWTSecret() {
		t.Errorf("32 字节强密钥不应判为弱密钥")
	}
	if cfg.Auth.InitAdminPassword != "EnvAdmin#123" {
		t.Errorf("期望 auth.init_admin_password 被环境变量覆盖，实际 %q", cfg.Auth.InitAdminPassword)
	}
	if cfg.Server.Port != 9100 {
		t.Errorf("非敏感字段 server.port 不应被环境变量覆盖，期望 9100，实际 %d", cfg.Server.Port)
	}
	if cfg.Server.WebDir != "./static/exam" {
		t.Errorf("非敏感字段 server.web_dir 不应被环境变量覆盖，期望 ./static/exam，实际 %q", cfg.Server.WebDir)
	}
	if cfg.Server.WebPrefix != "/exam" {
		t.Errorf("非敏感字段 server.web_prefix 不应被环境变量覆盖，期望 /exam，实际 %q", cfg.Server.WebPrefix)
	}
	if cfg.DebugPageEnabled() {
		t.Errorf("非 dev 配置名不应开启 debug 页")
	}
	if cfg.Auth.JWTRenewWindowHours != 4 {
		t.Errorf("默认静默续期窗口应为 4 小时，实际 %d", cfg.Auth.JWTRenewWindowHours)
	}
	if cfg.Auth.JWTMaxSessionHours != 168 {
		t.Errorf("默认最大连续会话时长应为 168 小时，实际 %d", cfg.Auth.JWTMaxSessionHours)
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
	if !(Config{ConfName: "dev"}).DebugPageEnabled() {
		t.Errorf("dev 环境应开启 debug 原型页")
	}
	if !(Config{ConfName: " DEV "}).DebugPageEnabled() {
		t.Errorf("DEV（含大小写与空白）应开启 debug 原型页")
	}
	if (Config{ConfName: "prod"}).DebugPageEnabled() {
		t.Errorf("prod 环境不应开启 debug 原型页")
	}
	if (Config{ConfName: "test"}).DebugPageEnabled() {
		t.Errorf("test 环境不应开启 debug 原型页")
	}
	if (Config{}).DebugPageEnabled() {
		t.Errorf("未指定环境名不应开启 debug 原型页")
	}
}
