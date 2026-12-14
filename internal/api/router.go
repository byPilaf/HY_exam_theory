package api

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"exam-theory/internal/auth"
	"exam-theory/internal/config"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"
	"exam-theory/internal/service"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// RouterDeps 汇总路由层所需依赖，方便未来以 Go 包方式嵌入宿主项目时直接复用。
type RouterDeps struct {
	Config                *config.Config               // 全局配置
	Logger                *zap.Logger                  // 结构化日志器（可选，为空时降级为空日志）
	Authenticator         port.Authenticator           // 认证器端口（独立模式/组件模式可替换）
	LocalJWT            *auth.LocalJWTAuth           // 独立模式本地 JWT 签发器
	Users               *repo.UserRepo               // 人员数据访问层
	UserService         *service.UserService         // 人员业务服务
	UserRegisterService *service.UserRegisterService // 自助注册与审批业务服务
	DeptService         *service.DeptService         // 部门树管理业务服务
	FileService         *service.FileService         // 文件上传业务服务
	TheoryBankService    *service.TheoryBankService    // 题库/知识点/试题与导入业务服务
	TheoryPaperService   *service.TheoryPaperService   // 理论试卷模板与预览业务服务
	TheoryExamService     *service.TheoryExamService     // 简化版考核场次、二维码与考生名单业务服务
	TheoryAttemptService  *service.TheoryAttemptService  // 正式考试答卷、扫码直考、监考收卷与成绩记录业务服务
	TheoryPracticeService *service.TheoryPracticeService // 学员端理论练习（题库刷题 + 模拟练习）业务服务
}

// NewEngine 构建并初始化完整的 Gin HTTP 引擎（含结构化日志、Recovery、CORS、静态目录与业务路由）。
func NewEngine(deps RouterDeps) *gin.Engine {
	gin.SetMode(deps.Config.Server.GinMode)
	log := deps.Logger
	if log == nil {
		log = zap.NewNop()
	}
	hideErrorDetail := deps.Config.Server.IsReleaseMode()

	r := gin.New()
	r.MaxMultipartMemory = 8 << 20
	r.Use(requestContextAndLoggerMiddleware(log, hideErrorDetail))
	r.Use(jsonRecoveryMiddleware(log, hideErrorDetail))
	r.Use(cors.New(cors.Config{
		AllowAllOrigins:  true,
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization", "token"},
		ExposeHeaders:    []string{"Content-Length", "Content-Disposition", auth.HeaderNewToken, auth.HeaderNewTokenExpiresAt},
		AllowCredentials: false,
		MaxAge:           12 * time.Hour,
	}))

	// 静态上传目录（题图等）：附加安全响应头防止浏览器 MIME 嗅探或同源脚本执行。
	publicPrefix := strings.TrimRight(deps.Config.File.PublicPrefix, "/")
	if publicPrefix == "" {
		publicPrefix = "/uploads"
	}
	uploadsGroup := r.Group(publicPrefix, staticUploadSecurityHeaders())
	uploadsGroup.StaticFS("", gin.Dir(deps.Config.File.StorageDir, false))

	// 轻量级接口联调原型页（零构建单文件静态页；仅 --conf=dev 环境开放）
	if deps.Config.DebugPageEnabled() {
		r.StaticFile("/debug", "static/debug/index.html")
		r.GET("/debug/", func(c *gin.Context) {
			c.Redirect(http.StatusMovedPermanently, "/debug")
		})
	}

	// 健康检查
	r.GET("/health", func(c *gin.Context) {
		OK(c, gin.H{"status": "ok", "mode": deps.Config.Mode})
	})

	RegisterRoutes(r.Group("/api"), deps)
	registerWebStaticRoutes(r, deps.Config.Server.WebDir, deps.Config.Server.WebPrefix, publicPrefix)
	return r
}

