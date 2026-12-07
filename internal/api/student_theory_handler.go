package api

import (
	"exam-theory/internal/auth"
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

// StudentTheoryHandler 学员端扫码直考、考试列表、开考、答题与交卷 HTTP 处理器。
type StudentTheoryHandler struct {
	attemptService *service.TheoryAttemptService // 正式考试答卷业务服务
}

// NewStudentTheoryHandler 创建学员端理论考试处理器实例。
func NewStudentTheoryHandler(attemptService *service.TheoryAttemptService) *StudentTheoryHandler {
	return &StudentTheoryHandler{attemptService: attemptService}
}

// studentResolveRequest 扫码直考入口解析请求入参。
type studentResolveRequest struct {
	EntryCode string `json:"entry_code"` // 考核扫码入口短码（12 位）
}

// studentStartRequest 学员开考请求入参。
type studentStartRequest struct {
	ExamID string `json:"exam_id"` // 考核场次主键 UUID
}

// studentAttemptIDRequest 仅包含答卷 ID 的通用请求入参。
type studentAttemptIDRequest struct {
	AttemptID string `json:"attempt_id"` // 答卷主键 UUID
}

// Meta 返回学员端理论考核固定字典（题型、评定制、组卷模式、答卷状态、交卷方式、准入模式）。
func (h *StudentTheoryHandler) Meta(c *gin.Context) {
	OK(c, service.GetTheoryMeta())
}

// ExamResolve 扫码直考入口解析（校验场次状态/时间窗/名单归属，返回待开考/进行中/已交卷状态）。
func (h *StudentTheoryHandler) ExamResolve(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req studentResolveRequest
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.attemptService.ResolveExam(c.Request.Context(), *principal, req.EntryCode)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// List 返回当前登录学员可参加的考核列表及每场当前答卷状态。
func (h *StudentTheoryHandler) List(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	list, err := h.attemptService.ListStudentExams(c.Request.Context(), *principal)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, list)
}

// Start 学员开考（幂等返回进行中答卷，或从冻结试卷快照抽题建卷）。
func (h *StudentTheoryHandler) Start(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req studentStartRequest
	if !DecodeJSON(c, &req) {
		return
	}
	detail, err := h.attemptService.StartAttempt(c.Request.Context(), *principal, req.ExamID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, detail)
}

// Info 查询学员端答卷详情、剩余秒数与已作答内容（进行中绝不返回标准答案与解析）。
func (h *StudentTheoryHandler) Info(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req studentAttemptIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	detail, err := h.attemptService.GetAttemptInfo(c.Request.Context(), *principal, req.AttemptID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, detail)
}

// Answer 单题保存作答（断网重连可恢复）。
func (h *StudentTheoryHandler) Answer(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req service.SaveAnswerInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.attemptService.SaveAnswer(c.Request.Context(), *principal, req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// Submit 学员主动交卷并实时判分结算。
func (h *StudentTheoryHandler) Submit(c *gin.Context) {
	principal, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req studentAttemptIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	detail, err := h.attemptService.SubmitAttempt(c.Request.Context(), *principal, req.AttemptID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, detail)
}
