package app

import (
	"context"

	"github.com/lrm-rx/plinth/internal/pkg/task"
	"go.uber.org/fx"
)

// TaskMgr 是全局异步任务管理器（队列基于 Redis），业务代码通过它注册
// 任务处理函数并派发任务。
var TaskMgr *task.Manager

// NewTaskManager 根据配置创建全局任务管理器并回填 TaskMgr 句柄；
// 任务队列依赖 Redis 连接参数，但 Manager 内部自己持有 Redis 客户端，
// 因此这里只依赖配置、不依赖 *redis.Client。
// 应用关闭时顺带关闭任务客户端，释放其 Redis 连接。
func NewTaskManager(lc fx.Lifecycle) *task.Manager {
	mgr := task.NewManager(task.ManagerConfig{
		RedisAddr:     Cfg.Redis.Addr(),
		RedisPassword: Cfg.Redis.Password,
		RedisDB:       Cfg.Redis.DB,
		Concurrency:   Cfg.Task.Concurrency,
		Queues:        Cfg.Task.Queues,
		// 任务执行失败时的统一回调：此处只负责记录错误日志。
		ErrorHandler: func(taskType string, err error) {
			Log.Errorw("task failed", "type", taskType, "err", err)
		},
	})
	TaskMgr = mgr

	lc.Append(fx.Hook{
		OnStop: func(_ context.Context) error {
			// 只关闭投递客户端；Worker/Scheduler 属阻塞组件，
			// 由各自进程的 fx 钩子负责 Stop。
			mgr.Close()
			return nil
		},
	})

	Log.Info("task manager initialized")
	return mgr
}
