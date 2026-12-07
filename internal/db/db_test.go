package db

import (
	"strings"
	"testing"

	"exam-theory/internal/config"
)

func TestBuildPostgresDSN_EscapesSpecialChars(t *testing.T) {
	cfg := config.DatabaseConfig{
		Host:     "192.168.1.10",
		Port:     5432,
		User:     "exam_user",
		Password: `p@ss'w\ord sslmode=disable`,
		DBName:   "exam_theory",
		SSLMode:  "disable",
		TimeZone: "Asia/Shanghai",
	}
	dsn := buildPostgresDSN(cfg)
	wantPwd := `password='p@ss\'w\\ord sslmode=disable'`
	if !strings.Contains(dsn, wantPwd) {
		t.Fatalf("DSN 未正确转义含空格/单引号/反斜杠的密码:\n got: %s\nwant: %s", dsn, wantPwd)
	}
	if !strings.Contains(dsn, "host='192.168.1.10' port=5432") {
		t.Fatalf("DSN 主机或端口格式异常: %s", dsn)
	}
}
