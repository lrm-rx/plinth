// Package task 基于 Asynq 封装异步任务体系：Client 负责把任务投递进 Redis 队列，
// Worker 负责取出并执行任务，Scheduler 负责按 cron 表达式定时投递任务。
package task

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
)

// Client 封装 asynq.Client，是任务的生产者：负责把任务投递（enqueue）到
// Redis 队列中，等待 Worker 取走执行。
type Client struct {
	client *asynq.Client
}

// NewClient 按 Redis 连接信息（地址、密码、库号）创建任务客户端；
// 使用完毕后应调用 Close() 释放底层连接。
func NewClient(redisAddr, password string, db int) *Client {
	client := asynq.NewClient(asynq.RedisClientOpt{
		Addr:     redisAddr,
		Password: password,
		DB:       db,
	})
	return &Client{client: client}
}

func (c *Client) Close() error {
	return c.client.Close()
}

// Enqueue 将一个任务投递到默认队列，交由 Worker 尽快处理。
// payload 会先经 json.Marshal 序列化为字节作为任务负载，消费端 HandlerFunc 收到的 []byte 即该负载。
func (c *Client) Enqueue(typeName string, payload interface{}, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal task payload: %w", err)
	}
	task := asynq.NewTask(typeName, data)
	return c.client.Enqueue(task, opts...)
}

// EnqueueDelay 投递任务并指定延迟：任务将在 delay 时长过后才被 Worker 取走执行。
func (c *Client) EnqueueDelay(typeName string, payload interface{}, delay time.Duration, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	opts = append(opts, asynq.ProcessIn(delay))
	return c.Enqueue(typeName, payload, opts...)
}

// EnqueueAt 投递任务并指定最早执行时刻：任务将在 at 之后才被 Worker 取走执行。
func (c *Client) EnqueueAt(typeName string, payload interface{}, at time.Time, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	opts = append(opts, asynq.ProcessAt(at))
	return c.Enqueue(typeName, payload, opts...)
}

// EnqueueUnique 投递带去重的任务：在 uniqueTTL 时间段内，类型与负载都相同的任务只会保留一份，避免重复投递。
func (c *Client) EnqueueUnique(typeName string, payload interface{}, uniqueTTL time.Duration, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	opts = append(opts, asynq.Unique(uniqueTTL))
	return c.Enqueue(typeName, payload, opts...)
}

// EnqueueToQueue 将任务投递到指定名称的队列（如 "critical"），便于按队列隔离或分级消费。
func (c *Client) EnqueueToQueue(typeName string, payload interface{}, queue string, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	opts = append(opts, asynq.Queue(queue))
	return c.Enqueue(typeName, payload, opts...)
}
