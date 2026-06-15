package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go-booking/internal/auth"
)

type contextKey string

const (
	ClaimsKey contextKey = "claims"
)

func JWTAuth(authSvc *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenStr := ""
		if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
			tokenStr = strings.TrimPrefix(h, "Bearer ")
		}
		if tokenStr == "" {
			if ck, err := c.Cookie("jwt"); err == nil && ck != "" {
				tokenStr = ck
			}
		}
		if tokenStr == "" {
			if accept := c.GetHeader("Accept"); strings.Contains(accept, "text/html") {
				c.Redirect(http.StatusFound, "/login")
				c.Abort()
				return
			}
			c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
			c.Abort()
			return
		}
		claims, err := authSvc.ParseToken(tokenStr)
		if err != nil {
			if accept := c.GetHeader("Accept"); strings.Contains(accept, "text/html") {
				c.Redirect(http.StatusFound, "/login")
				c.Abort()
				return
			}
			c.JSON(http.StatusUnauthorized, gin.H{"error": "登录已过期"})
			c.Abort()
			return
		}
		c.Set(string(ClaimsKey), claims)
		c.Next()
	}
}

func AdminRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		v, ok := c.Get(string(ClaimsKey))
		if !ok {
			c.JSON(http.StatusForbidden, gin.H{"error": "无权限"})
			c.Abort()
			return
		}
		cl, ok := v.(*auth.Claims)
		if !ok || !cl.IsAdmin {
			c.JSON(http.StatusForbidden, gin.H{"error": "需要管理员权限"})
			c.Abort()
			return
		}
		c.Next()
	}
}

func MustClaims(c *gin.Context) *auth.Claims {
	v, _ := c.Get(string(ClaimsKey))
	return v.(*auth.Claims)
}
