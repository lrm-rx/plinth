package setting

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/repository"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestSettingsFallbackSeedAndCacheFlow(t *testing.T) {
	setupSettingTestEnvironment(t)
	ctx := context.Background()

	if got := Get(ctx, "site.name"); got != "Plinth Admin" {
		t.Fatalf("fallback site.name = %q", got)
	}
	if err := Init(ctx); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	var count int64
	if err := app.DB.Model(&model.SysConfig{}).Count(&count).Error; err != nil {
		t.Fatalf("count seeded settings: %v", err)
	}
	if count != int64(len(registry)) {
		t.Fatalf("seeded settings = %d, want %d", count, len(registry))
	}

	if err := Set(ctx, "site.name", "Control Plane"); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	if got := GetString(ctx, "site.name"); got != "Control Plane" {
		t.Fatalf("GetString() = %q", got)
	}

	if err := cache.SetConfigCache(0, "site.name", "Cached Name"); err != nil {
		t.Fatalf("SetConfigCache() error = %v", err)
	}
	if got := Get(ctx, "site.name"); got != "Cached Name" {
		t.Fatalf("cache precedence value = %q", got)
	}
	if err := cache.DelConfigCache(0, "site.name"); err != nil {
		t.Fatalf("DelConfigCache() error = %v", err)
	}
	if got := Get(ctx, "site.name"); got != "Control Plane" {
		t.Fatalf("DB fallback value = %q", got)
	}

	if err := Set(ctx, "user.allow_register", "1"); err != nil {
		t.Fatalf("Set(bool) error = %v", err)
	}
	if !GetBool(ctx, "user.allow_register") {
		t.Fatal("GetBool() did not parse 1 as true")
	}
	if err := Set(ctx, "log.operation_retain_days", "0"); err != nil {
		t.Fatalf("Set(int64) error = %v", err)
	}
	if got := GetInt64(ctx, "log.operation_retain_days"); got != 0 {
		t.Fatalf("GetInt64() = %d", got)
	}

	// 绕过 setting.Set 直接改数据库，模拟“缓存与库不一致”的外部变更；
	// 随后通过 RefreshKey 把最新值同步回缓存并验证读取结果。
	if err := app.DB.Model(&model.SysConfig{}).Where("`key` = ?", "site.name").Update("value", "Database Name").Error; err != nil {
		t.Fatalf("direct DB update: %v", err)
	}
	if err := RefreshKey(ctx, "site.name"); err != nil {
		t.Fatalf("RefreshKey() error = %v", err)
	}
	if got := Get(ctx, "site.name"); got != "Database Name" {
		t.Fatalf("refreshed value = %q", got)
	}
}

func setupSettingTestEnvironment(t *testing.T) {
	t.Helper()

	// 使用“纯内存 + 共享缓存”模式的 SQLite：同一 DSN 的各连接共享同一份数据，
	// 测试既不需要真实数据库文件，也支持并发连接。
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open SQLite: %v", err)
	}
	if err := db.AutoMigrate(&model.SysConfig{}); err != nil {
		t.Fatalf("AutoMigrate() error = %v", err)
	}

	// setting 包内部直接使用全局 app.DB 与全局缓存实例，这里临时替换成测试环境：
	// app.DB → 内存 SQLite，缓存 → 独立的 miniredis；用 t.Cleanup 保证测试结束后还原。
	previousDB := app.DB
	app.DB = db
	t.Cleanup(func() { app.DB = previousDB })

	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previousStore := cache.GetStore()
	cache.InitStore(cache.NewRedisStore(client, "setting-test:"))
	t.Cleanup(func() {
		cache.InitStore(previousStore)
		_ = client.Close()
	})
}

// TestSettingsTenantIsolation 验证启动级 RefreshAll 与无租户读取不会把其他租户配置混入平台缓存。
func TestSettingsTenantIsolation(t *testing.T) {
	setupSettingTestEnvironment(t)
	ctx := context.Background()
	if err := Init(ctx); err != nil {
		t.Fatalf("Init(platform) error = %v", err)
	}
	tenantCtx := repository.WithTenant(ctx, 10)
	if err := Seed(tenantCtx); err != nil {
		t.Fatalf("Seed(tenant) error = %v", err)
	}
	if err := Set(tenantCtx, "site.name", "Tenant A Name"); err != nil {
		t.Fatalf("Set(tenant) error = %v", err)
	}
	if err := Set(tenantCtx, "log.operation_retain_days", "0"); err != nil {
		t.Fatalf("Set(tenant log retain) error = %v", err)
	}

	// 模拟 server 启动时调用 setting.Init(context.Background())。
	if err := RefreshAll(ctx); err != nil {
		t.Fatalf("RefreshAll(no tenant) error = %v", err)
	}
	if got := Get(ctx, "site.name"); got != "Plinth Admin" {
		t.Fatalf("platform site.name = %q, want Plinth Admin (tenant value must not leak)", got)
	}
	if got := GetInt64(ctx, "log.operation_retain_days"); got != 30 {
		t.Fatalf("platform log.operation_retain_days = %d, want 30", got)
	}
	if got := GetString(tenantCtx, "site.name"); got != "Tenant A Name" {
		t.Fatalf("tenant site.name = %q, want Tenant A Name", got)
	}

	var platformRow model.SysConfig
	if err := app.DB.Where(map[string]interface{}{"tenant_id": 0, "key": "site.name"}).First(&platformRow).Error; err != nil {
		t.Fatalf("load platform config: %v", err)
	}
	if platformRow.Value != "Plinth Admin" {
		t.Fatalf("platform DB config = %q, want Plinth Admin", platformRow.Value)
	}
}
