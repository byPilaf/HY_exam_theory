package api

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

const maxTheoryImportBytes = 25 << 20 // 题库 Excel 导入最大允许 25MB

// TheoryBankHandler 管理端题库、知识点、试题及 Excel 导入 HTTP 处理器。
type TheoryBankHandler struct {
	bankService *service.TheoryBankService // 题库内容管理业务服务
}

// NewTheoryBankHandler 创建题库内容管理处理器实例。
func NewTheoryBankHandler(bankService *service.TheoryBankService) *TheoryBankHandler {
	return &TheoryBankHandler{bankService: bankService}
}

// bankIDRequest 仅包含题库 ID 的通用请求入参。
type bankIDRequest struct {
	BankID string `json:"bank_id"` // 题库主键 UUID
}

// Meta 返回理论考核固定字典（题型、评定制、组卷模式、答卷状态、交卷方式）。
func (h *TheoryBankHandler) Meta(c *gin.Context) {
	OK(c, service.GetTheoryMeta())
}

// ---------- 题库 ----------

// BankAdd 新增题库。
func (h *TheoryBankHandler) BankAdd(c *gin.Context) {
	var req service.BankSaveInput
	if !DecodeJSON(c, &req) {
		return
	}
	bank, err := h.bankService.CreateBank(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, bank)
}

// BankEdit 编辑题库名称与说明。
func (h *TheoryBankHandler) BankEdit(c *gin.Context) {
	var req service.BankSaveInput
	if !DecodeJSON(c, &req) {
		return
	}
	bank, err := h.bankService.UpdateBank(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, bank)
}

// BankDel 软删除题库（被未删除试卷引用时拒绝）。
func (h *TheoryBankHandler) BankDel(c *gin.Context) {
	var req bankIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	if err := h.bankService.DeleteBank(c.Request.Context(), req.BankID); err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, gin.H{"deleted": true})
}

// BankList 分页查询题库列表。
func (h *TheoryBankHandler) BankList(c *gin.Context) {
	var req service.BankListInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.bankService.ListBanks(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// BankInfo 查询题库详情及多维题量统计。
func (h *TheoryBankHandler) BankInfo(c *gin.Context) {
	var req bankIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	info, err := h.bankService.BankInfo(c.Request.Context(), req.BankID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, info)
}

// BankImport 通过 Excel 批量导入试题（支持新建题库或向已有题库追加）。
func (h *TheoryBankHandler) BankImport(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxTheoryImportBytes)
	file, fileHeader, err := c.Request.FormFile("file")
	if err != nil {
		Fail(c, "请选择要导入的 Excel 文件", err)
		return
	}
	defer func() { _ = file.Close() }()

	if ext := strings.ToLower(filepath.Ext(fileHeader.Filename)); ext != ".xlsx" {
		Fail(c, "只支持 .xlsx 文件", fmt.Errorf("unsupported file: %s", ext))
		return
	}

	bankID := strings.TrimSpace(c.PostForm("bank_id"))
	bankName := c.PostForm("bank_name")
	bankDetail := c.PostForm("bank_detail")

	report, err := h.bankService.ImportBankExcel(c.Request.Context(), bankID, bankName, bankDetail, file)
	if err != nil {
		if bizErr, ok := service.AsBizError(err); ok {
			data := bizErr.Data
			if data == nil {
				data = report
			}
			FailWithData(c, bizErr.Message, bizErr.Err, data)
			return
		}
		FailWithData(c, "导入失败", err, report)
		return
	}
	c.JSON(http.StatusOK, Envelope{
		Code:    CodeSuccess,
		Message: fmt.Sprintf("导入成功：新增 %d 道试题", report.Imported),
		Data:    report,
	})
}

// BankImportTemplate 下载题库批量导入标准 Excel 模板。
func (h *TheoryBankHandler) BankImportTemplate(c *gin.Context) {
	content, err := service.BuildQuestionImportTemplateBytes()
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	fileName := "题库导入模板.xlsx"
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", fileName, url.PathEscape(fileName)))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", content)
}
