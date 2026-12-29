package http

import (
	"errors"
	"net/http"

	"example.com/random-video-chat/backend/internals/auth"
	"example.com/random-video-chat/backend/internals/cache"
	"example.com/random-video-chat/backend/internals/middleware"
	"example.com/random-video-chat/backend/internals/user"
	"example.com/random-video-chat/backend/internals/websocket"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// NewRouter 创建路由引擎，后续业务路由在此装配。
func NewRouter(db *gorm.DB, redisClient *redis.Client, signingKey []byte) (*gin.Engine, error) {
	if db == nil || redisClient == nil {
		return nil, errors.New("database and redis client are required")
	}
	issuer, err := auth.NewIssuer(signingKey)
	if err != nil {
		return nil, err
	}
	router := gin.New()

	loggerConfig := gin.LoggerConfig{
		SkipPaths: []string{
			"/ws",      // 避免误放在查询串中的令牌进入日志
			"/healthz", // 避免高频健康检查产生重复日志
		},
	}
	router.Use(gin.LoggerWithConfig(loggerConfig), gin.Recovery())

	// 只检查 HTTP 服务能否响应，不探测 MySQL 或 Redis。
	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"health": "ok"})
	})

	sessions := cache.NewSessions(redisClient)
	connections := websocket.NewManager()
	wsHandler := websocket.NewHandler(issuer, sessions, connections)
	// WebSocket 在升级后的首条消息中认证，不挂 HTTP AccessAuth。
	router.GET("/ws", wsHandler.Handle)
	// 所有用户 Handler 共用此 Service，登录与改密使用同一组用户锁；改名不参与。
	service := user.NewLoginService(user.NewRepo(db), issuer, sessions, connections)
	handler := user.NewHandler(service)
	userGroup := router.Group("/user")
	userGroup.GET("/info/:id", handler.Info)
	userGroup.POST("/register", handler.Register)
	userGroup.POST("/login", handler.Login)
	userGroup.POST("/refresh", handler.Refresh)
	userGroup.POST("/changepassword", handler.ChangePassword)
	// 与公开组共用 URL 前缀，后续受保护接口只注册到此组。
	protectUserGroup := router.Group("/user")
	protectUserGroup.Use(middleware.AccessAuth(issuer, sessions))
	protectUserGroup.POST("/changename", handler.ChangeName)
	protectUserGroup.POST("/logout", handler.Logout)
	protectUserGroup.POST("/changebio", handler.ChangeBio)
	return router, nil
}
