package handler

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/middleware"
	"github.com/lrm-rx/plinth/internal/module/admin/service"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/response"
)

// AuthHandler 处理登录/登出、个人资料与权限查询等认证相关 HTTP 请求。
// 具体校验与 JWT 签发逻辑在 AuthService 中，Handler 只做参数处理和响应封装。
type AuthHandler struct {
	svc     *service.AuthService
	userSvc *service.UserService
	menuSvc *service.MenuService
}

// NewAuthHandler 由 fx 注入认证/用户/菜单三个服务：
// 个人资料与权限查询分别复用 UserService 与 MenuService，Handler 不再自行 new。
func NewAuthHandler(svc *service.AuthService, userSvc *service.UserService, menuSvc *service.MenuService) *AuthHandler {
	return &AuthHandler{svc: svc, userSvc: userSvc, menuSvc: menuSvc}
}

// Login 处理登录请求：校验通过后由 Service 签发 JWT；登录成败都会补记一条审计日志。
// @Summary 用户登录
// @Description 校验图形验证码与用户名密码，成功返回 access token 与 refresh token。业务失败仍为 HTTP 200，看业务码：20005 验证码错误、20006 账户锁定、60001 需选择租户、20003 账号或密码错误。
// @Tags 认证
// @Accept json
// @Produce json
// @Param data body service.LoginRequest true "登录参数"
// @Success 200 {object} response.Response{data=service.LoginResponse}
// @Router /admin/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	// 按 IP 的请求限流放在最前面：在解析参数、查库、校验验证码之前先把洪水请求挡掉。
	// 与账号锁定（DB）、账号+IP 失败计数（Redis）是相互独立的三道防线。
	loginCfg := app.Cfg.Login
	if !cache.AllowRate("ratelimit:login:ip:"+c.ClientIP(), loginCfg.IPRateLimit, loginCfg.IPRateWindow()) {
		response.Fail(c, errcode.ErrTooManyRequests, "登录尝试过于频繁，请稍后再试")
		return
	}

	var req service.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, errcode.ErrParam, "参数错误: "+err.Error())
		return
	}

	res, err := h.svc.Login(c.Request.Context(), &req, c.ClientIP())
	if err != nil {
		// 审计失败登录：用尝试的用户名，userID 记 0，并归属到本次已解析出的租户。
		middleware.RecordLogin(c, service.LoginErrorTenantID(err), "登录", 0, req.Username, false, err.Error())

		// 多租户同名：返回候选租户列表，前端据此弹出“选择租户”并自动重试。
		var sel *service.TenantSelectError
		if errors.As(err, &sel) {
			response.FailWithData(c, errcode.ErrTenantSelectRequired, sel.Error(), sel.Tenants)
			return
		}
		// 验证码错误、账户锁定等带业务码的失败：把错误码原样返回给前端。
		var loginErr *service.LoginError
		if errors.As(err, &loginErr) {
			response.Fail(c, loginErr.Code, loginErr.Message)
			return
		}
		response.Fail(c, errcode.ErrPasswordWrong, err.Error())
		return
	}

	middleware.RecordLogin(c, res.TenantID, "登录", res.UserID, req.Username, true, "")
	response.OK(c, res)
}

// Logout 退出登录：把当前 JWT 加入黑名单使其在剩余有效期内失效，并清理该用户的权限缓存。
// @Summary 退出登录
// @Description 同时拉黑 access token 与 refresh token。refresh token 放 X-Refresh-Token 头（或 JSON body 的 refresh_token 字段）。
// @Tags 认证
// @Produce json
// @Security BearerAuth
// @Param X-Refresh-Token header string false "refresh token（也可放 body）"
// @Success 200 {object} response.Response
// @Router /admin/logout [post]
func (h *AuthHandler) Logout(c *gin.Context) {
	authHeader := c.GetHeader("Authorization")
	parts := strings.SplitN(authHeader, " ", 2)
	accessToken := ""
	if len(parts) == 2 && parts[0] == "Bearer" {
		accessToken = strings.TrimSpace(parts[1])
	}
	// refresh token 由前端放在 X-Refresh-Token 头（与 gva 的约定一致），也兼容 JSON body。
	refreshToken := strings.TrimSpace(c.GetHeader("X-Refresh-Token"))
	if refreshToken == "" {
		var body service.RefreshTokenRequest
		_ = c.ShouldBindJSON(&body)
		refreshToken = strings.TrimSpace(body.RefreshToken)
	}
	if err := h.svc.Logout(c.Request.Context(), accessToken, refreshToken); err != nil {
		response.Fail(c, errcode.ErrServer, "退出登录失败")
		return
	}

	userID := middleware.GetUserID(c)
	cache.ClearUserPermissions(middleware.GetTenantID(c), userID)

	middleware.RecordLogin(c, middleware.GetTenantID(c), "登出", userID, middleware.GetUsername(c), true, "")
	response.OK(c, nil)
}

