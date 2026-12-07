package db

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"exam-theory/internal/config"

	_ "github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// Open 初始化 GORM v2 实例。
// PG 14 与 OpenGauss 6.0.6（PG 兼容模式）统一通过 lib/pq + PreferSimpleProtocol 连接，避免扩展协议与认证兼容坑。
func Open(cfg config.DatabaseConfig) (*gorm.DB, error) {
	driver := strings.ToLower(strings.TrimSpace(cfg.Driver))
	switch driver {
	case "", "postgres", "postgresql", "opengauss":
		return openPostgresCompatible(cfg)
	case "mysql":
		return nil, fmt.Errorf("mysql 驱动尚未启用，如需兼容请引入 gorm.io/driver/mysql 并补充对应方言连接")
	default:
		return nil, fmt.Errorf("不支持的数据库驱动: %s", cfg.Driver)
	}
}

func openPostgresCompatible(cfg config.DatabaseConfig) (*gorm.DB, error) {
	dsn := buildPostgresDSN(cfg)
	sqlDB, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库连接失败: %w", err)
	}
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(time.Duration(cfg.ConnMaxLifetimeMin) * time.Minute)

	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("数据库连通性校验失败: %w", err)
	}

	dialector := postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true, // 关闭隐式预处理语句，兼容 OpenGauss 6.0.6 与连接池
	})
	gormDB, err := gorm.Open(dialector, &gorm.Config{
		Logger:                 gormlogger.Default.LogMode(parseGormLogLevel(cfg.LogLevel)),
		SkipDefaultTransaction: true, // 由 TxManager 显式控制事务，避免单条写操作无谓开事务
	})
	if err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("初始化 GORM 失败: %w", err)
	}
	return gormDB, nil
}

// buildPostgresDSN 构造安全转义后的 lib/pq key=value 连接串，防止密码/库名含空格、单引号或反斜杠时解析失败。
func buildPostgresDSN(cfg config.DatabaseConfig) string {
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s TimeZone=%s",
		quotePGConnValue(cfg.Host),
		cfg.Port,
		quotePGConnValue(cfg.User),
		quotePGConnValue(cfg.Password),
		quotePGConnValue(cfg.DBName),
		quotePGConnValue(cfg.SSLMode),
		quotePGConnValue(cfg.TimeZone),
	)
}

// quotePGConnValue 按 lib/pq 连接串规则对单个参数值转义并加单引号。
func quotePGConnValue(v string) string {
	escaped := strings.ReplaceAll(v, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `\'`)
	return "'" + escaped + "'"
}

func parseGormLogLevel(level string) gormlogger.LogLevel {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "silent":
		return gormlogger.Silent
	case "error":
		return gormlogger.Error
	case "info":
		return gormlogger.Info
	default:
		return gormlogger.Warn
	}
}
