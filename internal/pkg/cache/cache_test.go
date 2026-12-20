package cache

import (
	"reflect"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestUserPermissionAndConfigCache(t *testing.T) {
	server := setupRedisStore(t)
	// 权限缓存按“租户+用户”隔离：平台租户(0)下的用户 7/8/9。
	tenantID := uint(0)

	wantPermissions := []string{"system:user:list", "system:user:add"}
	if err := SetUserPermissions(tenantID, 7, wantPermissions); err != nil {
		t.Fatalf("SetUserPermissions() error = %v", err)
	}
	gotPermissions, ok := GetUserPermissions(tenantID, 7)
	if !ok || !reflect.DeepEqual(gotPermissions, wantPermissions) {
		t.Fatalf("GetUserPermissions() = %v, %v", gotPermissions, ok)
	}

	ClearUserPermissions(tenantID, 7)
	if _, ok := GetUserPermissions(tenantID, 7); ok {
		t.Fatal("ClearUserPermissions() left a cached value")
	}

	if err := SetUserPermissions(tenantID, 8, []string{"a"}); err != nil {
		t.Fatalf("SetUserPermissions(8) error = %v", err)
	}
	if err := SetUserPermissions(tenantID, 9, []string{"b"}); err != nil {
		t.Fatalf("SetUserPermissions(9) error = %v", err)
	}
	ClearAllPermissionCache()
	if _, ok := GetUserPermissions(tenantID, 8); ok {
		t.Fatal("ClearAllPermissionCache() left user 8 cached")
	}
	if _, ok := GetUserPermissions(tenantID, 9); ok {
		t.Fatal("ClearAllPermissionCache() left user 9 cached")
	}

	if err := RebuildConfigCache(tenantID, map[string]string{"site.name": "Plinth", "feature.enabled": "true"}); err != nil {
		t.Fatalf("RebuildConfigCache() error = %v", err)
	}
	if value, ok := GetConfigCache(tenantID, "site.name"); !ok || value != "Plinth" {
		t.Fatalf("GetConfigCache() = %q, %v", value, ok)
	}
	if err := DelConfigCache(tenantID, "site.name"); err != nil {
		t.Fatalf("DelConfigCache() error = %v", err)
	}
	if _, ok := GetConfigCache(tenantID, "site.name"); ok {
		t.Fatal("DelConfigCache() left a cached value")
	}

	// 只删了 site.name 一个字段，整个配置 hash（还含 feature.enabled）应仍然存在。
	if server.DB(0).Keys() == nil {
		t.Fatal("test Redis should contain the remaining config hash")
	}
}

func TestLoginLimiterAndTokenBlacklist(t *testing.T) {
	server := setupRedisStore(t)

	for attempt := int64(1); attempt <= loginLimitMax; attempt++ {
		count, err := IncrLoginFail(0, "admin", "127.0.0.1")
		if err != nil {
			t.Fatalf("IncrLoginFail() attempt %d error = %v", attempt, err)
		}
		if count != attempt {
			t.Fatalf("attempt %d count = %d", attempt, count)
		}
		if attempt < loginLimitMax && IsLoginLocked(0, "admin", "127.0.0.1") {
			t.Fatalf("login locked too early at attempt %d", attempt)
		}
	}
	if !IsLoginLocked(0, "admin", "127.0.0.1") {
		t.Fatal("login should be locked after the configured attempt limit")
	}
	if ttl := GetLoginLockTTL(0, "admin", "127.0.0.1"); ttl <= 0 || ttl > loginLimitWindow {
		t.Fatalf("login lock TTL = %v", ttl)
	}

	// FastForward 拨快 miniredis 的虚拟时钟，直接触发 TTL 过期，无需真实等待。
	server.FastForward(loginLimitWindow + time.Second)
	if IsLoginLocked(0, "admin", "127.0.0.1") {
		t.Fatal("login remained locked after the TTL expired")
	}

	if err := BlacklistToken("signed-token", time.Minute); err != nil {
		t.Fatalf("BlacklistToken() error = %v", err)
	}
	if !IsTokenBlacklisted("signed-token") {
		t.Fatal("blacklisted token was not found")
	}
	// 同样拨快时钟，验证黑名单条目到期后被自动清除。
	server.FastForward(time.Minute + time.Second)
	if IsTokenBlacklisted("signed-token") {
		t.Fatal("blacklisted token remained after its TTL expired")
	}

	if _, err := IncrLoginFail(0, "admin", "127.0.0.1"); err != nil {
		t.Fatalf("IncrLoginFail() after expiry error = %v", err)
	}
	ClearLoginFail(0, "admin", "127.0.0.1")
	if IsLoginLocked(0, "admin", "127.0.0.1") {
		t.Fatal("ClearLoginFail() did not reset the limiter")
	}
}

func setupRedisStore(t *testing.T) *miniredis.Miniredis {
	t.Helper()

	// miniredis 是纯内存的 Redis 模拟实现，测试无需启动真实 Redis 服务。
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previous := GetStore()
	// 临时把全局缓存实例换成指向 miniredis 的 RedisStore（带 "test:" 前缀），
	// 测试结束后用 t.Cleanup 恢复原实例并关闭客户端，避免污染其它测试。
	InitStore(NewRedisStore(client, "test:"))
	t.Cleanup(func() {
		InitStore(previous)
		_ = client.Close()
	})
	return server
}

func TestAllowRateFixedWindow(t *testing.T) {
	server := setupRedisStore(t)
	key := "ratelimit:login:ip:1.2.3.4"

	for i := 1; i <= 3; i++ {
		if !AllowRate(key, 3, time.Minute) {
			t.Fatalf("request %d was rejected before the limit", i)
		}
	}
	if AllowRate(key, 3, time.Minute) {
		t.Fatal("request over the limit was allowed")
	}

	// 窗口过期后计数清零，重新放行。
	server.FastForward(time.Minute + time.Second)
	if !AllowRate(key, 3, time.Minute) {
		t.Fatal("rate limit did not reset after the window expired")
	}

	// limit <= 0 视为不限流。
	if !AllowRate("ratelimit:disabled", 0, time.Minute) {
		t.Fatal("limit=0 should disable rate limiting")
	}
}

func TestConsumeTokenIsSingleUse(t *testing.T) {
	server := setupRedisStore(t)
	ttl := time.Minute

	if !ConsumeToken("refresh-token-a", ttl) {
		t.Fatal("first consume should succeed")
	}
	if ConsumeToken("refresh-token-a", ttl) {
		t.Fatal("same token consumed twice")
	}
	if !ConsumeToken("refresh-token-b", ttl) {
		t.Fatal("different tokens should be independent")
	}
	if ConsumeToken("refresh-token-c", 0) {
		t.Fatal("ttl<=0 should not consume")
	}

	// 消费标记与 refresh token 同寿命：过期后可被再次消费（此时 token 本身也已过期）。
	server.FastForward(ttl + time.Second)
	if !ConsumeToken("refresh-token-a", ttl) {
		t.Fatal("consume marker should expire with the token")
	}
}