// Refresh 用 refresh token 换发新的一对 access/refresh 令牌。
// refresh token 可放在 JSON body 的 refresh_token 字段，或 Authorization: Bearer <refreshToken>。
// 这是一个公开路由（不挂 AdminAuth）：access token 过期后正是要调用它。
// @Summary 刷新令牌
// @Description 用 refresh token 换发新的一对 access/refresh token，旧 refresh token 立即作废。refresh token 可放 JSON body 或 Authorization: Bearer 头。
// @Tags 认证
// @Accept json
// @Produce json
// @Param data body service.RefreshTokenRequest false "refresh token（body）；也可用 Authorization 头"
// @Success 200 {object} response.Response{data=service.LoginResponse}
// @Router /admin/refresh [post]
func (h *AuthHandler) Refresh(c *gin.Context) {
	refreshToken := ""
	var body service.RefreshTokenRequest
	if err := c.ShouldBindJSON(&body); err == nil {
		refreshToken = strings.TrimSpace(body.RefreshToken)
	}
	if refreshToken == "" {
		if parts := strings.SplitN(c.GetHeader("Authorization"), " ", 2); len(parts) == 2 && parts[0] == "Bearer" {
			refreshToken = strings.TrimSpace(parts[1])
		}
	}

	// 按 IP 限流，避免刷新接口被用来放大数据库查询（与登录限流共用阈值）。
	loginCfg := app.Cfg.Login
	if !cache.AllowRate("ratelimit:refresh:ip:"+c.ClientIP(), loginCfg.IPRateLimit, loginCfg.IPRateWindow()) {
		response.Fail(c, errcode.ErrTooManyRequests, "刷新过于频繁，请稍后再试")
		return
	}

	res, err := h.svc.Refresh(c.Request.Context(), refreshToken)
	if err != nil {
		var loginErr *service.LoginError
		if errors.As(err, &loginErr) {
			response.Fail(c, loginErr.Code, loginErr.Message)
			return
		}
		response.Fail(c, errcode.ErrTokenInvalid, "refresh token 无效或已过期，请重新登录")
		return
	}
	response.OK(c, res)
}

// GetProfile 返回当前登录用户资料；用户 ID 从 JWT 中间件写入的 Context 中读取。
// @Summary 当前用户资料
// @Tags 认证
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response{data=model.SysUser}
// @Router /admin/profile [get]
func (h *AuthHandler) GetProfile(c *gin.Context) {
	userID := middleware.GetUserID(c)
	user, err := h.userSvc.GetProfile(c.Request.Context(), userID)
	if err != nil {
		response.Fail(c, errcode.ErrUserNotFound, err.Error())
		return
	}
	response.OK(c, user)
}

// GetPermissions 返回当前用户的权限标识集合（前端据此控制按钮显隐），采用"缓存优先"策略。
// @Summary 当前用户权限标识集合
// @Tags 认证
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response{data=[]string}
// @Router /admin/permissions [get]
func (h *AuthHandler) GetPermissions(c *gin.Context) {
	userID := middleware.GetUserID(c)
	tenantID := middleware.GetTenantID(c)

	// 先查缓存：命中直接返回，避免每次都现算权限（缓存 key 已按租户隔离）
	if perms, ok := cache.GetUserPermissions(tenantID, userID); ok {
		response.OK(c, perms)
		return
	}

	perms, err := h.menuSvc.GetUserPermissions(c.Request.Context(), userID)
	if err != nil {
		response.Fail(c, errcode.ErrServer, err.Error())
		return
	}

	_ = cache.SetUserPermissions(tenantID, userID, perms)
	response.OK(c, perms)
}
