// Package api 是“对外 API”业务模块（无需管理端登录即可访问的公开接口）：
// 以 fx 模块方式装配处理器，并把路由载体 Router 注册到共享的 Gin 引擎。
package api

import (
	"github.com/gin-gonic/gin"
	"go.uber.org/fx"

	"github.com/lrm-rx/plinth/internal/module/api/handler"
	"github.com/lrm-rx/plinth/internal/server"
)

// Module 返回对外 API 模块的 fx 装配项：
// 提供健康检查/公开配置/文件上传三个处理器，并注册到 "/api" 分组。
// 上传处理器依赖 app.Core 提供的本地存储；公开配置处理器依赖
// repository.Module 提供的系统配置仓储。
func Module() fx.Option {
	return fx.Module("api",
		fx.Provide(
			handler.NewHealthHandler,
			handler.NewConfigHandler,
			handler.NewUploadHandler,
			handler.NewTenantOptionsHandler,
		),
		fx.Provide(NewRouter),
		fx.Invoke(registerRoutes),
	)
}

// registerRoutes 把本模块的路由载体挂到引擎上（engine 与 Router 由 fx 注入）。
func registerRoutes(engine *gin.Engine, router *Router) {
	server.RegisterModule(engine, router)
}
