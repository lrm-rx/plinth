package cache

import "time"

// Store 定义了一个通用的缓存存储接口（方法对应 Redis 常用命令）。
// 业务代码只依赖该接口而非 go-redis，因此可以随时替换底层实现
// （例如换成内存缓存，或在 Redis 外层再包一层本地缓存做多级缓存），
// 或在测试中注入其它实现，业务代码无需任何改动。
type Store interface {
	// ── 字符串 ──
	Get(key string) (string, error)
	Set(key string, value string, expiration time.Duration) error
	// SetNX 仅在 key 不存在时写入并返回 true（原子 SET NX EX），用于分布式锁。
	SetNX(key string, value string, expiration time.Duration) (bool, error)
	// DelIfEquals 仅当 key 当前值等于 value 时删除并返回 true（原子 CAS 删除），
	// 用于安全释放分布式锁，避免误删他人重新持有的锁。
	DelIfEquals(key string, value string) (bool, error)
	Del(key string) error
	Exists(key string) (bool, error)
	Incr(key string) (int64, error)
	Decr(key string) (int64, error)
	Expire(key string, expiration time.Duration) error
	TTL(key string) (time.Duration, error)
	Scan(pattern string) ([]string, error)

	// ── 哈希 ──
	HGet(key, field string) (string, error)
	HSet(key string, values ...interface{}) error
	HDel(key string, fields ...string) error
	HGetAll(key string) (map[string]string, error)
	HExists(key, field string) (bool, error)
	HIncrBy(key, field string, incr int64) (int64, error)
	HKeys(key string) ([]string, error)
	HLen(key string) (int64, error)
	HMGet(key string, fields ...string) ([]interface{}, error)

	// ── 列表 ──
	LPush(key string, values ...interface{}) (int64, error)
	RPush(key string, values ...interface{}) (int64, error)
	LPop(key string) (string, error)
	RPop(key string) (string, error)
	LRange(key string, start, stop int64) ([]string, error)
	LLen(key string) (int64, error)
	LRem(key string, count int64, value interface{}) (int64, error)
	LIndex(key string, index int64) (string, error)
	LTrim(key string, start, stop int64) error

	// ── 集合 ──
	SAdd(key string, members ...interface{}) (int64, error)
	SRem(key string, members ...interface{}) (int64, error)
	SMembers(key string) ([]string, error)
	SIsMember(key string, member interface{}) (bool, error)
	SCard(key string) (int64, error)
}
