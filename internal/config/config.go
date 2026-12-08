package config

import (
	"fmt"
	"strings"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

const (
	ModeStandalone = "standalone" // 独立服务模式
	ModeComponent  = "component"  // 组件集成模式（后续扩展）
)

// Config 系统根配置结构，对应 conf/<name>.yaml。
type Config struct {
	Mode     string         `mapstructure:"mode"`     // 运行模式：standalone | component
	Server   ServerConfig   `mapstructure:"server"`   // HTTP 服务配置
	Database DatabaseConfig `mapstructure:"database"` // 数据库连接配置
	Auth     AuthConfig     `mapstructure:"auth"`     // 认证与默认管理员配置
	File     FileConfig     `mapstructure:"file"`     // 文件存储与访问路径配置
	Log      LogConfig      `mapstructure:"log"`      // 日志输出配置
}

// ServerConfig HTTP 服务监听与超时配置。
type ServerConfig struct {
	Port            int    `mapstructure:"port"`              // 监听端口
	GinMode         string `mapstructure:"gin_mode"`          // Gin 运行模式：debug | release | test
	ReadTimeoutSec  int    `mapstructure:"read_timeout_sec"`  // 请求读取超时（秒）
	WriteTimeoutSec int    `mapstructure:"write_timeout_sec"` // 响应写入超时（秒）
	PublicBaseURL   string `mapstructure:"public_base_url"`   // 对外访问根地址（用于生成扫码直考二维码链接，如 https://exam.example.com）
	WebDir          string `mapstructure:"web_dir"`           // 前端打包静态资源根目录（默认 ./static/web，挂载在根路径 /）
	EnableDebugPage *bool  `mapstructure:"enable_debug_page"` // 是否开启 /debug 联调原型页（未配置时 release 模式默认关闭，其余模式开启）
}

// IsReleaseMode 判断 Gin 是否运行在生产 release 模式（忽略大小写与首尾空白）。
func (s ServerConfig) IsReleaseMode() bool {
	return strings.EqualFold(strings.TrimSpace(s.GinMode), "release")
}

// DebugPageEnabled 判断是否启用 /debug 联调原型页（显式配置优先，否则在非 release 模式下默认开启）。
func (s ServerConfig) DebugPageEnabled() bool {
	if s.EnableDebugPage != nil {
		return *s.EnableDebugPage
	}
	return !s.IsReleaseMode()
}

// DatabaseConfig 数据库连接与连接池配置。
type DatabaseConfig struct {
	Driver             string `mapstructure:"driver"`                // 驱动类型：postgres | opengauss | mysql
	Host               string `mapstructure:"host"`                  // 数据库主机地址
	Port               int    `mapstructure:"port"`                  // 数据库端口
	User               string `mapstructure:"user"`                  // 数据库用户名
	Password           string `mapstructure:"password"`              // 数据库密码
	DBName             string `mapstructure:"dbname"`                // 数据库名
	SSLMode            string `mapstructure:"sslmode"`               // SSL 模式（默认 disable）
	TimeZone           string `mapstructure:"timezone"`              // 时区（默认 Asia/Shanghai）
	MaxOpenConns       int    `mapstructure:"max_open_conns"`        // 最大打开连接数
	MaxIdleConns       int    `mapstructure:"max_idle_conns"`        // 最大空闲连接数
	ConnMaxLifetimeMin int    `mapstructure:"conn_max_lifetime_min"` // 连接最大存活时间（分钟）
	LogLevel           string `mapstructure:"log_level"`             // GORM 日志级别：silent | error | warn | info
}

// AuthConfig JWT 签发与初始管理员配置。
type AuthConfig struct {
	JWTSecret         string `mapstructure:"jwt_secret"`          // JWT HS256 签名密钥
	JWTExpireHours    int    `mapstructure:"jwt_expire_hours"`    // JWT 有效期（小时）
	InitAdminAccount  string `mapstructure:"init_admin_account"`  // 首次启动初始化管理员账号
	InitAdminPassword string `mapstructure:"init_admin_password"` // 首次启动初始化管理员密码
	InitAdminName     string `mapstructure:"init_admin_name"`     // 首次启动初始化管理员姓名
}

// IsEmptyJWTSecret 判断当前 JWT 密钥是否为空。
func (a AuthConfig) IsEmptyJWTSecret() bool {
	return strings.TrimSpace(a.JWTSecret) == ""
}

// IsWeakJWTSecret 判断当前 JWT 密钥是否为空、过短（< 32 字节）或仍为示例模板占位值。
func (a AuthConfig) IsWeakJWTSecret() bool {
	secret := strings.TrimSpace(a.JWTSecret)
	return len(secret) < 32 || secret == "change-me-in-production-exam-theory-secret"
}

// FileConfig 本地文件上传目录与对外访问前缀配置。
type FileConfig struct {
	StorageDir   string `mapstructure:"storage_dir"`   // 磁盘存储根目录
	PublicPrefix string `mapstructure:"public_prefix"` // 静态访问 URL 前缀
}

// LogConfig Zap 日志级别与模式配置。
type LogConfig struct {
	Level       string `mapstructure:"level"`       // 日志级别：debug | info | warn | error
	Development bool   `mapstructure:"development"` // 是否开启开发模式（控制台彩色输出）
}

// Load 解析命令行参数 --conf=dev 并加载对应 conf/<name>.yaml。
func Load() (*Config, error) {
	confName := pflag.String("conf", "dev", "配置文件名称（位于 conf/ 目录下，不含后缀）")
	pflag.Parse()
	return LoadByName(*confName)
}

// LoadByName 按配置名加载 YAML，支持环境变量 EXAM_THEORY_* 覆盖。
func LoadByName(name string) (*Config, error) {
	v := viper.New()
	v.SetConfigName(name)
	v.SetConfigType("yaml")
	v.AddConfigPath("./conf")
	v.AddConfigPath("../conf")
	v.AddConfigPath("../../conf")

	v.SetEnvPrefix("EXAM_THEORY")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	bindAllEnvKeys(v)
	v.AutomaticEnv()

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("解析配置失败: %w", err)
	}
	cfg.applyDefaults()
	return &cfg, nil
}

