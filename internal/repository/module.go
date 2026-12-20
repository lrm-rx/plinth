// Package repository 是数据访问层：通过泛型 BaseRepo 提供通用 CRUD，
// 支持基于 context 的事务（Transaction/dbFrom），并通过 fx 模块统一装配仓储。
package repository

import "go.uber.org/fx"

// Module 统一提供全部仓储构造函数，供各业务模块（admin / api 及未来的
// 新模块）通过 fx 注入使用。仓储目前仍通过 app.DB 全局句柄访问数据库
// （见 dbFrom 与 repository.Transaction），属于“构造器注入 + 全局句柄”
// 的过渡形态；后续如需彻底解耦，可把 *gorm.DB 也改为构造器参数。
func Module() fx.Option {
	return fx.Module("repository",
		fx.Provide(
			NewTenantRepo,
			NewAPIRepo,
			NewUserRepo,
			NewRoleRepo,
			NewMenuRepo,
			NewOperationLogRepo,
			NewConfigRepo,
		),
	)
}
