// Package middleware 提供 Gin 的 HTTP 中间件：JWT 鉴权、RBAC 权限校验、
// CORS 跨域、请求日志与操作审计（见各文件的文档注释）。
package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	jwtpkg "github.com/lrm-rx/plinth/internal/pkg/jwt"
	"github.com/lrm-rx/plinth/internal/pkg/response"
	"github.com/lrm-rx/plinth/internal/repository"
)

const (
	CtxUserIDKey     = "user_id"
	CtxUsernameKey   = "username"
	CtxRoleCodesKey  = "role_codes"
	CtxTenantIDKey   = "tenant_id"
	CtxTenantCodeKey = "tenant_code"
)

// AdminAuth 是后台管理端的 JWT 鉴权中间件，逐层校验请求携带的登录凭证：
//  1. 解析 Authorization 头，格式必须是 "Bearer <token>"，否则直接拒绝；
//  2. 查询 token 黑名单（cache 包维护，登出等操作会把 token 拉黑），命中即视为已失效；
//  3. 校验 JWT 的签名与有效期；
//  4. 把 token 携带的租户写入“请求 context”，使仓储层对该请求全程按租户过滤数据；
//  5. 比对 token 内的会话版本与数据库中的当前版本，实现「改密/禁用/改角色后旧 token 立即失效」；
//  6. 全部通过后，把用户 ID、用户名、租户、角色编码写入 gin.Context，
//     供 OperationLog、CasbinRBAC 等后续中间件与业务处理器读取。
//
// 因此它必须注册在一切依赖登录态的中间件之前。
func AdminAuth() gin.HandlerFunc {
	userRepo := repository.NewUserRepo()
	tenantRepo := repository.NewTenantRepo()
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			response.Unauthorized(c, "缺少 Authorization 头")
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" {
			response.Unauthorized(c, "Authorization 格式错误")
			return
		}

		tokenString := parts[1]
		if cache.IsTokenBlacklisted(tokenString) {
			response.Unauthorized(c, "Token 已失效，请重新登录")
			return
		}

		claims, err := jwtpkg.ParseToken(tokenString)
		if err != nil {
			response.Unauthorized(c, "Token 无效或已过期")
			return
		}

		// 只接受 access token：refresh token 是长期凭证，只能用于 /admin/refresh 换发，
		// 不能直接访问业务接口。旧版本签发的令牌没有 token_type 字段（空串），
		// 仍按 access 处理，避免升级瞬间把在线会话全部踢下线。
		if claims.TokenType != "" && claims.TokenType != jwtpkg.TokenTypeAccess {
			response.Unauthorized(c, "令牌类型错误，请使用 access token 访问")
			return
		}

		// 租户被停用/删除后，已有 access token 也必须立即失效。
		if claims.TenantID != model.PlatformTenantID {
			tenant, err := tenantRepo.GetByID(c.Request.Context(), claims.TenantID)
			if err != nil || tenant.Status != 1 {
				response.Unauthorized(c, "所属租户不存在或已停用，请重新登录")
				return
			}
		}

		// 把租户写进请求 context：其后用户查询/会话版本校验等仓储操作
		// 都会自动带上 tenant_id 条件，token 只能在自己租户内生效。
		tenantCtx := repository.WithTenant(c.Request.Context(), claims.TenantID)
		c.Request = c.Request.WithContext(tenantCtx)

		// 会话撤销：比对 token 版本与用户当前版本；用户状态和角色也实时从数据库读取，
		// 因此角色停用/删除、同编码角色重建都不会让旧 token 自动继承新权限。
		user, err := userRepo.GetByID(tenantCtx, claims.UserID)
		if err != nil || user.Status != 1 || user.TokenVersion != claims.TokenVersion {
			response.Unauthorized(c, "登录状态已失效，请重新登录")
			return
		}
		roleCodes := make([]string, 0, len(user.Roles))
		for i := range user.Roles {
			if user.Roles[i].Status == 1 {
				roleCodes = append(roleCodes, user.Roles[i].Code)
			}
		}

		c.Set(CtxUserIDKey, claims.UserID)
		c.Set(CtxUsernameKey, claims.Username)
		c.Set(CtxTenantIDKey, claims.TenantID)
		c.Set(CtxTenantCodeKey, claims.TenantCode)
		c.Set(CtxRoleCodesKey, roleCodes)
		c.Next()
	}
}

// GetTenantID 从 gin.Context 取出当前登录用户的租户 ID（由 AdminAuth 写入）。
func GetTenantID(c *gin.Context) uint {
	val, exists := c.Get(CtxTenantIDKey)
	if !exists {
		return 0
	}
	id, _ := val.(uint)
	return id
}

// GetTenantCode 从 gin.Context 取出当前登录用户的租户编码（由 AdminAuth 写入）。
func GetTenantCode(c *gin.Context) string {
	val, exists := c.Get(CtxTenantCodeKey)
	if !exists {
		return ""
	}
	code, _ := val.(string)
	return code
}

// GetUserID 从 gin.Context 取出当前登录用户 ID（由 AdminAuth 写入）；
// 正常请求走到此处必然已通过鉴权，返回 0 只是防御性兜底。
func GetUserID(c *gin.Context) uint {
	val, exists := c.Get(CtxUserIDKey)
	if !exists {
		return 0
	}
	id, _ := val.(uint)
	return id
}

// GetUsername 从 gin.Context 取出当前登录用户名（由 AdminAuth 写入）。
func GetUsername(c *gin.Context) string {
	val, exists := c.Get(CtxUsernameKey)
	if !exists {
		return ""
	}
	name, _ := val.(string)
	return name
}

// GetRoleCodes 从 gin.Context 取出当前登录用户的全部角色编码（由 AdminAuth 写入），
// 供 CasbinRBAC 等中间件做权限判断；用户可能同时拥有多个角色，故返回切片。
func GetRoleCodes(c *gin.Context) []string {
	val, exists := c.Get(CtxRoleCodesKey)
	if !exists {
		return nil
	}
	codes, _ := val.([]string)
	return codes
}
