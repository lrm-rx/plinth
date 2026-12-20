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
		app.Core(),              // 基础设施：数据库/Redis/任务管理器等
		fx.Invoke(runScheduler), // 注册定时任务并把 Scheduler 挂到 fx 生命周期上
	).Run()
}

// runScheduler 注册定时任务（声明每个 cron 任务的执行周期及要投递的任务），
// 并在 fx 生命周期上启动/优雅停止调度器。
func runScheduler(lc fx.Lifecycle, mgr *task.Manager) {
	tasks.RegisterCronJobs(mgr.Scheduler)
	app.Log.Info("cron jobs registered")

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			app.Log.Info("scheduler started")
			// 务必只部署一个调度器实例：asynq.Scheduler 没有 leader 选举机制，
			// 若同时运行 N 个实例，每个 cron 任务都会被重复入队 N 次。作为兜底，
			// cron 任务在注册时都带有 Unique TTL 约束，可抵御意外出现的重复实例。
			go func() {
				if err := mgr.Scheduler.Start(); err != nil {
					app.Log.Errorf("scheduler start failed: %v", err)
				}
			}()
			return nil
		},
		OnStop: func(context.Context) error {
			app.Log.Info("shutting down scheduler...")
			mgr.Scheduler.Stop()
			app.Log.Info("scheduler stopped")
			return nil
		},
	})
}