// RegisterRoutes 挂载全部业务路由到指定 RouterGroup。
func RegisterRoutes(root *gin.RouterGroup, deps RouterDeps) {
	authHandler := NewAuthHandler(deps.Users, deps.LocalJWT, deps.UserService, deps.UserRegisterService)
	userHandler := NewUserHandler(deps.UserService)
	registerHandler := NewUserRegisterHandler(deps.UserRegisterService)
	deptHandler := NewDeptHandler(deps.DeptService)
	fileHandler := NewFileHandler(deps.FileService)
	theoryBankHandler := NewTheoryBankHandler(deps.TheoryBankService)
	theoryPaperHandler := NewTheoryPaperHandler(deps.TheoryPaperService)
	theoryExamHandler := NewTheoryExamHandler(deps.TheoryExamService)
	theoryRecordHandler := NewTheoryRecordHandler(deps.TheoryAttemptService)
	studentTheoryHandler := NewStudentTheoryHandler(deps.TheoryAttemptService)
	studentPracticeHandler := NewStudentPracticeHandler(deps.TheoryPracticeService)

	// 公开认证接口（独立模式登录、自助注册与注册页部门树）
	if deps.Config.Mode == config.ModeStandalone && deps.LocalJWT != nil {
		root.POST("/auth/login", authHandler.Login)
		if deps.UserRegisterService != nil {
			root.POST("/auth/register", authHandler.Register)
		}
		if deps.DeptService != nil {
			root.POST("/auth/dept/tree", deptHandler.Tree)
		}
	}

	authed := root.Group("", AuthMiddleware(deps.Authenticator))
	authed.GET("/auth/me", authHandler.Me)
	if deps.Config.Mode == config.ModeStandalone && deps.UserService != nil {
		authed.POST("/auth/password", authHandler.ChangePassword)
	}
	if deps.FileService != nil {
		authed.POST("/upload_file", RequireRoles(port.RoleAdmin, port.RoleManager), fileHandler.Upload)
	}

	// 管理端路由分组（管理员 / 考务教员）
	admin := authed.Group("/admin", RequireRoles(port.RoleAdmin, port.RoleManager))
	if deps.DeptService != nil {
		adminDept := admin.Group("/dept")
		adminDept.POST("/tree", deptHandler.Tree)
		adminDept.POST("/add", deptHandler.Add)
		adminDept.POST("/edit", deptHandler.Edit)
		adminDept.POST("/del", deptHandler.Del)
	}
	if deps.UserService != nil {
		adminUser := admin.Group("/user")
		adminUser.POST("/add", userHandler.Add)
		adminUser.POST("/edit", userHandler.Edit)
		adminUser.POST("/del", userHandler.Del)
		adminUser.POST("/list", userHandler.List)
		adminUser.POST("/info", userHandler.Info)
		adminUser.POST("/status", userHandler.Status)
		adminUser.POST("/reset_password", userHandler.ResetPassword)
		adminUser.POST("/import", userHandler.Import)
		adminUser.GET("/import/template", userHandler.ImportTemplate)
		if deps.UserRegisterService != nil {
			adminRegister := adminUser.Group("/register")
			adminRegister.POST("/list", registerHandler.List)
			adminRegister.POST("/approve", registerHandler.Approve)
			adminRegister.POST("/reject", registerHandler.Reject)
		}
	}
	if deps.TheoryBankService != nil || deps.TheoryPaperService != nil || deps.TheoryExamService != nil || deps.TheoryAttemptService != nil {
		adminTheory := admin.Group("/theory")
		if deps.TheoryBankService != nil {
			adminTheory.POST("/meta", theoryBankHandler.Meta)

			adminBank := adminTheory.Group("/bank")
			adminBank.POST("/add", theoryBankHandler.BankAdd)
			adminBank.POST("/edit", theoryBankHandler.BankEdit)
			adminBank.POST("/del", theoryBankHandler.BankDel)
			adminBank.POST("/list", theoryBankHandler.BankList)
			adminBank.POST("/info", theoryBankHandler.BankInfo)
			adminBank.POST("/import", theoryBankHandler.BankImport)
			adminBank.GET("/import/template", theoryBankHandler.BankImportTemplate)

			adminKnowledge := adminTheory.Group("/knowledge")
			adminKnowledge.POST("/add", theoryBankHandler.KnowledgeAdd)
			adminKnowledge.POST("/edit", theoryBankHandler.KnowledgeEdit)
			adminKnowledge.POST("/del", theoryBankHandler.KnowledgeDel)
			adminKnowledge.POST("/list", theoryBankHandler.KnowledgeList)

			adminQuestion := adminTheory.Group("/question")
			adminQuestion.POST("/add", theoryBankHandler.QuestionAdd)
			adminQuestion.POST("/edit", theoryBankHandler.QuestionEdit)
			adminQuestion.POST("/del", theoryBankHandler.QuestionDel)
			adminQuestion.POST("/list", theoryBankHandler.QuestionList)
			adminQuestion.POST("/info", theoryBankHandler.QuestionInfo)
		}
		if deps.TheoryPaperService != nil {
			adminPaper := adminTheory.Group("/paper")
			adminPaper.POST("/add", theoryPaperHandler.PaperAdd)
			adminPaper.POST("/edit", theoryPaperHandler.PaperEdit)
			adminPaper.POST("/del", theoryPaperHandler.PaperDel)
			adminPaper.POST("/list", theoryPaperHandler.PaperList)
			adminPaper.POST("/info", theoryPaperHandler.PaperInfo)
			adminPaper.POST("/preview", theoryPaperHandler.PaperPreview)
		}
		if deps.TheoryExamService != nil {
			adminExam := adminTheory.Group("/exam")
			adminExam.POST("/add", theoryExamHandler.ExamAdd)
			adminExam.POST("/edit", theoryExamHandler.ExamEdit)
			adminExam.POST("/del", theoryExamHandler.ExamDel)
			adminExam.POST("/list", theoryExamHandler.ExamList)
			adminExam.POST("/info", theoryExamHandler.ExamInfo)
			adminExam.POST("/open", theoryExamHandler.ExamOpen)
			adminExam.POST("/qrcode", theoryExamHandler.ExamQRCode)
			adminExam.GET("/qrcode/image", theoryExamHandler.ExamQRCodeImage)
			adminExam.POST("/refresh_code", theoryExamHandler.ExamRefreshCode)

			adminParticipant := adminExam.Group("/participant")
			adminParticipant.POST("/add", theoryExamHandler.ParticipantAdd)
			adminParticipant.POST("/del", theoryExamHandler.ParticipantDel)
			adminParticipant.POST("/list", theoryExamHandler.ParticipantList)
			adminParticipant.POST("/import", theoryExamHandler.ParticipantImport)
			adminParticipant.GET("/import/template", theoryExamHandler.ParticipantImportTemplate)
		}
		if deps.TheoryAttemptService != nil {
			adminTheory.POST("/exam/collect", theoryRecordHandler.ExamCollect)

			adminRecord := adminTheory.Group("/record")
			adminRecord.POST("/list", theoryRecordHandler.RecordList)
			adminRecord.POST("/info", theoryRecordHandler.RecordInfo)
			adminRecord.POST("/void", theoryRecordHandler.RecordVoid)
			adminRecord.POST("/export", theoryRecordHandler.RecordExport)
			adminRecord.GET("/export", theoryRecordHandler.RecordExport)
		}
	}

	// 学员端路由分组（任意已登录用户）：扫码直考、考试列表、开考/答题/交卷与理论练习
	student := authed.Group("/student")
	if deps.TheoryAttemptService != nil || deps.TheoryPracticeService != nil {
		studentTheory := student.Group("/theory")
		if deps.TheoryAttemptService != nil {
			studentTheory.POST("/meta", studentTheoryHandler.Meta)
			studentTheory.POST("/exam/resolve", studentTheoryHandler.ExamResolve)
			studentTheory.POST("/list", studentTheoryHandler.List)
			studentTheory.POST("/start", studentTheoryHandler.Start)
			studentTheory.POST("/info", studentTheoryHandler.Info)
			studentTheory.POST("/answer", studentTheoryHandler.Answer)
			studentTheory.POST("/submit", studentTheoryHandler.Submit)
		}
		if deps.TheoryPracticeService != nil {
			studentPractice := studentTheory.Group("/practice")
			studentPractice.POST("/options", studentPracticeHandler.Options)
			studentPractice.POST("/knowledge", studentPracticeHandler.Knowledge)
			studentPractice.POST("/bank/start", studentPracticeHandler.BankStart)
			studentPractice.POST("/mock/start", studentPracticeHandler.MockStart)
			studentPractice.POST("/info", studentPracticeHandler.Info)
			studentPractice.POST("/answer", studentPracticeHandler.Answer)
			studentPractice.POST("/finish", studentPracticeHandler.Finish)
			studentPractice.POST("/list", studentPracticeHandler.List)
		}
	}
}

