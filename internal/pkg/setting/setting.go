// Package setting 是“管理员可编辑的系统配置”的运行时访问层。
//
// 配置的唯一数据源是 sys_config 表（每行携带 tenant_id），缓存则是各租户
// 各自独立的 Redis hash。所有读/写函数都接收 context：当 ctx 携带租户时
// （repository.WithTenant，正常请求由 AdminAuth 写入），操作自动限定在该
// 租户内；未携带租户（后台任务、启动预热）时按平台租户(0)处理。
// 读取路径逐级降级：先读本租户 Redis 缓存，未命中再查本租户数据库，
// 仍未命中则使用编译期内置默认值，因此 Redis 或数据库短暂故障不会让应用不可用。
package setting

import (
	"context"
	"strconv"

	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/repository"
)

// repo 是 sys_config 表的仓储实例，封装了对该表的增删改查。
var repo = repository.NewConfigRepo()

// tenantOf 返回 ctx 中携带的租户 ID；未携带时按平台租户(0)处理
// （平台级任务、未登录的公开场景都归到平台租户）。
func tenantOf(ctx context.Context) uint {
	if tid, ok := repository.TenantFrom(ctx); ok {
		return tid
	}
	return 0
}

// tenantContext 把“未携带租户”的上下文显式规范化为平台租户(0)。
// 仓储层只有在 context 明确携带租户时才会追加 tenant_id 过滤，因此数据库访问
// 不能直接使用原始 ctx，否则会把所有租户的数据混在一起。
func tenantContext(ctx context.Context) (context.Context, uint) {
	tid := tenantOf(ctx)
	return repository.WithTenant(ctx, tid), tid
}

// Get 按“本租户 Redis 缓存 → 本租户数据库（命中后回填缓存）→ 编译期内置默认值”
// 的顺序解析配置值。该方法本身不会返回错误：缺失或未知的 key 一律得到空字符串。
func Get(ctx context.Context, key string) string {
	tenantCtx, tid := tenantContext(ctx)
	if v, ok := cache.GetConfigCache(tid, key); ok {
		return v
	}
	c, err := repo.GetByKey(tenantCtx, key)
	if err != nil {
		return defaultValue(key)
	}
	_ = cache.SetConfigCache(tid, key, c.Value) // 回填缓存；Redis 不可用时忽略错误，不影响本次读取
	return c.Value
}

func GetString(ctx context.Context, key string) string { return Get(ctx, key) }

// GetInt 返回 key 的整数值；值缺失或解析失败时静默返回 0。
func GetInt(ctx context.Context, key string) int {
	n, _ := strconv.Atoi(Get(ctx, key))
	return n
}

// GetInt64 返回 key 的 64 位整数值；值缺失或解析失败时静默返回 0。
func GetInt64(ctx context.Context, key string) int64 {
	n, _ := strconv.ParseInt(Get(ctx, key), 10, 64)
	return n
}

// GetBool 返回 key 的布尔值（"true" 或 "1" 视为真），其余值一律返回 false。
func GetBool(ctx context.Context, key string) bool {
	v := Get(ctx, key)
	return v == "true" || v == "1"
}

// GetFloat 返回 key 的浮点数值；值缺失或解析失败时静默返回 0。
func GetFloat(ctx context.Context, key string) float64 {
	f, _ := strconv.ParseFloat(Get(ctx, key), 64)
	return f
}

// Set 先写数据库（唯一数据源），随后直写（write-through）更新本租户缓存，
// 保证读到的始终是新值。ctx 决定写入哪个租户。
func Set(ctx context.Context, key, value string) error {
	tenantCtx, tid := tenantContext(ctx)
	if err := repo.UpdateValue(tenantCtx, key, value); err != nil {
		return err
	}
	_ = cache.SetConfigCache(tid, key, value)
	return nil
}

// RefreshKey 把单个 key 的最新值从数据库重新加载进本租户缓存；
// 若该 key 在数据库中已不存在，则删除缓存中残留的旧值。
// 供后台“单独刷新缓存”功能使用。
func RefreshKey(ctx context.Context, key string) error {
	tenantCtx, tid := tenantContext(ctx)
	c, err := repo.GetByKey(tenantCtx, key)
	if err != nil {
		return cache.DelConfigCache(tid, key)
	}
	return cache.SetConfigCache(tid, key, c.Value)
}

// RefreshAll 用数据库中的本租户全部配置整体重建该租户的缓存 hash。
// 供后台“一键刷新全部缓存”功能与启动预热使用。
func RefreshAll(ctx context.Context) error {
	tenantCtx, tid := tenantContext(ctx)
	list, err := repo.ListAll(tenantCtx)
	if err != nil {
		return err
	}
	kv := make(map[string]string, len(list))
	for i := range list {
		kv[list[i].Key] = list[i].Value
	}
	return cache.RebuildConfigCache(tid, kv)
}

// Seed 把缺失的默认配置写入 ctx 指定租户并预热其缓存（幂等）。
// 平台租户在启动时调用一次；新建租户时由租户初始化流程以该租户 ctx 调用。
func Seed(ctx context.Context) error {
	tenantCtx, _ := tenantContext(ctx)
	if err := seedDefaults(tenantCtx); err != nil {
		return err
	}
	return RefreshAll(tenantCtx)
}

// Init 为平台租户（无租户 ctx）执行默认配置播种与缓存预热。
// 请在 main 中执行 AutoMigrate 之后调用（sys_config 表必须先存在）。
func Init(ctx context.Context) error {
	return Seed(ctx)
}
