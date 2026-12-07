package api

import (
	"net/http"
	"time"

	"exam-theory/internal/auth"
	"exam-theory/internal/config"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"
	"exam-theory/internal/service"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// RouterDeps 汇总路由层所需依赖，方便未来以 Go 包方式嵌入宿主项目时直接复用。
type RouterDeps struct {
	Config              *config.Config               // 全局配置
	Authenticator       port.Authenticator           // 认证器端口（独立模式/组件模式可替换）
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

	// 轻量级接口联调原型页（零构建单文件静态页；release 模式默认关闭，可通过 server.enable_debug_page 显式控制）
	if deps.Config.Server.DebugPageEnabled() {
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
		authed.POST("/upload_file", fileHandler.Upload)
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