// requestContextAndLoggerMiddleware 注入请求日志器与错误脱敏标记，并记录结构化访问日志。
func requestContextAndLoggerMiddleware(log *zap.Logger, hideErrorDetail bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Set(ctxLoggerKey, log)
		c.Set(ctxHideErrorDetailKey, hideErrorDetail)
		c.Next()

		latency := time.Since(start)
		log.Info("http_request",
			zap.String("method", c.Request.Method),
			zap.String("path", c.Request.URL.Path),
			zap.Int("status", c.Writer.Status()),
			zap.Duration("latency", latency),
			zap.String("client_ip", c.ClientIP()),
		)
	}
}

// jsonRecoveryMiddleware 捕获未处理 panic，写入 Zap 错误堆栈并返回统一 JSON 错误信封。
func jsonRecoveryMiddleware(log *zap.Logger, hideErrorDetail bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Error("http_panic_recovered",
					zap.String("method", c.Request.Method),
					zap.String("path", c.Request.URL.Path),
					zap.Any("panic", rec),
					zap.ByteString("stack", debug.Stack()),
				)
				errText := ""
				if !hideErrorDetail {
					errText = fmt.Sprint(rec)
				}
				c.AbortWithStatusJSON(http.StatusInternalServerError, Envelope{
					Code:    CodeFail,
					Message: "服务器内部异常",
					Error:   errText,
					Data:    nil,
				})
			}
		}()
		c.Next()
	}
}

// staticUploadSecurityHeaders 为静态上传资源附加防嗅探与隔离沙箱响应头，杜绝同源 XSS 风险。
func staticUploadSecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
		c.Next()
	}
}

