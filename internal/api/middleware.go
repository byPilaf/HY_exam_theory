package api

import (
	"exam-theory/internal/auth"
	"exam-theory/internal/port"

	"github.com/gin-gonic/gin"
)

// AuthMiddleware 统一登录态校验中间件，底层委托给可插拔的 port.Authenticator。
func AuthMiddleware(authenticator port.Authenticator) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, err := authenticator.Authenticate(c)
		if err != nil {
			Unauthorized(c, err.Error())
			c.Abort()
			return
		}
		auth.SetPrincipal(c, principal)
		c.Next()
	}
}

// RequireRoles 校验当前身份是否包含任一允许角色。
func RequireRoles(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, ok := auth.GetPrincipal(c)
		if !ok || !p.HasAnyRole(roles...) {
			Fail(c, "无权执行该操作", nil)
			c.Abort()
			return
		}
		c.Next()
	}
}
