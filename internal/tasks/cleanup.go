package tasks

import (
	"context"
	"time"

	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/setting"
	"github.com/lrm-rx/plinth/internal/repository"
)

// HandleCleanup 按“每个租户各自的保留天数配置”清理该租户的操作日志：
// 平台/各租户的 log.operation_retain_days 彼此独立（0 或未配置表示该租户不清理），
// 从而保证审计日志的租户隔离——任何一个租户的清理动作都不会波及其它租户的数据。
func HandleCleanup(ctx context.Context, payload []byte) error {
	tenantIDs, err := enabledTenantIDs(ctx)
	if err != nil {
		return err
	}
	totalDeleted := int64(0)
	for _, tid := range tenantIDs {
		tenantCtx := repository.WithTenant(ctx, tid)
		retainDays := setting.GetInt64(tenantCtx, "log.operation_retain_days")
		if retainDays <= 0 {
			// 未配置或非正数时表示不清理，直接跳过。
			continue
		}
		// 计算截止时间：删除创建时间早于 cutoff（即 retainDays 天之前）的日志。
		cutoff := time.Now().AddDate(0, 0, -int(retainDays))
		deleted, err := repository.NewOperationLogRepo().DeleteBefore(tenantCtx, cutoff)
		if err != nil {
			return err
		}
		totalDeleted += deleted
		app.Log.Infow("[task] operation log cleanup", "tenant_id", tid, "retain_days", retainDays, "deleted", deleted)
	}
	app.Log.Infow("[task] operation log cleanup completed", "total_deleted", totalDeleted)
	return nil
}

// enabledTenantIDs 返回平台租户(0)与所有启用租户的 ID 列表，
// 作为逐租户清理的遍历范围；sys_tenant 表为空时仅处理平台租户。
func enabledTenantIDs(ctx context.Context) ([]uint, error) {
	ids := []uint{model.PlatformTenantID}
	tenants, err := repository.NewTenantRepo().List(ctx, &repository.QueryOptions{
		Select: []string{"id", "status"},
	})
	if err != nil {
		return nil, err
	}
	for i := range tenants {
		if tenants[i].Status == 1 {
			ids = append(ids, tenants[i].ID)
		}
	}
	return ids, nil
}
