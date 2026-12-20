// Package server 负责提供 Gin 引擎与“业务模块 → 路由分组”的装配入口。
//
// 装配过程由 fx 驱动：
//   - 本包的 EngineModule 提供挂载了基础中间件的 *gin.Engine；
//   - 每个业务模块（admin/api/…）在各自 Module() 里 fx.Provide 出
//     路由载体（实现本包 Module 接口），并通过 fx.Invoke 调用
//     server.RegisterModule 把路由挂到 "/模块名" 分组下。
//
// 新增业务模块时，只需实现 Module 并在模块包内提供 fx 选项、在主程序
// 装配列表中加入该模块即可，无需改动本包与其它模块。
package server

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	_ "github.com/lrm-rx/plinth/docs"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/middleware"
	swaggerfiles "github.com/swaggo/files"
	ginswagger "github.com/swaggo/gin-swagger"
	"go.uber.org/fx"
)

// Module 是后端业务模块的路由载体接口：每个模块通过 Name 声明自己的路由前缀，
// 并在 RegisterRoutes 里注册该前缀下的全部路由。
type Module interface {
	Name() string
	RegisterRoutes(rg *gin.RouterGroup)
}

// NewEngine 创建 Gin 引擎并挂载基础中间件（不注册任何业务路由）：
// Recovery 负责捕获 panic 防止进程崩溃，Cors 处理跨域，Logger 记录请求日志。
// 业务模块的路由在各自模块的 fx.Invoke 中注册到该引擎上。
func NewEngine() (*gin.Engine, error) {
	gin.SetMode(app.Cfg.Server.Mode)

	// gin.New() 不会附带默认中间件，这里按需显式挂载。
	r := gin.New()

	// 只采信显式配置的代理传来的 X-Forwarded-For / X-Real-IP。
	// gin 默认信任任意代理：不收紧的话，客户端伪造请求头即可伪造 ClientIP，
	// 从而绕过按 IP 的登录/验证码限流，并污染审计日志里的来源 IP。
	// 未配置 trusted_proxies 表示直连部署，ClientIP 取 TCP 对端地址（最安全）。
	proxies := app.Cfg.Server.TrustedProxies
	if len(proxies) == 0 {
		proxies = nil
	}
	if err := r.SetTrustedProxies(proxies); err != nil {
		return nil, fmt.Errorf("set trusted proxies failed: %w", err)
	}

	r.Use(gin.Recovery())
	r.Use(middleware.Cors())
	r.Use(middleware.Logger())

	// Swagger UI：/swagger/index.html（OpenAPI 规范由 swag init 生成到 docs/）。
	// 该路由与业务路由一样挂在公开路径下；不需要时可在网关层屏蔽 /swagger。
	r.GET("/swagger/*any", ginswagger.WrapHandler(swaggerfiles.Handler))

	// 本地上传文件的只读访问。仅当 public_url 是站点内路径时注册，
	// 外部 CDN 域名由静态资源服务器负责；gin.Dir(..., false) 禁用目录列表。
	if publicURL := strings.TrimRight(strings.TrimSpace(app.Cfg.Storage.PublicURL), "/"); strings.HasPrefix(publicURL, "/") && publicURL != "" {
		r.StaticFS(publicURL, gin.Dir(app.Cfg.Storage.Directory, false))
	}
	return r, nil
}

// RegisterModule 把业务模块 m 注册到引擎的 "/模块名" 路由分组下，
// 并打印一行注册日志。服务器只对外暴露 API 路由；后台管理页面是
// 单独构建和托管的（例如通过 npm run dev 或任意静态文件服务器）。
func RegisterModule(engine *gin.Engine, m Module) {
	group := engine.Group("/" + m.Name())
	m.RegisterRoutes(group)
	app.Log.Infof("module [%s] registered at /%s", m.Name(), m.Name())
}

// EngineModule 提供 *gin.Engine（仅基础中间件，不含业务路由）。
// 供 server 进程组合进 fx 容器后，再由各业务模块与 HTTP 生命周期钩子消费。
func EngineModule() fx.Option {
	return fx.Module("router",
		fx.Provide(NewEngine),
	)
}
