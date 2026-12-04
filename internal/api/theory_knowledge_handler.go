package api

import (
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

// knowledgeIDRequest 仅包含知识点 ID 的通用请求入参。
type knowledgeIDRequest struct {
	KnowledgeID string `json:"knowledge_id"` // 知识点主键 UUID
}

// KnowledgeAdd 新增知识点。
func (h *TheoryBankHandler) KnowledgeAdd(c *gin.Context) {
	var req service.KnowledgeSaveInput
	if !DecodeJSON(c, &req) {
		return
	}
	k, err := h.bankService.CreateKnowledge(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, k)
}

// KnowledgeEdit 编辑知识点名称与排序。
func (h *TheoryBankHandler) KnowledgeEdit(c *gin.Context) {
	var req service.KnowledgeSaveInput
	if !DecodeJSON(c, &req) {
		return
	}
	k, err := h.bankService.UpdateKnowledge(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, k)
}

// KnowledgeDel 软删除知识点（被随机卷抽题规则引用时拒绝）。
func (h *TheoryBankHandler) KnowledgeDel(c *gin.Context) {
	var req knowledgeIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	if err := h.bankService.DeleteKnowledge(c.Request.Context(), req.KnowledgeID); err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, gin.H{"deleted": true})
}

// KnowledgeList 查询指定题库下的全部知识点。
func (h *TheoryBankHandler) KnowledgeList(c *gin.Context) {
	var req bankIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	list, err := h.bankService.ListKnowledges(c.Request.Context(), req.BankID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, list)
}
