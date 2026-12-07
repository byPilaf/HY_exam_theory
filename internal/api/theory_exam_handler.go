package api

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

// TheoryExamHandler 管理端简化版考核场次、二维码与考生名单 HTTP 处理器。
type TheoryExamHandler struct {
	examService *service.TheoryExamService // 考核场次业务服务
}

// NewTheoryExamHandler 创建考核场次处理器实例。
func NewTheoryExamHandler(examService *service.TheoryExamService) *TheoryExamHandler {
	return &TheoryExamHandler{examService: examService}
}

// examIDRequest 仅包含考核场次 ID 的通用请求入参。
type examIDRequest struct {
	ExamID string `json:"exam_id"` // 考核场次主键 UUID
}

// examOpenRequest 切换考核开放状态请求入参。
type examOpenRequest struct {
	ExamID string `json:"exam_id"` // 考核场次主键 UUID
	IsOpen *bool  `json:"is_open"` // 目标开放状态（必填）
}

// ExamAdd 新增考核场次（直绑试卷并冻结试卷快照，自动生成唯一入口短码）。
func (h *TheoryExamHandler) ExamAdd(c *gin.Context) {
	var req service.ExamSaveInput
	if !DecodeJSON(c, &req) {
		return
	}
	exam, err := h.examService.CreateExam(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, exam)
}

// ExamEdit 编辑考核场次（已有进行中或已交卷答卷时禁止更换试卷）。
func (h *TheoryExamHandler) ExamEdit(c *gin.Context) {
	var req service.ExamSaveInput
	if !DecodeJSON(c, &req) {
		return
	}
	exam, err := h.examService.UpdateExam(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, exam)
}

// ExamDel 软删除考核场次（已有进行中或已交卷答卷时禁止删除）。
func (h *TheoryExamHandler) ExamDel(c *gin.Context) {
	var req examIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	if err := h.examService.DeleteExam(c.Request.Context(), req.ExamID); err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, gin.H{"deleted": true})
}

// ExamList 分页查询考核场次列表。
func (h *TheoryExamHandler) ExamList(c *gin.Context) {
	var req service.ExamListInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.examService.ListExams(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// ExamInfo 查询单场考核的完整详情（含冻结试卷摘要、人数与答卷统计）。
func (h *TheoryExamHandler) ExamInfo(c *gin.Context) {
	var req examIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	info, err := h.examService.ExamInfo(c.Request.Context(), req.ExamID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, info)
}

// ExamOpen 切换考核场次的开放答题开关。
func (h *TheoryExamHandler) ExamOpen(c *gin.Context) {
	var req examOpenRequest
	if !DecodeJSON(c, &req) {
		return
	}
	if req.IsOpen == nil {
		Fail(c, "请提供目标开放状态 is_open", nil)
		return
	}
	info, err := h.examService.SetExamOpen(c.Request.Context(), req.ExamID, *req.IsOpen)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, info)
}

// ExamQRCode 获取考核场次的扫码直达链接与 PNG Base64 二维码。
func (h *TheoryExamHandler) ExamQRCode(c *gin.Context) {
	var req service.ExamQRCodeInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.examService.GetExamQRCode(c.Request.Context(), req, requestBaseURL(c))
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// ExamQRCodeImage 直接返回考核二维码 PNG 图片流（支持浏览器直接展示或下载）。
func (h *TheoryExamHandler) ExamQRCodeImage(c *gin.Context) {
	examID := strings.TrimSpace(c.Query("exam_id"))
	baseURL := strings.TrimSpace(c.Query("base_url"))
	joinPath := strings.TrimSpace(c.Query("join_path"))
	size, _ := strconv.Atoi(strings.TrimSpace(c.Query("size")))

	pngBytes, title, err := h.examService.BuildExamQRCodePNG(c.Request.Context(), examID, baseURL, requestBaseURL(c), joinPath, size)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	if strings.EqualFold(strings.TrimSpace(c.Query("download")), "1") || strings.EqualFold(strings.TrimSpace(c.Query("download")), "true") {
		fileName := "考核二维码.png"
		if strings.TrimSpace(title) != "" {
			fileName = title + "-二维码.png"
		}
		c.Header("Content-Disposition", `attachment; filename="exam_qrcode.png"; filename*=UTF-8''`+url.PathEscape(fileName))
	}
	c.Data(http.StatusOK, "image/png", pngBytes)
}

// ExamRefreshCode 重新生成扫码入口短码，旧二维码立即失效。
func (h *TheoryExamHandler) ExamRefreshCode(c *gin.Context) {
	var req examIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	info, err := h.examService.RefreshEntryCode(c.Request.Context(), req.ExamID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, info)
}

// ParticipantList 分页查询本场考核的考生名单快照。
func (h *TheoryExamHandler) ParticipantList(c *gin.Context) {
	var req service.ExamParticipantListInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.examService.ListParticipants(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// ParticipantAdd 从人员库勾选或手工批量添加考生到本场考核名单。
func (h *TheoryExamHandler) ParticipantAdd(c *gin.Context) {
	var req service.ExamParticipantAddInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.examService.AddParticipants(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// ParticipantDel 从本场考核名单移除考生（拦截已交卷考生，联动清理未结束答卷）。
func (h *TheoryExamHandler) ParticipantDel(c *gin.Context) {
	var req service.ExamParticipantDelInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.examService.DeleteParticipants(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// ParticipantImport 通过上传 Excel 文件批量导入本场考核考生名单。
func (h *TheoryExamHandler) ParticipantImport(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxExcelImportBytes+(1<<20))
	examID := strings.TrimSpace(c.PostForm("exam_id"))
	if examID == "" {
		examID = strings.TrimSpace(c.Query("exam_id"))
	}
	if examID == "" {
		Fail(c, "请提供考核场次 ID（字段名 exam_id）", nil)
		return
	}
	fileHeader, err := c.FormFile("file")
	if err != nil {
		Fail(c, "请上传 Excel 文件（字段名 file），大小不超过 20MB", err)
		return
	}
	if fileHeader.Size > maxExcelImportBytes {
		Fail(c, "上传的 Excel 文件大小不能超过 20MB", nil)
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		Fail(c, "读取上传文件失败", err)
		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxExcelImportBytes+1))
	if err != nil {
		Fail(c, "读取上传文件内容失败", err)
		return
	}
	if len(data) > maxExcelImportBytes {
		Fail(c, "上传的 Excel 文件大小不能超过 20MB", nil)
		return
	}

	res, err := h.examService.ImportParticipantsFromExcel(c.Request.Context(), examID, data)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// ParticipantImportTemplate 下载考核考生名单批量导入 Excel 模板。
func (h *TheoryExamHandler) ParticipantImportTemplate(c *gin.Context) {
	data, err := service.BuildParticipantImportTemplate()
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	fileName := "考核考生名单导入模板.xlsx"
	c.Header("Content-Disposition", `attachment; filename="exam_participant_import_template.xlsx"; filename*=UTF-8''`+url.PathEscape(fileName))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}

// requestBaseURL 从当前 HTTP 请求头推断访问根地址（兼容反向代理 X-Forwarded-Proto/Host）。
func requestBaseURL(c *gin.Context) string {
	host := strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(c.Request.Host)
	}
	if host == "" {
		return ""
	}
	scheme := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))
	if scheme == "" {
		if c.Request.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	return scheme + "://" + host
}
