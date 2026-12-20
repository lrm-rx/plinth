package repository

import (
	"context"

	"github.com/lrm-rx/plinth/internal/model"
)

// MenuRepo 负责 sys_menu 表（目录/菜单/按钮权限点）的数据访问。
type MenuRepo struct {
	BaseRepo[model.SysMenu]
}

func NewMenuRepo() *MenuRepo {
	return &MenuRepo{BaseRepo[model.SysMenu]{tenantScoped: true}}
}

// GetByID 覆盖 BaseRepo 的通用版本：查询菜单的同时预加载 APIs（该菜单绑定的接口）。
func (d *MenuRepo) GetByID(ctx context.Context, id uint) (*model.SysMenu, error) {
	return d.BaseRepo.GetByID(ctx, id, "APIs")
}

// Update 只更新菜单的基础列；APIs 关联不在这里写，统一由 SetAPIs 维护。
func (d *MenuRepo) Update(ctx context.Context, menu *model.SysMenu) error {
	return d.BaseRepo.Update(ctx, menu, "ParentID", "Name", "Path", "Component", "Icon", "Sort", "Type", "Permission", "Visible", "Status")
}

// Delete 删除菜单，并同步清除它与 API 的绑定记录（sys_menu_api 中间表）。
// Select("APIs") 是告诉 GORM：删除主记录时把该关联一并处理掉。
func (d *MenuRepo) Delete(ctx context.Context, id uint) error {
	return d.scopedDB(ctx).Select("APIs").Delete(&model.SysMenu{ID: id}).Error
}

func (d *MenuRepo) ListAll(ctx context.Context) ([]model.SysMenu, error) {
	var menus []model.SysMenu
	if err := d.scopedDB(ctx).Order("sort ASC, id ASC").Find(&menus).Error; err != nil {
		return nil, err
	}
	return menus, nil
}

// GetByIDs 按多个主键批量查询当前租户的菜单，并预加载 APIs 关联；结果按 sort、id 排序返回。
// GORM 写法说明：Where("id IN ?", ids) 中的 ? 会被 GORM 自动展开为与 ids 等长的
// 占位符（id IN (?,?,...)），无需手工拼接 SQL。若传入的 id 不属于当前租户，
// 查询结果会少于入参数量，调用方可据此发现越权请求。
func (d *MenuRepo) GetByIDs(ctx context.Context, ids []uint) ([]model.SysMenu, error) {
	var menus []model.SysMenu
	if err := d.scopedDB(ctx).Preload("APIs").Where("id IN ?", ids).Order("sort ASC, id ASC").Find(&menus).Error; err != nil {
		return nil, err
	}
	return menus, nil
}

// SetAPIs 用 apiIDs 整体替换菜单绑定的 APIs 关联。
// Association("APIs").Replace 会先删除旧的绑定记录、再写入新的，等价于“全量重设”。
// 接口字典(sys_api)为平台全局共享，因此这里只校验菜单属于当前租户。
func (d *MenuRepo) SetAPIs(ctx context.Context, menuID uint, apiIDs []uint) error {
	var menu model.SysMenu
	if err := d.scopedDB(ctx).First(&menu, menuID).Error; err != nil {
		return err
	}
	var apis []model.SysAPI
	for _, id := range apiIDs {
		apis = append(apis, model.SysAPI{ID: id})
	}
	return dbFrom(ctx).Model(&menu).Association("APIs").Replace(apis)
}

// HasChildren 判断 id 菜单下是否还存在子菜单（即是否还有 parent_id 指向它的记录）。
func (d *MenuRepo) HasChildren(ctx context.Context, id uint) (bool, error) {
	var count int64
	if err := d.scopedDB(ctx).Model(&model.SysMenu{}).Where("parent_id = ?", id).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// RemoveMenus 物理删除一批租户菜单，并同步清理 sys_menu_api / sys_role_menu 关联，
// 供“平台重新分配租户菜单白名单”等整批收敛场景使用。
// 需在携带目标租户的 ctx 中调用：删除会以该租户为界（防止跨租户误删）。
func (d *MenuRepo) RemoveMenus(ctx context.Context, menuIDs []uint) error {
	if len(menuIDs) == 0 {
		return nil
	}
	return Transaction(ctx, func(ctx context.Context) error {
		db := dbFrom(ctx)
		if err := db.Table("sys_menu_api").Where("sys_menu_id IN ?", menuIDs).Delete(nil).Error; err != nil {
			return err
		}
		if err := db.Table("sys_role_menu").Where("sys_menu_id IN ?", menuIDs).Delete(nil).Error; err != nil {
			return err
		}
		del := db.Unscoped().Where("id IN ?", menuIDs)
		if tid, ok := TenantFrom(ctx); ok {
			del = del.Where("tenant_id = ?", tid)
		}
		return del.Delete(&model.SysMenu{}).Error
	})
}

// BuildMenuTree 把扁平的菜单切片按 ParentID 递归组装成菜单树。
// 思路：先收集所有父节点为 parentID 的菜单作为直接子节点，再对每个子节点
// 递归调用自身去挂接它自己的子孙，直到没有子节点为止。调用方通常传入
// parentID=0 以根节点为起点构建整棵树；返回的是一级节点的切片。
func BuildMenuTree(menus []model.SysMenu, parentID uint) []*model.SysMenu {
	tree := make([]*model.SysMenu, 0)
	for i := range menus {
		if menus[i].ParentID == parentID {
			node := &menus[i]
			node.Children = BuildMenuTree(menus, node.ID)
			tree = append(tree, node)
		}
	}
	return tree
}
