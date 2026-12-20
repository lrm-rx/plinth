package main

import (
	"context"
	"flag"
	"fmt"

	"go.uber.org/fx"

	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/pkg/task"
	"github.com/lrm-rx/plinth/internal/tasks"
)

func main() {
	cfgFile := flag.String("config", "", "config file path")
	flag.Parse()

	// 前置装配（在 fx 容器之外）：配置 → 时区 → 日志。
	if err := app.Load(*cfgFile); err != nil {
		panic(fmt.Sprintf("load app failed: %v", err))
	}

	// fx.Run 阻塞至收到 SIGINT/SIGTERM，随后逆序执行 OnStop 钩子优雅退出。
	fx.New(
		app.Core(),           // 基础设施：数据库/Redis/任务管理器等（与旧 app.Init 的装配一致）
		fx.Invoke(runWorker), // 注册任务处理器并把 Worker 挂到 fx 生命周期上
	).Run()
}

// runWorker 注册任务处理器（把任务类型绑定到对应的处理函数），
// 并在 fx 生命周期上启动/优雅停止 Worker。
func runWorker(lc fx.Lifecycle, mgr *task.Manager) {
	tasks.RegisterHandlers(mgr.Worker)
	app.Log.Info("task handlers registered")

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			app.Log.Info("worker started, waiting for tasks...")
			// 可以放心地部署多个 worker 实例——Redis 会把任务负载均衡地
			// 分发给所有正在运行的 worker（周期任务由 cmd/scheduler 负责）。
			go func() {
				if err := mgr.Worker.Start(); err != nil {
					app.Log.Errorf("worker start failed: %v", err)
				}
			}()
			return nil
		},
		OnStop: func(context.Context) error {
			app.Log.Info("shutting down worker...")
			// Stop 会停止拉取新任务，并等待当前正在执行的任务处理完毕。
			mgr.Worker.Stop()
			app.Log.Info("worker stopped")
			return nil
		},
	})
}
