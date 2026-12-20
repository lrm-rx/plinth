package admin

import (
	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/middleware"
	"github.com/lrm-rx/plinth/internal/module/admin/handler"
)

// Router 是后台管理模块的路由载体：持有各 HTTP 处理器（由 fx 注入），
// 通过 Name 声明路由前缀、RegisterRoutes 注册全部路由，满足 server.Module 接口。
type Router struct {
	auth         *handler.AuthHandler
	captcha      *handler.CaptchaHandler
	user         *handler.UserHandler
	role         *handler.RoleHandler
	menu         *handler.MenuHandler
	api          *handler.APIHandler
	operationLog *handler.OperationLogHandler
	config       *handler.ConfigHandler
	tenant       *handler.TenantHandler
	dashboard    *handler.DashboardHandler
}

// NewRouter 由 fx 注入本模块的处理器（含租户管理与控制台统计），构造路由载体。
func NewRouter(
	auth *handler.AuthHandler,
	captcha *handler.CaptchaHandler,
	user *handler.UserHandler,
	role *handler.RoleHandler,
	menu *handler.MenuHandler,
	api *handler.APIHandler,
	operationLog *handler.OperationLogHandler,
	config *handler.ConfigHandler,
	tenant *handler.TenantHandler,
	dashboard *handler.DashboardHandler,
) *Router {
	return &Router{
		auth:         auth,
		captcha:      captcha,
		user:         user,
		role:         role,
		menu:         menu,
		api:          api,
		operationLog: operationLog,
		config:       config,
		tenant:       tenant,
		dashboard:    dashboard,
	}
}

func (m *Router) Name() string {
	return "admin"
}

// RegisterRoutes 将后台管理模块的全部路由注册到上层传入的路由组 rg 上。
// 路由按权限强度分为三层：公开 → 登录即可 → 登录且通过 RBAC 鉴权。
func (m *Router) RegisterRoutes(rg *gin.RouterGroup) {
	// 公开路由：无需登录即可访问（登录接口与登录验证码）
	rg.GET("/captcha", m.captcha.Get)
	rg.POST("/login", m.auth.Login)
	// refresh token 换发新令牌对：不挂 AdminAuth（access token 过期后正需要调用它），
	// 服务层会校验 refresh token 的类型、黑名单、用户状态与 TokenVersion。
	rg.POST("/refresh", m.auth.Refresh)

	// 已登录即可访问的路由：只校验 JWT，不做 RBAC 权限判断
	// 适用场景：个人资料、下拉选项等基础数据查询
	authenticated := rg.Group("", middleware.AdminAuth())
	{
		authenticated.POST("/logout", m.auth.Logout)
		authenticated.GET("/profile", m.auth.GetProfile)
		authenticated.GET("/permissions", m.auth.GetPermissions)
		authenticated.GET("/menus/user", m.menu.GetUserMenuTree)
		authenticated.GET("/roles/all", m.role.ListAll)
		authenticated.GET("/menus/tree", m.menu.GetTree)
		authenticated.GET("/apis/all", m.api.ListAll)
		authenticated.GET("/dashboard/stats", m.dashboard.Stats)
		authenticated.GET("/dashboard/system", m.dashboard.System)
		authenticated.GET("/dashboard/system/stream", m.dashboard.SystemStream)
	}

	// 受保护路由：需 JWT 登录且通过 Casbin RBAC 鉴权（中间件按注册顺序执行）
	// 适用场景：各类增删改查管理操作
	// OperationLog 夹在认证与鉴权之间执行：即使请求最终被 RBAC 拒绝(403)，也会先被审计记录
	auth := rg.Group("", middleware.AdminAuth(), middleware.OperationLog(), middleware.CasbinRBAC())
	{
		// 用户管理
		auth.GET("/users", m.user.List)
		auth.POST("/users", m.user.Create)
		auth.GET("/users/:id", m.user.GetByID)
		auth.PUT("/users/:id", m.user.Update)
		auth.DELETE("/users/:id", m.user.Delete)

		// 角色管理：CRUD 之外还支持给角色分配菜单/接口（保存后自动同步重建 Casbin 策略）
		auth.GET("/roles", m.role.List)
		auth.POST("/roles", m.role.Create)
		auth.GET("/roles/:id", m.role.GetByID)
		auth.PUT("/roles/:id", m.role.Update)
		auth.DELETE("/roles/:id", m.role.Delete)
		auth.PUT("/roles/:id/menus", m.role.SetMenus)
		auth.PUT("/roles/:id/apis", m.role.SetAPIs)
		auth.GET("/roles/:id/apis", m.role.GetAPIs)

		// 菜单管理（目录/菜单/按钮三级，菜单可绑定接口与按钮权限标识）
		auth.POST("/menus", m.menu.Create)
		auth.GET("/menus/:id", m.menu.GetByID)
		auth.PUT("/menus/:id", m.menu.Update)
		auth.DELETE("/menus/:id", m.menu.Delete)

		// 接口管理（后端可被授权的接口清单，供菜单绑定使用）
		auth.GET("/apis", m.api.List)
		auth.POST("/apis", m.api.Create)
		auth.GET("/apis/:id", m.api.GetByID)
		auth.PUT("/apis/:id", m.api.Update)
		auth.DELETE("/apis/:id", m.api.Delete)

		// 操作日志（审计）
		auth.GET("/operation-logs", m.operationLog.List)
		auth.GET("/operation-logs/:id", m.operationLog.GetByID)
		auth.DELETE("/operation-logs/:id", m.operationLog.Delete)
		auth.DELETE("/operation-logs", m.operationLog.Clear)

		// 系统配置
		auth.GET("/configs", m.config.List)
		auth.POST("/configs", m.config.Create)
		auth.PUT("/configs", m.config.BatchUpdate)
		auth.PUT("/configs/:id", m.config.Update)
		auth.DELETE("/configs/:id", m.config.Delete)
		auth.POST("/configs/refresh", m.config.Refresh)

		// 租户管理（平台级：菜单/接口仅存在于平台租户模板，普通租户无权限访问）。
		// 单租户模式（tenancy.enabled=false / TENANCY_ENABLED=false）下不注册这些路由。
		if app.Cfg.Tenancy.Enabled {
			auth.GET("/tenants", m.tenant.List)
			auth.POST("/tenants", m.tenant.Create)
			auth.GET("/tenants/:id", m.tenant.GetByID)
			auth.PUT("/tenants/:id", m.tenant.Update)
			auth.DELETE("/tenants/:id", m.tenant.Delete)
			// 平台给租户分配“菜单/模块”白名单（强制收敛租户菜单库，见 TenantService.AssignTenantMenus）
			auth.GET("/tenants/:id/menus", m.tenant.Menus)
			auth.PUT("/tenants/:id/menus", m.tenant.AssignMenus)
		}
	}
}
