package api

import (
	"exam-theory/internal/auth"
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

// UserRegisterHandler 管理端自助注册审批 HTTP 处理器。
type UserRegisterHandler struct {
	registerService *service.UserRegisterService // 注册审批业务服务
}

// NewUserRegisterHandler 创建注册审批处理器实例。
func NewUserRegisterHandler(registerService *service.UserRegisterService) *UserRegisterHandler {
	return &UserRegisterHandler{registerService: registerService}
}

// List 查询自助注册审批列表（默认查待审核，audit_status=-1 查全部）。
func (h *UserRegisterHandler) List(c *gin.Context) {
	var req service.ListRegisterInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.registerService.List(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// Approve 审核通过注册申请并创建正式人员账号。
func (h *UserRegisterHandler) Approve(c *gin.Context) {
	operator, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req service.ApproveRegisterInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.registerService.Approve(c.Request.Context(), *operator, req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// Reject 审核驳回注册申请（必须填写驳回原因，申请人可修改后重新提交）。
func (h *UserRegisterHandler) Reject(c *gin.Context) {
	operator, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req service.RejectRegisterInput
	if !DecodeJSON(c, &req) {
		return
	}
	if err := h.registerService.Reject(c.Request.Context(), *operator, req); err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, gin.H{"rejected": true})
}
