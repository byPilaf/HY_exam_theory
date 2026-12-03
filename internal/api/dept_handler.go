package api

import (
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

// DeptHandler 部门树管理与下拉查询 HTTP 处理器。
type DeptHandler struct {
	deptService *service.DeptService // 部门业务服务
}

// NewDeptHandler 创建部门处理器实例。
func NewDeptHandler(deptService *service.DeptService) *DeptHandler {
	return &DeptHandler{deptService: deptService}
}

// deptIDRequest 仅包含部门 ID 的通用请求入参。
type deptIDRequest struct {
	DeptID string `json:"dept_id"` // 部门主键 UUID
}

// Tree 获取完整部门树形结构（含全路径名与子节点）。
func (h *DeptHandler) Tree(c *gin.Context) {
	tree, err := h.deptService.Tree(c.Request.Context())
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, tree)
}

// Add 新增部门节点。
func (h *DeptHandler) Add(c *gin.Context) {
	var req service.CreateDeptInput
	if !DecodeJSON(c, &req) {
		return
	}
	dept, err := h.deptService.Create(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, dept)
}

// Edit 编辑部门节点（支持调整上级、名称与排序）。
func (h *DeptHandler) Edit(c *gin.Context) {
	var req service.UpdateDeptInput
	if !DecodeJSON(c, &req) {
		return
	}
	dept, err := h.deptService.Update(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, dept)
}

// Del 软删除指定部门节点（存在子部门或人员时拒绝删除）。
func (h *DeptHandler) Del(c *gin.Context) {
	var req deptIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	if err := h.deptService.Delete(c.Request.Context(), req.DeptID); err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, gin.H{"deleted": true})
}
