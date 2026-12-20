package task

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
)

// CronTask 描述一条由 cron 表达式驱动的定时任务。
type CronTask struct {
	Cron     string        // cron 表达式：5 段标准格式（分 时 日 月 周），如 "0 2 * * *"；也支持 "@every 5m" 等快捷写法
	TypeName string        // 任务类型名，需与 Worker.Handle 注册的类型对应
	Payload  interface{}   // 任务负载，投递前会经 json.Marshal 序列化
	Queue    string        // 目标队列（可选，为空时使用默认队列 "default"）
	Unique   time.Duration // 若大于 0，在此 TTL 内对重复投递去重（建议小于 cron 间隔，避免覆盖定时周期）
}

// Scheduler 封装 asynq.Scheduler，用于按 cron 表达式定时投递任务。
//
// 注意：asynq.Scheduler 不进行主节点选举——若同时在 N 个进程里运行，
// 每个 cron 任务会被重复投递 N 次。因此线上应且只应部署一个 Scheduler 实例
// （见 cmd/scheduler）。作为兜底，可给每个 CronTask 配置 Unique TTL，
// 使意外启动的第二个实例造成的重复投递被 Redis 去重。
type Scheduler struct {
	scheduler *asynq.Scheduler
}

// NewScheduler 按 Redis 连接信息创建调度器实例。
func NewScheduler(redisAddr, password string, db int) *Scheduler {
	s := asynq.NewScheduler(
		asynq.RedisClientOpt{
			Addr:     redisAddr,
			Password: password,
			DB:       db,
		},
		// Location 取进程级的 time.Local（由 app.InitTimezone 设置），
		// 使 DailyAt(2,0) 这类 cron 表达式按配置的时区触发，而不是 asynq 默认的 UTC。
		&asynq.SchedulerOpts{Location: time.Local},
	)
	return &Scheduler{scheduler: s}
}

// Register 将一条定时任务注册进调度器，返回 asynq 分配的条目 ID（entryID）。
// 注册本身不启动调度，须在调用 Start 之后才会按 cron 定时投递。
func (s *Scheduler) Register(ct CronTask) (string, error) {
	data, err := json.Marshal(ct.Payload)
	if err != nil {
		return "", fmt.Errorf("marshal cron task payload: %w", err)
	}
	task := asynq.NewTask(ct.TypeName, data)

	var opts []asynq.Option
	if ct.Queue != "" {
		opts = append(opts, asynq.Queue(ct.Queue))
	}
	if ct.Unique > 0 {
		opts = append(opts, asynq.Unique(ct.Unique))
	}

	entryID, err := s.scheduler.Register(ct.Cron, task, opts...)
	if err != nil {
		return "", fmt.Errorf("register cron task [%s]: %w", ct.TypeName, err)
	}
	return entryID, nil
}

// Start 启动调度器并阻塞运行，直到进程退出或调用 Stop。
func (s *Scheduler) Start() error {
	return s.scheduler.Start()
}

// Stop 关闭调度器，停止后续的定时投递。
func (s *Scheduler) Stop() {
	s.scheduler.Shutdown()
}
