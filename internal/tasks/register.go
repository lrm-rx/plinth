// Package tasks 集中声明后台异步任务与定时任务的类型、负载结构，
// 并提供把处理器注册到 worker / 调度器的入口（RegisterHandlers/RegisterCronJobs）。
package tasks

import (
	"time"

	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/pkg/task"
	"github.com/lrm-rx/plinth/internal/pkg/utils"
)

// RegisterHandlers 在 worker 上注册全部任务处理器（即把任务类型与其处理函数绑定）。
func RegisterHandlers(w *task.Worker) {
	w.Handle(TypeEmailSend, HandleEmailSend)
	w.Handle(TypeCleanup, HandleCleanup)
}

// RegisterCronJobs 在调度器上注册全部定时（周期）任务。
func RegisterCronJobs(s *task.Scheduler) {
	// 需要定时执行的 CronTask 都集中声明在这里，由调度器按周期入队。
	jobs := []task.CronTask{
		// 每天凌晨 2:00 执行一次日志清理。Unique TTL（小于 24 小时）会对
		// 入队操作去重：即使误启动了第二个调度器实例，清理任务也不会执行两次。
		{
			Cron:     utils.DailyAt(2, 0),
			TypeName: TypeCleanup,
			Payload:  nil,
			Queue:    "low",
			Unique:   23 * time.Hour,
		},
	}
	// 单个任务注册失败只记录日志、不中断启动，其余任务照常注册。
	for _, job := range jobs {
		if _, err := s.Register(job); err != nil {
			app.Log.Errorf("register cron job [%s] failed: %v", job.TypeName, err)
		}
	}
}