// normalizeWebPrefix 规范化前端挂载前缀：空串或 "/" 返回 "/"，其余返回 "/xxx" 形式（无末尾斜杠）。
func normalizeWebPrefix(webPrefix string) string {
	cleaned := strings.TrimSpace(webPrefix)
	if cleaned == "" || cleaned == "/" {
		return "/"
	}
	cleaned = path.Clean("/" + cleaned)
	cleaned = strings.TrimRight(cleaned, "/")
	if cleaned == "" {
		return "/"
	}
	return cleaned
}

// registerWebStaticRoutes 将前端构建产物目录挂载到指定前缀（默认 /exam，也支持 /），支持静态文件直出与 SPA History 路由回退。
// 当挂载在子前缀（如 /exam）时，访问 / 或 /exam 会自动重定向到 /exam/（保留查询参数）。
// 保留 /api、静态上传前缀与 /debug 等后端路径不回退到 index.html，避免接口 404 误返回 HTML 或绕过 /debug 开关。
func registerWebStaticRoutes(r *gin.Engine, webDir string, webPrefix string, uploadPrefix string) {
	webDir = strings.TrimSpace(webDir)
	prefix := normalizeWebPrefix(webPrefix)
	uploadPrefix = strings.TrimRight(strings.TrimSpace(uploadPrefix), "/")
	if uploadPrefix == "" {
		uploadPrefix = "/uploads"
	}

	var absRoot string
	if webDir != "" {
		if abs, err := filepath.Abs(webDir); err == nil {
			absRoot = abs
		}
	}

	r.NoRoute(func(c *gin.Context) {
		rawPath := c.Request.URL.Path
		reqPath := path.Clean("/" + rawPath)

		// 后端 API 路由未命中时统一返回 JSON 404，绝不回退到前端 HTML。
		if hasPathPrefix(reqPath, "/api") {
			c.JSON(http.StatusNotFound, Envelope{
				Code:    CodeFail,
				Message: "接口不存在",
			})
			return
		}

		// 未配置前端目录、非 GET/HEAD 请求，或命中上传/调试保留前缀时直接返回 404。
		if absRoot == "" ||
			(c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead) ||
			hasPathPrefix(reqPath, uploadPrefix) ||
			hasPathPrefix(reqPath, "/debug") {
			c.Status(http.StatusNotFound)
			return
		}

		var relPath string
		if prefix == "/" {
			relPath = strings.TrimPrefix(reqPath, "/")
		} else {
			// 子前缀模式下：访问 / 或 /exam（无尾斜杠）重定向到 /exam/ 并保留查询参数。
			if rawPath == "" || rawPath == "/" || rawPath == prefix {
				target := prefix + "/"
				if c.Request.URL.RawQuery != "" {
					target += "?" + c.Request.URL.RawQuery
				}
				c.Redirect(http.StatusFound, target)
				return
			}
			if !hasPathPrefix(reqPath, prefix) {
				c.Status(http.StatusNotFound)
				return
			}
			relPath = strings.TrimPrefix(strings.TrimPrefix(reqPath, prefix), "/")
		}

		if relPath != "" {
			if target, ok := safeJoinUnderRoot(absRoot, relPath); ok {
				if info, err := os.Stat(target); err == nil && !info.IsDir() {
					if strings.EqualFold(filepath.Base(target), "index.html") {
						c.Header("Cache-Control", "no-cache")
					}
					http.ServeFile(c.Writer, c.Request, target)
					return
				}
			}

			// 带有非 HTML 扩展名的资源文件缺失时直接返回 404，避免 JS/CSS/图片缺失误返回 index.html。
			ext := strings.ToLower(path.Ext(reqPath))
			if ext != "" && ext != ".html" && ext != ".htm" {
				c.Status(http.StatusNotFound)
				return
			}
		}

		// SPA History 路由回退到 index.html（如 /exam/、/exam/join?entry_code=...）。
		indexPath := filepath.Join(absRoot, "index.html")
		if info, err := os.Stat(indexPath); err != nil || info.IsDir() {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "no-cache")
		http.ServeFile(c.Writer, c.Request, indexPath)
	})
}

// hasPathPrefix 判断已清洗的 URL 路径是否等于指定前缀或位于其子路径下。
func hasPathPrefix(cleanedPath, prefix string) bool {
	if prefix == "" || prefix == "/" {
		return false
	}
	return cleanedPath == prefix || strings.HasPrefix(cleanedPath, prefix+"/")
}

// safeJoinUnderRoot 将相对 URL 路径安全拼接到根目录内，拦截任何目录穿越尝试。
func safeJoinUnderRoot(absRoot, relPath string) (string, bool) {
	target := filepath.Join(absRoot, filepath.FromSlash(relPath))
	rel, err := filepath.Rel(absRoot, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return target, true
}
