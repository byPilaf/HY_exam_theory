package api

import (
	"time"

	"exam-theory/internal/auth"
	"exam-theory/internal/config"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// RouterDeps 汇总路由层所需依赖，方便未来以 Go 包方式嵌入宿主项目时直接复用。
type RouterDeps struct {
	Config        *config.Config     // 全局配置
	Authenticator port.Authenticator // 认证器端口（独立模式/组件模式可替换）
	LocalJWT      *auth.LocalJWTAuth // 独立模式本地 JWT 签发器
	Users         *repo.UserRepo     // 人员数据访问层
}

// NewEngine 构建并初始化完整的 Gin HTTP 引擎（含 Recovery、CORS、静态目录与业务路由）。
func NewEngine(deps RouterDeps) *gin.Engine {
	gin.SetMode(deps.Config.Server.GinMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(cors.New(cors.Config{
		AllowAllOrigins:  true,
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization", "token"},
		ExposeHeaders:    []string{"Content-Length", "Content-Disposition"},
		AllowCredentials: false,
		MaxAge:           12 * time.Hour,
	}))

	// 静态上传目录（题图等）
	r.Static(deps.Config.File.PublicPrefix, deps.Config.File.StorageDir)

	// 健康检查
	r.GET("/health", func(c *gin.Context) {
		OK(c, gin.H{"status": "ok", "mode": deps.Config.Mode})
	})

	RegisterRoutes(r.Group("/api"), deps)
	return r
}

// RegisterRoutes 挂载全部业务路由到指定 RouterGroup。
func RegisterRoutes(root *gin.RouterGroup, deps RouterDeps) {
	authHandler := NewAuthHandler(deps.Users, deps.LocalJWT)

	// 公开认证接口（独立模式登录）
	if deps.Config.Mode == config.ModeStandalone && deps.LocalJWT != nil {
		root.POST("/auth/login", authHandler.Login)
	}

	authed := root.Group("", AuthMiddleware(deps.Authenticator))
	authed.GET("/auth/me", authHandler.Me)

	// 管理端路由分组（管理员 / 考务教员）：后续在此挂载题库、试卷、考核场次与二维码、答卷记录、人员管理
	_ = authed.Group("/admin", RequireRoles(port.RoleAdmin, port.RoleManager))

	// 学员端路由分组（任意已登录用户）：后续在此挂载扫码直考 resolve、开考/答题/交卷、理论练习
	_ = authed.Group("/student")
}
