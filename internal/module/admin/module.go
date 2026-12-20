// Package admin 是“后台管理”业务模块：以 fx 模块方式装配服务/处理器，
// 并把路由载体 Router 注册到共享的 Gin 引擎（见 registerRoutes）。
package admin

import (
	"github.com/gin-gonic/gin"
	"go.uber.org/fx"

	"github.com/lrm-rx/plinth/internal/module/admin/handler"
	"github.com/lrm-rx/plinth/internal/module/admin/service"
	"github.com/lrm-rx/plinth/internal/server"
)

// Module 返回后台管理模块的 fx 装配项。依赖链为：
// 仓储（由 repository.Module 统一提供）→ 服务 → 处理器 → 路由载体 Router，
// 最后通过 fx.Invoke 把 Router 注册到共享引擎的 "/admin" 分组。
//
// 新增“业务模块”时可仿照本文件与 internal/module/api：
// 在新模块包内提供 service/handler 构造函数、Router 路由载体，
// 并用 fx.Invoke 调用 server.RegisterModule 注册即可。
func Module() fx.Option {
	return fx.Module("admin",
		fx.Provide(
			service.NewAuthService,
			service.NewUserService,
			service.NewRoleService,
			service.NewMenuService,
			service.NewAPIService,
			service.NewOperationLogService,
			service.NewConfigService,
			service.NewTenantService,
			service.NewDashboardService,
		),
		fx.Provide(
			handler.NewAuthHandler,
			handler.NewCaptchaHandler,
			handler.NewUserHandler,
			handler.NewRoleHandler,
			handler.NewMenuHandler,
			handler.NewAPIHandler,
			handler.NewOperationLogHandler,
			handler.NewConfigHandler,
			handler.NewTenantHandler,
			handler.NewDashboardHandler,
		),
		fx.Provide(NewRouter),
		fx.Invoke(registerRoutes),
	)
}

// registerRoutes 把本模块的路由载体挂到引擎上；engine 与 Router
// （连同其依赖的服务/处理器链）都由 fx 注入。
func registerRoutes(engine *gin.Engine, router *Router) {
	server.RegisterModule(engine, router)
}
