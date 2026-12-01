package config

import (
	"fmt"
	"strings"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

const (
	ModeStandalone = "standalone"
	ModeComponent  = "component"
)

type Config struct {
	Mode     string         `mapstructure:"mode"`
	Server   ServerConfig   `mapstructure:"server"`
	Database DatabaseConfig `mapstructure:"database"`
	Auth     AuthConfig     `mapstructure:"auth"`
	File     FileConfig     `mapstructure:"file"`
	Log      LogConfig      `mapstructure:"log"`
}

type ServerConfig struct {
	Port            int    `mapstructure:"port"`
	GinMode         string `mapstructure:"gin_mode"`
	ReadTimeoutSec  int    `mapstructure:"read_timeout_sec"`
	WriteTimeoutSec int    `mapstructure:"write_timeout_sec"`
}

type DatabaseConfig struct {
	Driver             string `mapstructure:"driver"` // postgres | opengauss | mysql
	Host               string `mapstructure:"host"`
	Port               int    `mapstructure:"port"`
	User               string `mapstructure:"user"`
	Password           string `mapstructure:"password"`
	DBName             string `mapstructure:"dbname"`
	SSLMode            string `mapstructure:"sslmode"`
	TimeZone           string `mapstructure:"timezone"`
	MaxOpenConns       int    `mapstructure:"max_open_conns"`
	MaxIdleConns       int    `mapstructure:"max_idle_conns"`
	ConnMaxLifetimeMin int    `mapstructure:"conn_max_lifetime_min"`
	LogLevel           string `mapstructure:"log_level"`
}

type AuthConfig struct {
	JWTSecret         string `mapstructure:"jwt_secret"`
	JWTExpireHours    int    `mapstructure:"jwt_expire_hours"`
	InitAdminAccount  string `mapstructure:"init_admin_account"`
	InitAdminPassword string `mapstructure:"init_admin_password"`
	InitAdminName     string `mapstructure:"init_admin_name"`
}

type FileConfig struct {
	StorageDir   string `mapstructure:"storage_dir"`
	PublicPrefix string `mapstructure:"public_prefix"`
}

type LogConfig struct {
	Level       string `mapstructure:"level"`
	Development bool   `mapstructure:"development"`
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
