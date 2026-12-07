package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"exam-theory/internal/auth"
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

// TheoryRecordHandler 管理端监考收卷、答卷记录查看、作废重考与成绩单导出 HTTP 处理器。
type TheoryRecordHandler struct {
	attemptService *service.TheoryAttemptService // 答卷与成绩记录业务服务
}

// NewTheoryRecordHandler 创建答卷记录与监考处理器实例。
func NewTheoryRecordHandler(attemptService *service.TheoryAttemptService) *TheoryRecordHandler {
	return &TheoryRecordHandler{attemptService: attemptService}
}

// recordIDRequest 仅包含答卷 ID 的通用请求入参。
type recordIDRequest struct {
	AttemptID string `json:"attempt_id"` // 答卷主键 UUID
}

// ExamCollect 监考一键强制收卷本场所有进行中答卷。
func (h *TheoryRecordHandler) ExamCollect(c *gin.Context) {
	var req examIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.attemptService.CollectExam(c.Request.Context(), req.ExamID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// RecordList 管理端分页查询答卷记录列表。
func (h *TheoryRecordHandler) RecordList(c *gin.Context) {
	var req service.RecordListInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.attemptService.ListRecords(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// RecordInfo 管理端查看单份答卷的逐题详情（含标准答案、考生作答、对错与得分）。
func (h *TheoryRecordHandler) RecordInfo(c *gin.Context) {
	var req recordIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	detail, err := h.attemptService.RecordInfo(c.Request.Context(), req.AttemptID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, detail)
}

// RecordVoid 管理端作废答卷（作废后考生可重新开考）。
func (h *TheoryRecordHandler) RecordVoid(c *gin.Context) {
	operator, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req service.VoidRecordInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.attemptService.VoidRecord(c.Request.Context(), *operator, req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// RecordExport 按筛选条件导出 Excel 成绩单（同时支持 POST JSON 与 GET Query 下载）。
func (h *TheoryRecordHandler) RecordExport(c *gin.Context) {
	var req service.RecordListInput
	if c.Request.Method == http.MethodGet {
		req.ExamID = strings.TrimSpace(c.Query("exam_id"))
		req.Status, _ = strconv.Atoi(strings.TrimSpace(c.Query("status")))
		req.SubmitType, _ = strconv.Atoi(strings.TrimSpace(c.Query("submit_type")))
		req.LevelCode = strings.TrimSpace(c.Query("level_code"))
		req.DeptName = strings.TrimSpace(c.Query("dept_name"))
		req.Keyword = strings.TrimSpace(c.Query("keyword"))
	} else {
		if !DecodeJSON(c, &req) {
			return
		}
	}

	data, fileName, err := h.attemptService.ExportRecordsExcel(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="exam_records.xlsx"; filename*=UTF-8''`+url.PathEscape(fileName))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}
