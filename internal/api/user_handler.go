package api

import (
	"io"
	"net/http"
	"net/url"

	"exam-theory/internal/auth"
	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

const maxExcelImportBytes = 20 << 20 // 人员导入 Excel 最大允许 20MB

// UserHandler 管理端人员管理 HTTP 处理器。
type UserHandler struct {
	userService *service.UserService // 人员业务服务
}

// NewUserHandler 创建人员管理处理器实例。
func NewUserHandler(userService *service.UserService) *UserHandler {
	return &UserHandler{userService: userService}
}

// userIDRequest 仅包含人员 ID 的通用请求入参。
type userIDRequest struct {
	UserID string `json:"user_id"` // 人员主键 UUID
}

// userStatusRequest 切换人员状态请求入参。
type userStatusRequest struct {
	UserID string `json:"user_id"` // 人员主键 UUID
	Status *int16 `json:"status"`  // 目标状态：1 正常 / 0 停用
}

// resetPasswordRequest 管理员重置密码请求入参。
type resetPasswordRequest struct {
	UserID      string `json:"user_id"`      // 人员主键 UUID
	NewPassword string `json:"new_password"` // 新密码（至少 6 位）
}

// Add 新增人员账号。
func (h *UserHandler) Add(c *gin.Context) {
	operator, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req service.CreateUserInput
	if !DecodeJSON(c, &req) {
		return
	}
	user, err := h.userService.Create(c.Request.Context(), *operator, req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, user)
}

// Edit 编辑人员基础资料与角色状态。
func (h *UserHandler) Edit(c *gin.Context) {
	operator, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req service.UpdateUserInput
	if !DecodeJSON(c, &req) {
		return
	}
	user, err := h.userService.Update(c.Request.Context(), *operator, req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, user)
}

// Del 软删除指定人员。
func (h *UserHandler) Del(c *gin.Context) {
	operator, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req userIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	if err := h.userService.Delete(c.Request.Context(), *operator, req.UserID); err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, gin.H{"deleted": true})
}

// List 按筛选条件分页查询人员列表。
func (h *UserHandler) List(c *gin.Context) {
	var req service.ListUserInput
	if !DecodeJSON(c, &req) {
		return
	}
	res, err := h.userService.List(c.Request.Context(), req)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// Info 查询单个人员详情。
func (h *UserHandler) Info(c *gin.Context) {
	var req userIDRequest
	if !DecodeJSON(c, &req) {
		return
	}
	user, err := h.userService.Info(c.Request.Context(), req.UserID)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, user)
}

// Status 启用或停用指定人员账号。
func (h *UserHandler) Status(c *gin.Context) {
	operator, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req userStatusRequest
	if !DecodeJSON(c, &req) {
		return
	}
	if req.Status == nil {
		Fail(c, "请提供目标状态值 status", nil)
		return
	}
	if err := h.userService.UpdateStatus(c.Request.Context(), *operator, req.UserID, *req.Status); err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, gin.H{"updated": true})
}

// ResetPassword 管理员重置指定人员密码。
func (h *UserHandler) ResetPassword(c *gin.Context) {
	operator, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	var req resetPasswordRequest
	if !DecodeJSON(c, &req) {
		return
	}
	if err := h.userService.ResetPassword(c.Request.Context(), *operator, req.UserID, req.NewPassword); err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, gin.H{"updated": true})
}

// Import 通过上传 Excel 文件批量导入人员。
func (h *UserHandler) Import(c *gin.Context) {
	operator, ok := auth.GetPrincipal(c)
	if !ok {
		Unauthorized(c, "未登录")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxExcelImportBytes+(1<<20))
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

	defaultPwd := c.PostForm("default_password")
	res, err := h.userService.ImportFromExcel(c.Request.Context(), *operator, data, defaultPwd)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, res)
}

// ImportTemplate 动态生成并下载人员批量导入 Excel 模板（含当前系统部门树参考）。
func (h *UserHandler) ImportTemplate(c *gin.Context) {
	data, err := h.userService.BuildImportTemplate(c.Request.Context())
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	fileName := "人员导入模板.xlsx"
	c.Header("Content-Disposition", `attachment; filename="user_import_template.xlsx"; filename*=UTF-8''`+url.PathEscape(fileName))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}
