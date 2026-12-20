// Package cache 提供基于 Redis 的缓存门面：令牌黑名单、用户权限缓存、
// 登录失败限流与系统配置缓存等业务缓存统一经由本包读写。
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// store 是包级全局缓存实例，通过 InitStore 注入，方便在测试中替换为其它实现。
var store Store

func InitStore(s Store) {
	store = s
}

func GetStore() Store {
	return store
}

// ── 令牌黑名单 ──

func BlacklistToken(token string, expiration time.Duration) error {
	return store.Set("token:blacklist:"+token, "1", expiration)
}

func IsTokenBlacklisted(token string) bool {
	val, err := store.Get("token:blacklist:" + token)
	return err == nil && val == "1"
}

// ConsumeToken 原子地把令牌标记为「已使用」（SET NX EX），用于 refresh token 轮换：
// 返回 true 表示本次是第一次消费（调用方可以继续签发新令牌）；false 表示已被消费
// 或 Redis 不可用。token 本身很长，这里用它的 SHA-256 摘要作为 key，避免 key 过大。
func ConsumeToken(token string, ttl time.Duration) bool {
	if ttl <= 0 {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	ok, err := store.SetNX("token:used:"+hex.EncodeToString(sum[:]), "1", ttl)
	return err == nil && ok
}

// ── 用户权限缓存 ──

// 权限缓存 TTL：写入后最多保留 10 分钟，让权限变更不至于长期不生效。
const permCacheTTL = 10 * time.Minute

// permKey 生成用户权限的缓存 key，形如 perm:user:<租户ID>:<用户ID>。
// 用冒号分层组织 key：既便于按 "perm:user:*" 前缀统一扫描、批量清理，
// 也保证不同租户的同 ID 用户（数据隔离后允许存在）互不串缓存。
func permKey(tenantID, userID uint) string {
	return fmt.Sprintf("perm:user:%d:%d", tenantID, userID)
}

func SetUserPermissions(tenantID, userID uint, perms []string) error {
	// Redis 的值只能是字符串，这里把权限列表 JSON 序列化后整体存入一个 key。
	data, err := json.Marshal(perms)
	if err != nil {
		return err
	}
	return store.Set(permKey(tenantID, userID), string(data), permCacheTTL)
}

func GetUserPermissions(tenantID, userID uint) ([]string, bool) {
	val, err := store.Get(permKey(tenantID, userID))
	if err != nil {
		return nil, false
	}
	var perms []string
	// JSON 解析失败说明缓存数据损坏或不兼容，按“未命中”处理。
	if err := json.Unmarshal([]byte(val), &perms); err != nil {
		return nil, false
	}
	return perms, true
}

func ClearUserPermissions(tenantID, userID uint) {
	_ = store.Del(permKey(tenantID, userID))
}

// ClearAllPermissionCache 删除全部用户的权限缓存（用于权限整体变更后统一失效）。
func ClearAllPermissionCache() {
	keys, err := store.Scan("perm:user:*")
	if err != nil {
		return
	}
	for _, k := range keys {
		// Scan 返回的 key 已剥掉前缀，与 permKey 生成的无前缀“逻辑 key”一致；
		// store.Del 内部会自动补回存储前缀，因此直接删除即可正确命中目标 key。
		_ = store.Del(k)
	}
}

// ── 登录失败限流 ──

// 失败计数达到 loginLimitMax 即锁定；计数器带 loginLimitWindow 的过期时间，
// 到期后自动清零解锁，无需额外的解锁逻辑。
const loginLimitMax = 5
const loginLimitWindow = 15 * time.Minute

func loginKey(tenantID uint, username, ip string) string {
	return fmt.Sprintf("login:fail:%d:%s:%s", tenantID, username, ip)
}

func IncrLoginFail(tenantID uint, username, ip string) (int64, error) {
	k := loginKey(tenantID, username, ip)
	count, err := store.Incr(k)
	if err != nil {
		return 0, err
	}
	if err := store.Expire(k, loginLimitWindow); err != nil {
		_ = store.Del(k)
		return 0, err
	}
	return count, nil
}

func IsLoginLocked(tenantID uint, username, ip string) bool {
	val, err := store.Get(loginKey(tenantID, username, ip))
	if err != nil {
		return false
	}
	var count int64
	if _, err := fmt.Sscanf(val, "%d", &count); err != nil {
		return false
	}
	return count >= loginLimitMax
}

func ClearLoginFail(tenantID uint, username, ip string) {
	_ = store.Del(loginKey(tenantID, username, ip))
}

// AllowRate 是固定窗口限流：在 window 内同一个 key 最多放行 limit 次。
// 用于「按 IP」的登录 / 验证码请求速率限制（与按账号的失败锁定互补）。
// Redis 出错时返回 true（fail-open）：限流不是身份校验，不能因为它故障
// 把所有人挡在登录之外；真正的凭证校验（验证码、密码）仍然照常执行。
func AllowRate(key string, limit int, window time.Duration) bool {
	if limit <= 0 || window <= 0 {
		return true
	}
	count, err := store.Incr(key)
	if err != nil {
		return true
	}
	if count == 1 {
		// 首次计数时补上过期时间；设置失败就放弃这次限流，避免留下永不过期的计数。
		if err := store.Expire(key, window); err != nil {
			_ = store.Del(key)
			return true
		}
	}
	return count <= int64(limit)
}

func GetLoginLockTTL(tenantID uint, username, ip string) time.Duration {
	ttl, _ := store.TTL(loginKey(tenantID, username, ip))
	return ttl
}

// ── 系统配置缓存 ──
// 每个租户共用同一个 Redis hash，每个 field 就是一个配置 key，field 相同但租户不同
// 的数据落在不同 hash（config:<租户ID>）中，天然实现租户隔离。
// 读取时先查这里，未命中再回退数据库（参见 internal/pkg/setting）。

// configHashKey 生成指定租户的配置 hash 逻辑 key（实际存储时还会拼上存储实例的前缀）。
func configHashKey(tenantID uint) string {
	return fmt.Sprintf("config:%d", tenantID)
}

// GetConfigCache 命中缓存时返回 (value, true)；
// 未命中或发生任何 Redis 错误时返回 ("", false)，由调用方回退到数据库。
func GetConfigCache(tenantID uint, key string) (string, bool) {
	val, err := store.HGet(configHashKey(tenantID), key)
	if err != nil {
		return "", false
	}
	return val, true
}

func SetConfigCache(tenantID uint, key, value string) error {
	return store.HSet(configHashKey(tenantID), key, value)
}

func DelConfigCache(tenantID uint, key string) error {
	return store.HDel(configHashKey(tenantID), key)
}

// RebuildConfigCache 以“近似原子”的方式用 kv 整体重建指定租户的配置 hash：
// 先删除旧 key 再写入新内容（供“一键刷新全部缓存”与启动预热使用）。
func RebuildConfigCache(tenantID uint, kv map[string]string) error {
	hashKey := configHashKey(tenantID)
	if err := store.Del(hashKey); err != nil {
		return err
	}
	if len(kv) == 0 {
		return nil
	}
	return store.HSet(hashKey, kv)
}
