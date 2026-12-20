package middleware

import (
	"fmt"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/response"
)

// CasbinRBAC 是基于 Casbin 的接口级 RBAC 权限校验中间件，判断「当前用户能否以
// 该 HTTP 方法访问该 URL」：主体(sub)取“租户ID:角色编码”、对象(obj)取请求路径、
// 操作(act)取请求方法，调用 app.Enforcer.Enforce 做策略匹配。
// 用户可能身兼多角色，任一角色命中即放行；只有“平台租户(0)的 admin 角色”才拥有
// 超管身份、不做策略匹配直接放行（租户超管也需要凭授权策略访问，无法越权到平台
// 管理接口）；所有角色都不命中则返回 403。
// 使用前提：必须注册在 AdminAuth 之后，否则取不到角色编码与租户；中间件推荐链路为
// AdminAuth → OperationLog → CasbinRBAC → 业务处理器。
func CasbinRBAC() gin.HandlerFunc {
	return func(c *gin.Context) {
		roleCodes := GetRoleCodes(c)
		if len(roleCodes) == 0 {
			response.Forbidden(c, "无法获取用户角色")
			return
		}
		tenantID := GetTenantID(c)

		obj := c.Request.URL.Path
		act := c.Request.Method

		// 多角色：任一角色是“平台超管”或拥有该权限即放行
		for _, rc := range roleCodes {
			if rc == model.SuperAdminRoleCode && tenantID == model.PlatformTenantID {
				c.Next()
				return
			}
			// 策略主体带租户前缀（如 2:manager），防止不同租户的同名角色互相串权限。
			ok, err := app.Enforcer.Enforce(fmt.Sprintf("%d:%s", tenantID, rc), obj, act)
			if err != nil {
				app.Log.Errorw("casbin enforce error", "error", err)
				response.Forbidden(c, "权限校验异常")
				return
			}
			if ok {
				c.Next()
				return
			}
		}

		response.Forbidden(c, "无访问权限")
	}
}
