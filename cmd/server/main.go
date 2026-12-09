package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"exam-theory/internal/api"
	"exam-theory/internal/auth"
	"exam-theory/internal/config"
	"exam-theory/internal/db"
	"exam-theory/internal/logger"
	"exam-theory/internal/model"
	"exam-theory/internal/port"
	"exam-theory/internal/repo"
	"exam-theory/internal/service"
	"exam-theory/internal/sink"
	"exam-theory/internal/storage"

	"go.uber.org/zap"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载配置失败: %v\n", err)
		os.Exit(1)
	}

	log, err := logger.New(cfg.Log)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化日志失败: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = log.Sync() }()

	if cfg.Auth.IsEmptyJWTSecret() {
		log.Fatal("jwt_secret 未配置，请通过配置文件或环境变量 EXAM_THEORY_AUTH_JWT_SECRET 设置强密钥")
	}
	if cfg.Server.IsReleaseMode() && cfg.Auth.IsWeakJWTSecret() {
		log.Fatal("生产模式禁止使用默认或过短（<32 字节）的 jwt_secret，请更换强密钥后重启")
	}
	if cfg.Auth.IsWeakJWTSecret() {
		log.Warn("检测到默认或较短（<32 字节）的 jwt_secret，上线前请务必更换强密钥")
	}

	gormDB, err := db.Open(cfg.Database)
	if err != nil {
		log.Fatal("连接数据库失败", zap.Error(err))
	}
	if err := db.InitSchema(gormDB); err != nil {
		log.Fatal("初始化数据表失败", zap.Error(err))
	}
	if err := db.InitSchemaComments(gormDB); err != nil {
		log.Warn("同步数据表与字段注释失败（不影响启动）", zap.Error(err))
	}

	// 依赖装配
	txManager := db.NewTxManager(gormDB)
	deptRepo := repo.NewDeptRepo(gormDB)
	userRepo := repo.NewUserRepo(gormDB)
	userRegisterRepo := repo.NewUserRegisterRepo(gormDB)
	fileRepo := repo.NewFileRepo(gormDB)
	bankRepo := repo.NewBankRepo(gormDB)
	knowledgeRepo := repo.NewKnowledgeRepo(gormDB)
	questionRepo := repo.NewQuestionRepo(gormDB)
	paperRepo := repo.NewPaperRepo(gormDB)
	examRepo := repo.NewExamRepo(gormDB)
	examParticipantRepo := repo.NewExamParticipantRepo(gormDB)
	attemptRepo := repo.NewAttemptRepo(gormDB)
	practiceRepo := repo.NewPracticeRepo(gormDB)
	localJWT := auth.NewLocalJWTAuth(cfg.Auth.JWTSecret, cfg.Auth.JWTExpireHours)
	localJWT.SetRenewPolicy(
		time.Duration(cfg.Auth.JWTRenewWindowHours)*time.Hour,
		time.Duration(cfg.Auth.JWTMaxSessionHours)*time.Hour,
	)
	localJWT.SetValidator(func(ctx context.Context, p port.Principal, tokenVersion int) (*port.Principal, error) {
		user, err := userRepo.GetByID(ctx, p.UserID)
		if err != nil {
			return nil, auth.ErrInvalidToken
		}
		if user.Status != model.UserStatusActive || user.TokenVersion != tokenVersion {
			return nil, auth.ErrInvalidToken
		}
		return &port.Principal{
			UserID:     user.UserID,
			ExternalID: user.ExternalID,
			IdentityNo: user.IdentityNo,
			Name:       user.Name,
			DeptName:   user.DeptName,
			Roles:      []string{user.Role},
		}, nil
	})

	var authenticator port.Authenticator = localJWT
	var resultSink port.ResultSink = sink.NewNoopResultSink()
	var fileStore port.FileStore = storage.NewLocalFileStore(cfg.File.StorageDir, cfg.File.PublicPrefix)

	deptService := service.NewDeptService(txManager, deptRepo, userRepo)
	userService := service.NewUserService(txManager, userRepo, deptRepo)
	userRegisterService := service.NewUserRegisterService(txManager, userRepo, userRegisterRepo, deptRepo)
	fileService := service.NewFileService(fileRepo, fileStore)
	theoryBankService := service.NewTheoryBankService(txManager, bankRepo, knowledgeRepo, questionRepo, fileRepo, fileService)
	theoryPaperService := service.NewTheoryPaperService(txManager, paperRepo, bankRepo, knowledgeRepo, questionRepo, fileRepo)
	theoryExamService := service.NewTheoryExamService(
		txManager,
		examRepo,
		examParticipantRepo,
		paperRepo,
		bankRepo,
		knowledgeRepo,
		questionRepo,
		fileRepo,
		userRepo,
		theoryPaperService,
		cfg.Server.PublicBaseURL,
	)
	theoryAttemptService := service.NewTheoryAttemptService(
		txManager,
		examRepo,
		examParticipantRepo,
		attemptRepo,
		resultSink,
	)
	theoryPracticeService := service.NewTheoryPracticeService(
		txManager,
		practiceRepo,
		bankRepo,
		knowledgeRepo,
		questionRepo,
		paperRepo,
		fileRepo,
		theoryPaperService,
	)

	if cfg.Mode == config.ModeStandalone {
		created, err := userRepo.EnsureInitAdmin(
			context.Background(),
			cfg.Auth.InitAdminAccount,
			cfg.Auth.InitAdminPassword,
			cfg.Auth.InitAdminName,
		)
		if err != nil {
			log.Fatal("初始化默认管理员失败", zap.Error(err))
		}
		if created {
			log.Info("已创建默认管理员账号", zap.String("account", cfg.Auth.InitAdminAccount))
		}
	}

	engine := api.NewEngine(api.RouterDeps{
		Config:                cfg,
		Logger:                log,
		Authenticator:         authenticator,
		LocalJWT:              localJWT,
		Users:                 userRepo,
		UserService:           userService,
		UserRegisterService:   userRegisterService,
		DeptService:           deptService,
		FileService:           fileService,
		TheoryBankService:     theoryBankService,
		TheoryPaperService:    theoryPaperService,
		TheoryExamService:     theoryExamService,
		TheoryAttemptService:  theoryAttemptService,
		TheoryPracticeService: theoryPracticeService,
	})

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	var bgWG sync.WaitGroup
	bgWG.Add(3)
	go func() {
		defer bgWG.Done()
		theoryExamService.StartAutoOpenLoop(
			bgCtx,
			10*time.Second,
			func(err error) { log.Warn("自动开放到期考核扫描失败", zap.Error(err)) },
			func(n int64) { log.Info("已自动开放到达开始时间的考核", zap.Int64("count", n)) },
		)
	}()
	go func() {
		defer bgWG.Done()
		theoryAttemptService.StartTimeoutSubmitLoop(
			bgCtx,
			10*time.Second,
			func(err error) { log.Warn("超时自动交卷扫描失败", zap.Error(err)) },
			func(n int) { log.Info("已自动交卷超时答卷", zap.Int("count", n)) },
		)
	}()
	go func() {
		defer bgWG.Done()
		theoryPracticeService.StartTimeoutFinishLoop(
			bgCtx,
			10*time.Second,
			func(err error) { log.Warn("模拟练习超时自动结算扫描失败", zap.Error(err)) },
			func(n int) { log.Info("已自动结算超时模拟练习", zap.Int("count", n)) },
		)
	}()

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Duration(cfg.Server.ReadTimeoutSec) * time.Second,
		WriteTimeout:      time.Duration(cfg.Server.WriteTimeoutSec) * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Info("exam-theory 服务已启动",
			zap.String("mode", cfg.Mode),
			zap.Int("port", cfg.Server.Port),
			zap.String("db_driver", cfg.Database.Driver),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal("HTTP 服务异常退出", zap.Error(err))
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Error("HTTP 服务关闭超时", zap.Error(err))
	}

	bgCancel()
	bgDone := make(chan struct{})
	go func() {
		bgWG.Wait()
		close(bgDone)
	}()
	select {
	case <-bgDone:
	case <-time.After(10 * time.Second):
		log.Warn("等待后台扫描协程退出超时")
	}

	if sqlDB, err := gormDB.DB(); err == nil {
		if err := sqlDB.Close(); err != nil {
			log.Warn("关闭数据库连接池失败", zap.Error(err))
		}
	}
	log.Info("exam-theory 服务已安全退出")
}
