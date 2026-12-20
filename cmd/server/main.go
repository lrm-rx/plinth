package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/fx"
	"gorm.io/gorm"

	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/module/admin"
	"github.com/lrm-rx/plinth/internal/module/api"
	"github.com/lrm-rx/plinth/internal/pkg/setting"
	"github.com/lrm-rx/plinth/internal/repository"
	"github.com/lrm-rx/plinth/internal/server"
)

// @title           Plinth Admin API
// @version         1.0
// @description     模块化 Go 后台管理框架：多租户、RBAC（Casbin）、操作审计、任务队列、文件上传。
// @description     认证方式：先调用 POST /admin/login 获取 token（access token），在右上角 Authorize 中填写 "Bearer {token}"。
// @description     业务响应统一为 {code, message, data}，code=0 表示成功；HTTP 状态码与业务码相互独立。
// @BasePath        /
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description 填入 "Bearer {accessToken}"
func main() {
	cfgFile := flag.String("config", "", "config file path")
	flag.Parse()

	// 前置装配（在 fx 容器之外）：配置 → 时区 → 日志，
	// 为后续所有 fx 构造器提供 app.Cfg / app.Log。
	if err := app.Load(*cfgFile); err != nil {
		panic(fmt.Sprintf("load app failed: %v", err))
	}

	// fx.Run 会阻塞到收到 SIGINT/SIGTERM，随后按注册的逆序执行
	// 各 OnStop 钩子完成优雅关闭。
	fx.New(
		app.Core(),               // 基础设施：数据库/Redis/Casbin/缓存/存储/任务管理器
		repository.Module(),      // 仓储层（供业务模块注入）
		server.EngineModule(),    // 基础引擎（挂载全局中间件）；业务模块自行注册路由
		admin.Module(),           // 后台管理模块
		api.Module(),             // 对外 API 模块
		fx.Invoke(initialize),    // 迁移表结构、写入种子数据、预热系统配置
		fx.Invoke(runHTTPServer), // 以 fx 生命周期启动 / 优雅关闭 HTTP 服务
	).Run()
}

// initialize 迁移数据表并初始化基础数据。参数 *gorm.DB 仅用于让 fx
// 保证“数据库已装配完成”才执行本函数（此时 app.DB 全局句柄也已就绪）。
func initialize(*gorm.DB) error {
	if err := app.AutoMigrate(); err != nil {
		return fmt.Errorf("auto migrate failed: %w", err)
	}
	app.Log.Info("database migrated")

	if err := app.SeedData(); err != nil {
		return fmt.Errorf("seed data: %w", err)
	}

	// 预热系统配置：把默认配置写入 DB 并刷新缓存。
	if err := setting.Init(context.Background()); err != nil {
		return fmt.Errorf("init settings: %w", err)
	}
	return nil
}

// runHTTPServer 把 HTTP 服务挂到 fx 生命周期上：
// OnStart 在后台 goroutine 里监听端口（不阻塞 fx 启动过程）；
// OnStop 用带 10 秒超时的 context 优雅关闭，等待在途请求处理完。
func runHTTPServer(lc fx.Lifecycle, engine *gin.Engine) {
	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", app.Cfg.Server.Port),
		Handler: engine,
	}

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			app.Log.Infof("server starting at %s", srv.Addr)
			go func() {
				if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					app.Log.Fatalf("server run failed: %v", err)
				}
			}()
			return nil
		},
		OnStop: func(context.Context) error {
			app.Log.Info("shutting down server...")
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return srv.Shutdown(shutdownCtx)
		},
	})
}
