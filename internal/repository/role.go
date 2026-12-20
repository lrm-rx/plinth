package repository

import (
	"context"
	"errors"

	"github.com/lrm-rx/plinth/internal/model"
	"gorm.io/gorm"
)

// RoleRepo 负责 sys_role 表（角色）的数据访问。
type RoleRepo struct {
	BaseRepo[model.SysRole]
}

func NewRoleRepo() *RoleRepo {
	return &RoleRepo{BaseRepo[model.SysRole]{tenantScoped: true}}
}

// GetByID 覆盖 BaseRepo 的通用版本：查询角色的同时预加载 Menus 关联（该角色可访问的菜单）。
func (d *RoleRepo) GetByID(ctx context.Context, id uint) (*model.SysRole, error) {
	return d.BaseRepo.GetByID(ctx, id, "Menus")
}

// GetByCode 按角色编码 code 查询当前租户内的角色；不存在时返回 gorm.ErrRecordNotFound。
// 角色编码在“租户内唯一”（见模型组合唯一索引），因此带租户条件查询结果唯一。
func (d *RoleRepo) GetByCode(ctx context.Context, code string) (*model.SysRole, error) {
	var role model.SysRole
	if err := d.scopedDB(ctx).Where("code = ?", code).First(&role).Error; err != nil {
		return nil, err
	}
	return &role, nil
}

// Update 只更新角色的基础字段；Menus 关联统一由 SetMenus 维护。
func (d *RoleRepo) Update(ctx context.Context, role *model.SysRole) error {
	return d.BaseRepo.Update(ctx, role, "Name", "Sort", "Status", "Remark")
}

// Delete 软删除角色并清除其菜单关联（sys_role_menu 中间表）。因为该行并未
// 物理删除，code 列的唯一索引仍被占用，所以这里先把 code 改写为带前缀的唯一
// 字符串以释放索引，之后相同的 code 才能被新角色重新使用；被软删除的行保留
// 在表中以便审计。整个删除过程放在同一个事务（Transaction）中执行，任一步
// 失败都会自动回滚。
func (d *RoleRepo) Delete(ctx context.Context, id uint) error {
	return Transaction(ctx, func(ctx context.Context) error {
		if err := d.scopedDB(ctx).Model(&model.SysRole{}).Where("id = ?", id).
			Update("code", gorm.Expr("CONCAT('del#', id, '#', LEFT(code, 40))")).Error; err != nil {
			return err
		}
		return d.scopedDB(ctx).Select("Menus").Delete(&model.SysRole{ID: id}).Error
	})
}

// ListAll 返回当前租户下所有启用状态（status=1）的角色，按 sort 排序，常用于下拉选择等场景。
func (d *RoleRepo) ListAll(ctx context.Context) ([]model.SysRole, error) {
	var roles []model.SysRole
	if err := d.scopedDB(ctx).Where("status = 1").Order("sort ASC").Find(&roles).Error; err != nil {
		return nil, err
	}
	return roles, nil
}

// SetMenus 用 menuIDs 整体替换角色绑定的菜单（先清空旧的绑定记录，再写入新的）。
// 会先校验角色与待绑定菜单都属于当前租户，防止把其他租户的菜单授权给本租户角色。
func (d *RoleRepo) SetMenus(ctx context.Context, roleID uint, menuIDs []uint) error {
	var role model.SysRole
	if err := d.scopedDB(ctx).First(&role, roleID).Error; err != nil {
		return err
	}
	var menus []model.SysMenu
	if len(menuIDs) > 0 {
		if err := d.scopedDB(ctx).Model(&model.SysMenu{}).Where("id IN ?", menuIDs).Find(&menus).Error; err != nil {
			return err
		}
		if len(menus) != len(menuIDs) {
			return errors.New("包含不属于当前租户的菜单")
		}
	}
	return dbFrom(ctx).Model(&role).Association("Menus").Replace(menus)
}

// GetMenusByRoleID 查询某角色（须属于当前租户）当前绑定的全部菜单，
// 供构建菜单树、权限判断等场景使用。
func (d *RoleRepo) GetMenusByRoleID(ctx context.Context, roleID uint) ([]model.SysMenu, error) {
	var role model.SysRole
	if err := d.scopedDB(ctx).First(&role, roleID).Error; err != nil {
		return nil, err
	}
	var menus []model.SysMenu
	if err := dbFrom(ctx).Model(&role).Association("Menus").Find(&menus); err != nil {
		return nil, err
	}
	return menus, nil
}
