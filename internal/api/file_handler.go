package api

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"exam-theory/internal/service"

	"github.com/gin-gonic/gin"
)

// FileHandler 通用文件上传 HTTP 处理器（题图等附件）。
type FileHandler struct {
	fileService *service.FileService // 文件上传业务服务
}

// NewFileHandler 创建文件上传处理器实例。
func NewFileHandler(fileService *service.FileService) *FileHandler {
	return &FileHandler{fileService: fileService}
}

// Upload 接收 multipart/form-data 上传文件，支持 file_tip 子目录与 SHA256 去重。
func (h *FileHandler) Upload(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxUploadFileSize+(1<<20))
	fileHeader, err := c.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			Fail(c, "上传文件大小不能超过 20MB", err)
			return
		}
		Fail(c, "请上传文件（字段名 file）", err)
		return
	}
	if fileHeader.Size > service.MaxUploadFileSize {
		Fail(c, "上传文件大小不能超过 20MB", nil)
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		Fail(c, "打开上传文件失败", err)
		return
	}
	defer f.Close()

	content, err := io.ReadAll(io.LimitReader(f, service.MaxUploadFileSize+1))
	if err != nil {
		Fail(c, "读取上传文件失败", err)
		return
	}
	if len(content) > service.MaxUploadFileSize {
		Fail(c, "上传文件大小不能超过 20MB", nil)
		return
	}

	fileTip := strings.TrimSpace(c.PostForm("file_tip"))
	if fileTip == "" {
		fileTip = strings.TrimSpace(c.Query("file_tip"))
	}

	dto, err := h.fileService.Upload(c.Request.Context(), fileTip, fileHeader.Filename, content)
	if err != nil {
		HandleServiceError(c, err)
		return
	}
	OK(c, dto)
}
