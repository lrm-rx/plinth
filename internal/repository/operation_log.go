package repository

import (
	"context"
	"time"

	"github.com/lrm-rx/plinth/internal/model"
)

// OperationLogRepo 负责 sys_operation_log 表（操作日志）的数据访问。
type OperationLogRepo struct {
	BaseRepo[model.SysOperationLog]
}

func NewOperationLogRepo() *OperationLogRepo {
	return &OperationLogRepo{BaseRepo[model.SysOperationLog]{tenantScoped: true}}
}

// List/PageList/GetByID/Create 等通用方法直接复用 BaseRepo。
// 时间区间、跨字段关键字 OR 这类 Where/Search 表达不了的条件，
// 统一通过 QueryOptions.Conds 传入（具体用法见 service 层）。

// DeleteBefore 物理删除（Unscoped）当前租户下所有 created_at 早于 t 的日志——
// 日志清理任务需要真正回收存储空间，仅靠软删除（只置 deleted_at）是做不到的。
// 返回被删除的行数。后台清理任务不携带租户 ctx 时按“全部租户”处理。
func (d *OperationLogRepo) DeleteBefore(ctx context.Context, t time.Time) (int64, error) {
	res := d.scopedDB(ctx).Unscoped().Where("created_at < ?", t).Delete(&model.SysOperationLog{})
	return res.RowsAffected, res.Error
}

// Clear 物理删除（Unscoped）当前租户的全部操作日志，让“清空”功能真正把表清空。
// 带租户 ctx 时只清当前租户，否则清全部（后台维护场景）。
// GORM 出于安全考虑，默认拒绝不带 WHERE 条件的全表删除，因此这里显式
// 给出 Where("1 = 1") 来满足该保护机制。
func (d *OperationLogRepo) Clear(ctx context.Context) error {
	return d.scopedDB(ctx).Unscoped().Where("1 = 1").Delete(&model.SysOperationLog{}).Error
}
