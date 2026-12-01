package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

const (
	CodeSuccess      = 1  // 请求成功
	CodeFail         = -1 // 业务或参数失败
	CodeTokenInvalid = -2 // 登录凭证缺失、无效或已过期
)

// Envelope 统一 JSON 响应信封（与原项目保持一致）。
type Envelope struct {
	Code    int    `json:"code"`            // 状态码：1 成功 / -1 失败 / -2 未登录
	Message string `json:"message"`         // 面向前端的提示文案
	Error   string `json:"error,omitempty"` // 调试错误详情（成功时为空）
	Data    any    `json:"data"`            // 业务返回数据
}

// OK 返回标准成功响应。
func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Envelope{
		Code:    CodeSuccess,
		Message: "操作成功",
		Data:    data,
	})
}

// Fail 返回标准业务失败响应。
func Fail(c *gin.Context, msg string, err error) {
	errText := ""
	if err != nil {
		errText = err.Error()
	}
	c.JSON(http.StatusOK, Envelope{
		Code:    CodeFail,
		Message: msg,
		Error:   errText,
		Data:    nil,
	})
}

// Unauthorized 返回登录态失效响应。
func Unauthorized(c *gin.Context, msg string) {
	c.JSON(http.StatusOK, Envelope{
		Code:    CodeTokenInvalid,
		Message: msg,
		Data:    nil,
	})
}

// DecodeJSON 读取请求体 JSON（限制 2MB），空 body 按零值处理。
func DecodeJSON(c *gin.Context, out any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	decoder := json.NewDecoder(c.Request.Body)
	if err := decoder.Decode(out); err != nil && !errors.Is(err, io.EOF) {
		Fail(c, "参数格式错误", err)
		return false
	}
	return true
}