// bindAllEnvKeys 显式绑定全部叶子配置键到环境变量，避免 Viper 在 YAML 未声明某键时忽略 EXAM_THEORY_* 覆盖。
func bindAllEnvKeys(v *viper.Viper) {
	keys := []string{
		"mode",
		"server.port",
		"server.gin_mode",
		"server.read_timeout_sec",
		"server.write_timeout_sec",
		"server.public_base_url",
		"server.web_dir",
		"server.enable_debug_page",
		"database.driver",
		"database.host",
		"database.port",
		"database.user",
		"database.password",
		"database.dbname",
		"database.sslmode",
		"database.timezone",
		"database.max_open_conns",
		"database.max_idle_conns",
		"database.conn_max_lifetime_min",
		"database.log_level",
		"auth.jwt_secret",
		"auth.jwt_expire_hours",
		"auth.init_admin_account",
		"auth.init_admin_password",
		"auth.init_admin_name",
		"file.storage_dir",
		"file.public_prefix",
		"log.level",
		"log.development",
	}
	for _, k := range keys {
		_ = v.BindEnv(k)
	}
}

// applyDefaults 为未显式填写的配置项填充安全默认值。
func (c *Config) applyDefaults() {
	if c.Mode == "" {
		c.Mode = ModeStandalone
	}
	if c.Server.Port <= 0 {
		c.Server.Port = 9100
	}
	if c.Server.GinMode == "" {
		c.Server.GinMode = "debug"
	}
	if c.Server.ReadTimeoutSec <= 0 {
		c.Server.ReadTimeoutSec = 30
	}
	if c.Server.WriteTimeoutSec <= 0 {
		c.Server.WriteTimeoutSec = 60
	}
	if strings.TrimSpace(c.Server.WebDir) == "" {
		c.Server.WebDir = "./static/web"
	}
	if c.Database.Driver == "" {
		c.Database.Driver = "postgres"
	}
	if c.Database.SSLMode == "" {
		c.Database.SSLMode = "disable"
	}
	if c.Database.TimeZone == "" {
		c.Database.TimeZone = "Asia/Shanghai"
	}
	if c.Database.MaxOpenConns <= 0 {
		c.Database.MaxOpenConns = 50
	}
	if c.Database.MaxIdleConns <= 0 {
		c.Database.MaxIdleConns = 10
	}
	if c.Database.ConnMaxLifetimeMin <= 0 {
		c.Database.ConnMaxLifetimeMin = 60
	}
	if c.Auth.JWTExpireHours <= 0 {
		c.Auth.JWTExpireHours = 24
	}
	if c.File.StorageDir == "" {
		c.File.StorageDir = "./storage/uploads"
	}
	if c.File.PublicPrefix == "" {
		c.File.PublicPrefix = "/uploads"
	}
}
