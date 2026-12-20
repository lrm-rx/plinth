package task

// ManagerConfig 保存创建一个 Manager 所需的全部配置。
type ManagerConfig struct {
	RedisAddr     string
	RedisPassword string
	RedisDB       int
	Concurrency   int
	Queues        []string
	// ErrorHandler 在任务最终失败（重试耗尽）时被调用；若为 nil，错误会直接打印到 stdout。
	// 可在此注入 app.Log，把失败记录接入 zap 日志系统。
	ErrorHandler func(taskType string, err error)
}

// Manager 聚合了任务客户端、Worker 与 Scheduler 三个实例，
// 作为本包的统一入口：业务层先创建 Manager，再按需启动/停止其中的组件。
type Manager struct {
	Client    *Client
	Worker    *Worker
	Scheduler *Scheduler
}

// NewManager 按配置创建 Manager，并初始化 Client、Worker、Scheduler 三个组件。
func NewManager(cfg ManagerConfig) *Manager {
	queues := make(map[string]int)
	if len(cfg.Queues) == 0 {
		cfg.Queues = []string{"default"}
	}
	// Asynq 用“队列名 → 权重”表示队列优先级：权重越大，Worker 越优先消费该队列中的任务。
	// 这里让 Queues 中越靠前的队列权重越高，即按声明顺序决定优先级。
	for i, q := range cfg.Queues {
		queues[q] = len(cfg.Queues) - i
	}

	return &Manager{
		Client:    NewClient(cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB),
		Worker:    NewWorker(cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB, cfg.Concurrency, queues, cfg.ErrorHandler),
		Scheduler: NewScheduler(cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB),
	}
}

// Close 关闭任务客户端，释放其 Redis 连接。
// 注意：Worker 与 Scheduler 是阻塞运行的组件，需分别调用各自的 Stop 关闭。
func (m *Manager) Close() {
	if m.Client != nil {
		_ = m.Client.Close()
	}
}
