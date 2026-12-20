package app

import (
	"context"
	"fmt"

	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"
)

// Redis 是全局 Redis 客户端，初始化完成后各业务模块直接使用。
var Redis *redis.Client

// NewRedis 创建 Redis 客户端并回填全局 Redis 句柄，同时把“带前缀的 Redis 存储”
// 注册成全局缓存仓库（cache.InitStore），业务缓存统一走它。
// 创建时会先 Ping 一次确认连通，避免带着不可用的 Redis 继续启动。
func NewRedis(lc fx.Lifecycle) (*redis.Client, error) {
	cfg := Cfg.Redis

	client := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr(),
		Password: cfg.Password,
		DB:       cfg.DB,
	})

	// 启动时先 Ping 一次确认连通；连不上立即返回错误，避免带着不可用的 Redis 继续启动。
	if err := client.Ping(context.Background()).Err(); err != nil {
		return nil, fmt.Errorf("connect redis failed: %w", err)
	}

	Redis = client
	cache.InitStore(cache.NewRedisStore(client, cfg.KeyPrefix))

	// 应用关闭时关闭 Redis 连接。
	lc.Append(fx.Hook{
		OnStop: func(_ context.Context) error {
			return client.Close()
		},
	})

	return client, nil
}
