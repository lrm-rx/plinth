package cache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisStore 使用 go-redis 实现 Store 接口（接口定义见 store.go）。
// 所有 key 都会自动加上构造时指定的前缀（prefix），用于隔离不同业务/环境。
type RedisStore struct {
	client *redis.Client
	prefix string
}

func NewRedisStore(client *redis.Client, prefix string) *RedisStore {
	return &RedisStore{client: client, prefix: prefix}
}

// ctx 统一返回 context.Background()：缓存操作不依赖 HTTP 请求上下文，都在后台执行。
func (s *RedisStore) ctx() context.Context {
	return context.Background()
}

// key 把“逻辑 key”（如 perm:user:1）拼上前缀，得到 Redis 中真正存储的 key。
func (s *RedisStore) key(k string) string {
	return s.prefix + k
}

// ── 字符串 ──
// 说明：key 不存在时 Get 会返回 redis.Nil 错误，上层代码统一把它当作“未命中”。

func (s *RedisStore) Get(key string) (string, error) {
	return s.client.Get(s.ctx(), s.key(key)).Result()
}

func (s *RedisStore) Set(key string, value string, expiration time.Duration) error {
	return s.client.Set(s.ctx(), s.key(key), value, expiration).Err()
}

func (s *RedisStore) SetNX(key string, value string, expiration time.Duration) (bool, error) {
	return s.client.SetNX(s.ctx(), s.key(key), value, expiration).Result()
}

// DelIfEquals 用 Lua 脚本原子执行「值相等才删除」，保证释放锁的进程持有该锁。
func (s *RedisStore) DelIfEquals(key string, value string) (bool, error) {
	script := `
if redis.call('get', KEYS[1]) == ARGV[1] then
    return redis.call('del', KEYS[1])
end
return 0`
	n, err := s.client.Eval(s.ctx(), script, []string{s.key(key)}, value).Int64()
	return n == 1, err
}

func (s *RedisStore) Del(key string) error {
	return s.client.Del(s.ctx(), s.key(key)).Err()
}

func (s *RedisStore) Exists(key string) (bool, error) {
	n, err := s.client.Exists(s.ctx(), s.key(key)).Result()
	return n > 0, err
}

func (s *RedisStore) Incr(key string) (int64, error) {
	return s.client.Incr(s.ctx(), s.key(key)).Result()
}

func (s *RedisStore) Decr(key string) (int64, error) {
	return s.client.Decr(s.ctx(), s.key(key)).Result()
}

func (s *RedisStore) Expire(key string, expiration time.Duration) error {
	return s.client.Expire(s.ctx(), s.key(key), expiration).Err()
}

func (s *RedisStore) TTL(key string) (time.Duration, error) {
	return s.client.TTL(s.ctx(), s.key(key)).Result()
}

// Scan 按模式遍历 key：基于游标分批扫描（而非 KEYS，避免阻塞 Redis）。
// 返回的 key 会统一剥掉前缀，与 Get/Set 等方法使用的“无前缀逻辑 key”保持一致。
func (s *RedisStore) Scan(pattern string) ([]string, error) {
	ctx := s.ctx()
	var keys []string
	prefixLen := len(s.prefix)
	iter := s.client.Scan(ctx, 0, s.key(pattern), 100).Iterator()
	for iter.Next(ctx) {
		raw := iter.Val()
		// Redis 返回的是带前缀的完整 key，这里截掉前缀再返回。
		if len(raw) > prefixLen {
			raw = raw[prefixLen:]
		}
		keys = append(keys, raw)
	}
	if err := iter.Err(); err != nil {
		return nil, err
	}
	return keys, nil
}

// ── 哈希 ──
// 说明：HSet 既可传 field/value 成对参数，也可直接传 map 批量写入（供 RebuildConfigCache 使用）。

func (s *RedisStore) HGet(key, field string) (string, error) {
	return s.client.HGet(s.ctx(), s.key(key), field).Result()
}

func (s *RedisStore) HSet(key string, values ...interface{}) error {
	return s.client.HSet(s.ctx(), s.key(key), values...).Err()
}

func (s *RedisStore) HDel(key string, fields ...string) error {
	return s.client.HDel(s.ctx(), s.key(key), fields...).Err()
}

func (s *RedisStore) HGetAll(key string) (map[string]string, error) {
	return s.client.HGetAll(s.ctx(), s.key(key)).Result()
}

func (s *RedisStore) HExists(key, field string) (bool, error) {
	return s.client.HExists(s.ctx(), s.key(key), field).Result()
}

func (s *RedisStore) HIncrBy(key, field string, incr int64) (int64, error) {
	return s.client.HIncrBy(s.ctx(), s.key(key), field, incr).Result()
}

func (s *RedisStore) HKeys(key string) ([]string, error) {
	return s.client.HKeys(s.ctx(), s.key(key)).Result()
}

func (s *RedisStore) HLen(key string) (int64, error) {
	return s.client.HLen(s.ctx(), s.key(key)).Result()
}

func (s *RedisStore) HMGet(key string, fields ...string) ([]interface{}, error) {
	return s.client.HMGet(s.ctx(), s.key(key), fields...).Result()
}

// ── 列表 ──

func (s *RedisStore) LPush(key string, values ...interface{}) (int64, error) {
	return s.client.LPush(s.ctx(), s.key(key), values...).Result()
}

func (s *RedisStore) RPush(key string, values ...interface{}) (int64, error) {
	return s.client.RPush(s.ctx(), s.key(key), values...).Result()
}

func (s *RedisStore) LPop(key string) (string, error) {
	return s.client.LPop(s.ctx(), s.key(key)).Result()
}

func (s *RedisStore) RPop(key string) (string, error) {
	return s.client.RPop(s.ctx(), s.key(key)).Result()
}

func (s *RedisStore) LRange(key string, start, stop int64) ([]string, error) {
	return s.client.LRange(s.ctx(), s.key(key), start, stop).Result()
}

func (s *RedisStore) LLen(key string) (int64, error) {
	return s.client.LLen(s.ctx(), s.key(key)).Result()
}

func (s *RedisStore) LRem(key string, count int64, value interface{}) (int64, error) {
	return s.client.LRem(s.ctx(), s.key(key), count, value).Result()
}

func (s *RedisStore) LIndex(key string, index int64) (string, error) {
	return s.client.LIndex(s.ctx(), s.key(key), index).Result()
}

func (s *RedisStore) LTrim(key string, start, stop int64) error {
	return s.client.LTrim(s.ctx(), s.key(key), start, stop).Err()
}

// ── 集合 ──

func (s *RedisStore) SAdd(key string, members ...interface{}) (int64, error) {
	return s.client.SAdd(s.ctx(), s.key(key), members...).Result()
}

func (s *RedisStore) SRem(key string, members ...interface{}) (int64, error) {
	return s.client.SRem(s.ctx(), s.key(key), members...).Result()
}

func (s *RedisStore) SMembers(key string) ([]string, error) {
	return s.client.SMembers(s.ctx(), s.key(key)).Result()
}

func (s *RedisStore) SIsMember(key string, member interface{}) (bool, error) {
	return s.client.SIsMember(s.ctx(), s.key(key), member).Result()
}

func (s *RedisStore) SCard(key string) (int64, error) {
	return s.client.SCard(s.ctx(), s.key(key)).Result()
}
