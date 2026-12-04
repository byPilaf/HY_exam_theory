package api

import (
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

// TheoryPaperHandler 管理端理论试卷模板与试抽预览 HTTP 处理器。
type TheoryPaperHandler struct {
	paperService *service.TheoryPaperService // 试卷管理业务服务
}

// NewTheoryPaperHandler 创建试卷管理处理器实例。
func NewTheoryPaperHandler(paperService *service.TheoryPaperService) *TheoryPaperHandler {
	return &TheoryPaperHandler{paperService: paperService}
}

// paperIDRequest 仅包含试卷 ID 的通用请求入参。
type paperIDRequest struct {
	PaperID string `json:"paper_id"` // 试卷主键 UUID
}

// PaperAdd 新增理论试卷（支持固定卷与随机卷）。
func (h *TheoryPaperHandler) PaperAdd(c *gin.Context) {
	var req service.PaperSaveInput
	if !DecodeJSON(c, &req) {
		return
	}
	paper, err := h.paperService.CreatePaper(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, paper)
}

// PaperEdit 编辑理论试卷（仅影响后续新建考核，不影响已冻结到考核中的试卷快照）。
func (h *TheoryPaperHandler) PaperEdit(c *gin.Context) {
	var req service.PaperSaveInput
	if !DecodeJSON(c, &req) {
		return
	}
	paper, err := h.paperService.UpdatePaper(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, paper)
}

// PaperDel 软删除理论试卷（已被未删除考核引用时拒绝）。
func (h *TheoryPaperHandler) PaperDel(c *gin.Context) {
	var req paperIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	if err := h.paperService.DeletePaper(c.Request.Context(), req.PaperID); err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, gin.H{"deleted": true})
}

// PaperList 分页查询理论试卷列表。
func (h *TheoryPaperHandler) PaperList(c *gin.Context) {
	var req service.PaperListInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.paperService.ListPapers(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// PaperInfo 查询单张试卷的完整详情（含固定卷试题或随机卷规则与候选数）。
func (h *TheoryPaperHandler) PaperInfo(c *gin.Context) {
	var req paperIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	info, err := h.paperService.PaperInfo(c.Request.Context(), req.PaperID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, info)
}

// PaperPreview 按试卷当前定义试抽一份完整预览卷（含标准答案与解析，不产生答卷）。
func (h *TheoryPaperHandler) PaperPreview(c *gin.Context) {
	var req paperIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	preview, err := h.paperService.PreviewPaper(c.Request.Context(), req.PaperID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, preview)
}
