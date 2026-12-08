package api

import (
	"exam-theory/internal/auth"
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

// StudentPracticeHandler 学员端理论练习（题库刷题 + 模拟练习）HTTP 处理器。
type StudentPracticeHandler struct {
	practiceService *service.TheoryPracticeService // 理论练习业务服务
}

// NewStudentPracticeHandler 创建学员端理论练习处理器实例。
func NewStudentPracticeHandler(practiceService *service.TheoryPracticeService) *StudentPracticeHandler {
	return &StudentPracticeHandler{practiceService: practiceService}
}

// practiceBankIDRequest 仅包含题库 ID 的练习请求入参。
type practiceBankIDRequest struct {
	BankID string `json:"bank_id"` // 题库主键 UUID
}

// practiceIDRequest 仅包含练习 ID 的请求入参。
type practiceIDRequest struct {
	PracticeID string `json:"practice_id"` // 练习主键 UUID
}

// Options 返回练习页可选题库列表、模拟试卷列表与固定字典。
func (h *StudentPracticeHandler) Options(c *gin.Context) {
	res, err := h.practiceService.GetOptions(c.Request.Context())
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// Knowledge 返回指定题库的知识点列表与各知识点题量（含未分类项）。
func (h *StudentPracticeHandler) Knowledge(c *gin.Context) {
	var req practiceBankIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	list, err := h.practiceService.ListKnowledge(c.Request.Context(), req.BankID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, list)
}

// BankStart 按题型、知识点与题量发起一场随机题库练习（同条件进行中默认复用，restart=true 时强制重开）。
func (h *StudentPracticeHandler) BankStart(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req service.StartBankPracticeInput
	if !DecodeJSON(c, &req) {
		return
	}
	detail, err := h.practiceService.StartBankPractice(c.Request.Context(), *principal, req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, detail)
}

// MockStart 按试卷模板当前定义抽题发起一场模拟练习。
func (h *StudentPracticeHandler) MockStart(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req service.StartMockPracticeInput
	if !DecodeJSON(c, &req) {
		return
	}
	detail, err := h.practiceService.StartMockPractice(c.Request.Context(), *principal, req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, detail)
}

// Info 查询练习详情、剩余秒数、进度与题目列表（未揭晓题目不返回答案与解析）。
func (h *StudentPracticeHandler) Info(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req practiceIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	detail, err := h.practiceService.GetPracticeInfo(c.Request.Context(), *principal, req.PracticeID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, detail)
}

// Answer 提交单题作答（题库练习即时判分并返回解析；模拟练习保存作答进度）。
func (h *StudentPracticeHandler) Answer(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req service.PracticeAnswerInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.practiceService.SavePracticeAnswer(c.Request.Context(), *principal, req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// Finish 结束练习并结算成绩（重复调用幂等，结束后返回完整解析与成绩）。
func (h *StudentPracticeHandler) Finish(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req practiceIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	detail, err := h.practiceService.FinishPractice(c.Request.Context(), *principal, req.PracticeID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, detail)
}

// List 分页查询当前登录学员的理论练习历史记录。
func (h *StudentPracticeHandler) List(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req service.PracticeListInput
	if !DecodeJSON(c, &req) {
		return
	}
	pageRes, err := h.practiceService.ListPractices(c.Request.Context(), *principal, req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, pageRes)
}
