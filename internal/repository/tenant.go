package repository

import (
	"context"

	"github.com/lrm-rx/plinth/internal/model"
	"gorm.io/gorm"
)

// ── 租户上下文 ──

// tenantIDKey 是 context 中携带“当前租户 ID”的键。context 的键应使用自定义类型，
// 这里特意选用未导出的空结构体类型，避免与其他包写入 context 的键冲突。
type tenantIDKey struct{}

// WithTenant 返回一个携带租户 ID 的 context。仓储层在 ctx 带租户时
// 会自动给租户相关表的查询追加 tenant_id 过滤（见 BaseRepo.scopedDB），
// 这是“当前请求只看得见本租户数据”的统一入口。
// 平台管理（如租户管理接口）需要操作指定租户数据时，可显式用
// WithTenant(请求ctx, 目标租户ID) 覆盖当前租户。
func WithTenant(ctx context.Context, tenantID uint) context.Context {
	return context.WithValue(ctx, tenantIDKey{}, tenantID)
}

// TenantFrom 读取 ctx 中的租户 ID；未设置时返回 (0, false)。
func TenantFrom(ctx context.Context) (uint, bool) {
	tid, ok := ctx.Value(tenantIDKey{}).(uint)
	return tid, ok
}

// TenantRepo 负责 sys_tenant 表（租户）的数据访问。
// 租户是“平台级”数据，不受租户过滤影响，也不参与租户数据隔离。
type TenantRepo struct {
	BaseRepo[model.SysTenant]
}

func NewTenantRepo() *TenantRepo {
	return &TenantRepo{}
}

// GetByCode 按全局唯一的租户编码查询租户（登录定位租户时使用）。
// 租户不存在时返回 gorm.ErrRecordNotFound。
func (d *TenantRepo) GetByCode(ctx context.Context, code string) (*model.SysTenant, error) {
	var t model.SysTenant
	if err := dbFrom(ctx).Where("code = ?", code).First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// ListEnabled 返回所有“启用中”的租户（含平台租户），按 ID 升序；
// 租户为平台级数据、不做租户过滤。供公开的登录页租户下拉使用。
func (d *TenantRepo) ListEnabled(ctx context.Context) ([]model.SysTenant, error) {
	return d.List(ctx, &QueryOptions{
		Where: map[string]interface{}{"status": 1},
		Order: []string{"id ASC"},
	})
}

// Delete 软删除租户。因为该行并未物理删除，code 列的唯一索引仍被占用，
// 所以先把 code 改写为带前缀的唯一字符串以释放索引（与用户/角色删除同一套路），
// 之后相同的租户编码才能被再次使用；被软删除的行保留在表中以便审计。
func (d *TenantRepo) Delete(ctx context.Context, id uint) error {
	return Transaction(ctx, func(ctx context.Context) error {
		if err := dbFrom(ctx).Model(&model.SysTenant{}).Where("id = ?", id).
			Update("code", gorm.Expr("CONCAT('del#', id, '#', LEFT(code, 40))")).Error; err != nil {
			return err
		}
		return dbFrom(ctx).Delete(&model.SysTenant{ID: id}).Error
	})
}

// PurgeTenantData 物理删除某租户的全部业务数据（用户/角色/菜单/系统配置，
// 以及 sys_user_role / sys_role_menu / sys_menu_api 等中间表关联），
// 供“创建租户后初始化失败”等场景做整体回滚清理。
// 审计日志（sys_operation_log）予以保留，租户行本身不在此删除。
func PurgeTenantData(ctx context.Context, tenantID uint) error {
	return Transaction(ctx, func(ctx context.Context) error {
		db := dbFrom(ctx)

		var userIDs, roleIDs, menuIDs []uint
		if err := db.Table("sys_user").Where("tenant_id = ?", tenantID).Pluck("id", &userIDs).Error; err != nil {
			return err
		}
		if err := db.Table("sys_role").Where("tenant_id = ?", tenantID).Pluck("id", &roleIDs).Error; err != nil {
			return err
		}
		if err := db.Table("sys_menu").Where("tenant_id = ?", tenantID).Pluck("id", &menuIDs).Error; err != nil {
			return err
		}

		if len(userIDs) > 0 {
			if err := db.Table("sys_user_role").Where("sys_user_id IN ?", userIDs).Delete(nil).Error; err != nil {
				return err
			}
		}
		if len(roleIDs) > 0 {
			if err := db.Table("sys_role_menu").Where("sys_role_id IN ?", roleIDs).Delete(nil).Error; err != nil {
				return err
			}
		}
		if len(menuIDs) > 0 {
			if err := db.Table("sys_menu_api").Where("sys_menu_id IN ?", menuIDs).Delete(nil).Error; err != nil {
				return err
			}
		}

		// 物理删除租户自己的业务行（含可能存在的软删除残留）。
		for _, target := range []interface{}{
			&model.SysUser{}, &model.SysRole{}, &model.SysMenu{}, &model.SysConfig{},
		} {
			if err := db.Unscoped().Where("tenant_id = ?", tenantID).Delete(target).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
