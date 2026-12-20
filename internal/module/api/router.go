package api

import (
	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/module/api/handler"
)

// Router 是 API 模块的路由载体：持有各 HTTP 处理器（由 fx 注入），
// 通过 Name 声明路由前缀、RegisterRoutes 注册全部路由，满足 server.Module 接口。
type Router struct {
	health  *handler.HealthHandler
	config  *handler.ConfigHandler
	upload  *handler.UploadHandler
	tenants *handler.TenantOptionsHandler
}

// NewRouter 由 fx 注入本模块的处理器，构造路由载体。
func NewRouter(
	health *handler.HealthHandler,
	config *handler.ConfigHandler,
	upload *handler.UploadHandler,
	tenants *handler.TenantOptionsHandler,
) *Router {
	return &Router{health: health, config: config, upload: upload, tenants: tenants}
}

func (m *Router) Name() string {
	return "api"
}

func (m *Router) RegisterRoutes(rg *gin.RouterGroup) {
	// rg 已由 server 模块挂到 /api 前缀下，因此这里注册的
	// 实际对外路径分别为 /api/health、/api/configs/public、/api/upload、/api/tenants。
	rg.GET("/health", m.health.Health)
	rg.GET("/configs/public", m.config.Public)
	rg.POST("/upload", m.upload.Upload)
	rg.GET("/tenants", m.tenants.Options)
}
