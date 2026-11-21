package user

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) Info(c *gin.Context) {
	// 路径 ID 直接按整数解析，避免大整数经浮点数转换丢失精度。
	userID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || userID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
		return
	}
	u, err := h.service.Info(c.Request.Context(), userID)
	switch {
	case err == nil:
		// 显式列出公开字段，禁止将完整账号模型序列化到响应。
		c.JSON(http.StatusOK, gin.H{"id": u.ID, "username": u.Username, "bio": u.Bio})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
	case errors.Is(err, ErrUserNotFound):
		c.JSON(http.StatusNotFound, gin.H{"message": "用户不存在"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"message": "服务器内部错误"})
	}
}

func (h *Handler) ChangeBio(c *gin.Context) {
	value, exists := c.Get("user_id")
	userID, valid := value.(uint64)
	if !exists || !valid || userID == 0 {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"message": "未登录或登录已失效"})
		return
	}
	var req struct {
		// 指针区分必须提供的字符串与缺失/null，空字符串是合法的清空请求。
		Bio *string `json:"bio"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Bio == nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
		return
	}
	err := h.service.ChangeBio(c.Request.Context(), userID, *req.Bio)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"message": "简介修改成功"})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"message": "服务器内部错误"})
	}
}

func (h *Handler) Logout(c *gin.Context) {
	// 身份和令牌只能取自成功鉴权后的上下文，不绑定 JSON，也不重读客户端身份头。
	idValue, hasID := c.Get("user_id")
	accessValue, hasAccess := c.Get("access_token")
	userID, validID := idValue.(uint64)
	access, validAccess := accessValue.(string)
	if !hasID || !validID || userID == 0 || !hasAccess || !validAccess || access == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"message": "未登录或登录已失效"})
		return
	}
	err := h.service.Logout(c.Request.Context(), userID, access)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"message": "登出成功"})
	case errors.Is(err, ErrInvalidSession):
		c.JSON(http.StatusUnauthorized, gin.H{"message": "未登录或登录已失效"})
	default:
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "会话服务不可用"})
	}
}

func (h *Handler) ChangeName(c *gin.Context) {
	// 修改对象只能来自鉴权上下文，不读取请求中的 ID 或原用户名。
	value, exists := c.Get("user_id")
	userID, valid := value.(uint64)
	if !exists || !valid || userID == 0 {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"message": "未登录或登录已失效"})
		return
	}
	var req struct {
		NewUsername string `json:"new_username"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
		return
	}
	err := h.service.ChangeName(c.Request.Context(), userID, req.NewUsername)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"message": "用户名修改成功"})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
	case errors.Is(err, ErrUsernameTaken):
		c.JSON(http.StatusConflict, gin.H{"message": "用户名已存在"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"message": "服务器内部错误"})
	}
}

func (h *Handler) ChangePassword(c *gin.Context) {
	var req struct {
		Username        string `json:"username"`
		OldPassword     string `json:"old_password"`
		NewPassword     string `json:"new_password"`
		ConfirmPassword string `json:"confirm_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
		return
	}
	err := h.service.ChangePassword(c.Request.Context(), req.Username, req.OldPassword, req.NewPassword, req.ConfirmPassword)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"message": "密码修改成功，请重新登录"})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
	case errors.Is(err, ErrInvalidCredentials):
		c.JSON(http.StatusUnauthorized, gin.H{"message": "用户名或旧密码错误"})
	case errors.Is(err, ErrSessionUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "会话服务不可用"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"message": "服务器内部错误"})
	}
}

func (h *Handler) Refresh(c *gin.Context) {
	var req struct {
		ID           uint64 `json:"id"`
		RefreshToken string `json:"refresh_token"`
	}
	// 直接绑定 uint64，拒绝负数、小数、溢出和字符串 ID，不经过浮点数转换。
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
		return
	}
	access, refresh, err := h.service.Refresh(c.Request.Context(), req.ID, req.RefreshToken)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"access_token": access, "refresh_token": refresh, "token_type": "Bearer", "expires_in": 900})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
	case errors.Is(err, ErrInvalidSession):
		c.JSON(http.StatusUnauthorized, gin.H{"message": "未登录或登录已失效"})
	case errors.Is(err, ErrSessionUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "会话服务不可用"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"message": "服务器内部错误"})
	}
}

func (h *Handler) Login(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
		return
	}
	access, refresh, err := h.service.Login(c.Request.Context(), req.Username, req.Password)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"access_token": access, "refresh_token": refresh, "token_type": "Bearer", "expires_in": 900})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"message": "用户名或密码不符合要求"})
	case errors.Is(err, ErrInvalidCredentials):
		c.JSON(http.StatusUnauthorized, gin.H{"message": "用户名或密码错误"})
	case errors.Is(err, ErrSessionUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "会话服务不可用"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"message": "服务器内部错误"})
	}
}

func (h *Handler) Register(c *gin.Context) {
	var req struct {
		Username        string `json:"username"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirm_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数错误"})
		return
	}
	err := h.service.Register(c.Request.Context(), req.Username, req.Password, req.ConfirmPassword)
	switch {
	case err == nil:
		c.JSON(http.StatusCreated, gin.H{"message": "注册成功"})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"message": "用户名或密码不符合要求"})
	case errors.Is(err, ErrUsernameTaken):
		c.JSON(http.StatusConflict, gin.H{"message": "用户名已存在"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"message": "服务器内部错误"})
	}
}
