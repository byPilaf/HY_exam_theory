package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

const (
	CodeSuccess      = 1
	CodeFail         = -1
	CodeTokenInvalid = -2
)

type Envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Error   string `json:"error,omitempty"`
	Data    any    `json:"data"`
}

func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Envelope{
		Code:    CodeSuccess,
		Message: "操作成功",
		Data:    data,
	})
}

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
