package repository

import (
	"context"

	"github.com/lrm-rx/plinth/internal/app"
	"gorm.io/gorm"
)

// ── 事务：通过 context 传递 ──

// txKey 是 context 中携带事务句柄的键。context 的键应使用自定义类型，这里特意
// 选用未导出的空结构体类型，避免与其他包写入 context 的键发生冲突。
type txKey struct{}

// Transaction 在数据库事务中执行 fn。凡是使用 fn 传入的 ctx 的仓储调用（内部
// 都通过 dbFrom 取连接）都会自动加入同一个事务——因此无需把 *gorm.DB 传来传去，
// 也能把多个仓储的操作组合成一个原子单元（要么全部成功，要么全部回滚）。
func Transaction(ctx context.Context, fn func(ctx context.Context) error) error {
	// 已在事务中（ctx 已携带 tx）则复用外层事务，避免嵌套调用各开一个独立
	// 事务，导致外层回滚而内层已提交的不一致。
	if _, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return fn(ctx)
	}
	// 开启新事务：tx 即事务句柄，把它连同新的 ctx 一起交给 fn，fn 里的仓储方法
	// 通过 dbFrom 就会拿到这个 tx。GORM 的 Transaction 会自动处理提交/回滚——
	// fn 返回 nil 则提交，返回错误则回滚并把该错误原样返回。
	return app.DB.Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, txKey{}, tx))
	})
}

// dbFrom 返回当前应使用的 *gorm.DB：若 ctx 中存有事务句柄则用事务连接（保证
// 操作落在事务里），否则回退到全局连接 app.DB。返回前都会把 ctx 绑定到连接上，
// 这样请求被取消时，底层数据库操作能及时中断。
func dbFrom(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return app.DB.WithContext(ctx)
}
