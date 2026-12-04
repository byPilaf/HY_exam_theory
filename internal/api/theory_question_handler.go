package api

import (
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

// questionIDRequest 仅包含试题 ID 的通用请求入参。
type questionIDRequest struct {
	QuestionID string `json:"question_id"` // 试题主键 UUID
}

// QuestionAdd 新增试题。
func (h *TheoryBankHandler) QuestionAdd(c *gin.Context) {
	var req service.QuestionSaveInput
	if !DecodeJSON(c, &req) {
		return
	}
	q, err := h.bankService.CreateQuestion(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, q)
}

// QuestionEdit 编辑试题。
func (h *TheoryBankHandler) QuestionEdit(c *gin.Context) {
	var req service.QuestionSaveInput
	if !DecodeJSON(c, &req) {
		return
	}
	q, err := h.bankService.UpdateQuestion(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, q)
}

// QuestionDel 删除单道或批量试题（被固定卷引用时拒绝）。
func (h *TheoryBankHandler) QuestionDel(c *gin.Context) {
	var req service.QuestionDeleteInput
	if !DecodeJSON(c, &req) {
		return
	}
	if err := h.bankService.DeleteQuestions(c.Request.Context(), req); err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, gin.H{"deleted": true})
}

// QuestionList 按筛选条件分页查询试题列表。
func (h *TheoryBankHandler) QuestionList(c *gin.Context) {
	var req service.QuestionListInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.bankService.ListQuestions(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// QuestionInfo 查询单道试题详情。
func (h *TheoryBankHandler) QuestionInfo(c *gin.Context) {
	var req questionIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	q, err := h.bankService.QuestionInfo(c.Request.Context(), req.QuestionID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, q)
}
