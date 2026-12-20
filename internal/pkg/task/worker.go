package task

import (
	"context"
	"fmt"

	"github.com/hibiken/asynq"
)

// HandlerFunc 是任务处理器的函数签名：ctx 用于控制超时与取消，payload 是任务负载的原始字节，
// 处理器需自行按约定的 JSON 结构将其反序列化。
type HandlerFunc func(ctx context.Context, payload []byte) error

// Worker 封装 asynq.Server，是任务的消费者：从 Redis 队列拉取任务，
// 再按任务类型分发到对应的已注册处理器执行。
type Worker struct {
	server   *asynq.Server
	mux      *asynq.ServeMux
	handlers map[string]HandlerFunc
}

// NewWorker 创建任务的消费端（Worker）：concurrency 为并发处理任务数，
// queues 为“队列名 → 优先级权重”的映射（权重越大消费越优先），
// errHandler 负责记录最终失败的任务，为空时退化为打印到标准输出。
func NewWorker(redisAddr, password string, db int, concurrency int, queues map[string]int, errHandler func(taskType string, err error)) *Worker {
	if concurrency <= 0 {
		concurrency = 10
	}
	if len(queues) == 0 {
		queues = map[string]int{"default": 1}
	}
	if errHandler == nil {
		errHandler = func(taskType string, err error) {
			fmt.Printf("[task error] type=%s err=%v\n", taskType, err)
		}
	}

	srv := asynq.NewServer(
		asynq.RedisClientOpt{
			Addr:     redisAddr,
			Password: password,
			DB:       db,
		},
		asynq.Config{
			Concurrency: concurrency,
			Queues:      queues,
			ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, task *asynq.Task, err error) {
				errHandler(task.Type(), err)
			}),
		},
	)

	return &Worker{
		server:   srv,
		mux:      asynq.NewServeMux(),
		handlers: make(map[string]HandlerFunc),
	}
}

// Handle 为指定任务类型注册处理器；Worker 取出任务后按类型分发到对应处理器。
// typeName 须与投递端（Client.Enqueue）及定时任务（CronTask.TypeName）使用的类型名保持一致。
func (w *Worker) Handle(typeName string, handler HandlerFunc) {
	w.handlers[typeName] = handler
	w.mux.HandleFunc(typeName, func(ctx context.Context, t *asynq.Task) error {
		return handler(ctx, t.Payload())
	})
}

// Start 启动 Worker 并阻塞运行，直到进程退出或调用 Stop。
func (w *Worker) Start() error {
	return w.server.Start(w.mux)
}

// Stop 优雅地关闭 Worker：停止接收新任务，并等待已开始的任务处理完毕。
func (w *Worker) Stop() {
	w.server.Stop()
	w.server.Shutdown()
}
