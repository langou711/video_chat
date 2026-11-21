package middleware

import (
	"errors"
	"net/http"
	"strings"

	"example.com/random-video-chat/backend/internals/auth"
	"example.com/random-video-chat/backend/internals/cache"
	"github.com/gin-gonic/gin"
)

// AccessAuth 依次验证 JWT 和 Redis 当前会话，只有全部通过才写入请求身份。
func AccessAuth(issuer *auth.Issuer, sessions *cache.Sessions) gin.HandlerFunc {
	return func(c *gin.Context) {
		unauthorized := func() {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"message": "未登录或登录已失效"})
		}
		// 只接受单个 Authorization 头中的 Bearer 令牌，不读取请求体中的身份或令牌。
		headers := c.Request.Header.Values("Authorization")
		if len(headers) != 1 {
			unauthorized()
			return
		}
		parts := strings.Split(headers[0], " ")
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" || strings.ContainsAny(parts[1], "\t\r\n") {
			unauthorized()
			return
		}
		access := parts[1]
		userID, err := issuer.ParseAccess(access)
		if err != nil {
			unauthorized()
			return
		}
		current, err := sessions.GetAccess(c.Request.Context(), userID)
		if errors.Is(err, cache.ErrAccessNotFound) {
			unauthorized()
			return
		}
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"message": "认证服务暂不可用"})
			return
		}
		if current != access {
			unauthorized()
			return
		}
		c.Set("user_id", userID)
		c.Set("access_token", access)
		c.Next()
	}
}
