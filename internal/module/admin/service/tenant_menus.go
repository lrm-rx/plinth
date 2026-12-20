package service

import (
	"context"
	"errors"
	"sort"

	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/repository"
)

// TenantMenuView 是“平台给租户分配菜单/模块”的查看结果：
// Tree 为平台模板中“可分配”的菜单树（排除平台专属的租户管理子树），
// Assigned 为该租户当前已分配的平台模板菜单 ID 集合。
type TenantMenuView struct {
	Tree     []*model.SysMenu `json:"tree"`
	Assigned []uint           `json:"assigned_ids"`
}

// AssignTenantMenusRequest 承载平台勾选分配给某租户的平台模板菜单 ID 集合。
type AssignTenantMenusRequest struct {
	MenuIDs []uint `json:"menu_ids"`
}

// TenantMenus 返回“平台模板可分配菜单树 + 该租户当前已分配集合”，
// 供平台在“租户功能分配”界面勾选。仅平台超级管理员可调用。
func (s *TenantService) TenantMenus(ctx context.Context, tenantID uint) (*TenantMenuView, error) {
	if err := requirePlatformOperator(ctx); err != nil {
		return nil, err
	}
	if tenantID == model.PlatformTenantID {
		return nil, errors.New("平台租户无需分配功能")
	}
	tenant, err := s.tenantRepo.GetByID(ctx, tenantID)
	if err != nil {
		return nil, notFoundOr(err, "租户不存在")
	}

	assignable, err := s.assignableTemplateMenus(ctx)
	if err != nil {
		return nil, err
	}
	tree := repository.BuildMenuTree(assignable, 0)

	// 该租户当前已分配 = 其菜单副本里 template_id 的集合。
	tenantCtx := repository.WithTenant(ctx, tenant.ID)
	tenantMenus, err := s.menuRepo.ListAll(tenantCtx)
	if err != nil {
		return nil, err
	}
	assignedSet := make(map[uint]bool, len(tenantMenus))
	for i := range tenantMenus {
		if tenantMenus[i].TemplateID > 0 {
			assignedSet[tenantMenus[i].TemplateID] = true
		}
	}
	assigned := make([]uint, 0, len(assignedSet))
	for tid := range assignedSet {
		assigned = append(assigned, tid)
	}
	sort.Slice(assigned, func(i, j int) bool { return assigned[i] < assigned[j] })

	_ = tenant
	return &TenantMenuView{Tree: tree, Assigned: assigned}, nil
}

// AssignTenantMenus 将租户菜单库收敛到平台勾选的模板菜单集合（强制白名单）：
//  1. 校验提交的菜单 ID 都属于“平台可分配模板集”；
//  2. 自动补齐所选菜单的全部祖先目录；
//  3. 事务内：删除该租户菜单库中“不在白名单”的菜单（含租户自定义菜单）并清理关联，
//     补齐白名单中缺失的模板副本（保持树形结构、复用接口字典）；
//  4. 租户超管(admin)角色菜单 = 白名单全集；
//  5. 事务提交后，按各角色剩余菜单重建全部角色的 Casbin 策略，
//     确保被移除的菜单/接口不再对任何角色生效。
func (s *TenantService) AssignTenantMenus(ctx context.Context, tenantID uint, templateIDs []uint) error {
	if err := requirePlatformOperator(ctx); err != nil {
		return err
	}
	if tenantID == model.PlatformTenantID {
		return errors.New("平台租户无需分配功能")
	}
	if _, err := s.tenantRepo.GetByID(ctx, tenantID); err != nil {
		return notFoundOr(err, "租户不存在")
	}

	// 平台模板（含接口预加载）与父/深度的静态数据在事务外读取。
	assignable, err := s.assignableTemplateMenus(ctx)
	if err != nil {
		return err
	}
	allowed := make(map[uint]model.SysMenu, len(assignable))
	for _, m := range assignable {
		allowed[m.ID] = m
	}
	for _, id := range templateIDs {
		if _, ok := allowed[id]; !ok {
			return errors.New("包含平台不可分配的菜单（平台专属或不存在）")
		}
	}

	// 请求集合 + 祖先目录补齐，得到最终白名单（按深度排序，保证父先建）。
	desiredSet := closeMenuAncestors(allowed, templateIDs)
	ordered := sortedMenuIDsByDepth(allowed, desiredSet)

	tplIDs := ordered
	platformCtx := repository.WithTenant(ctx, model.PlatformTenantID)
	tplWithAPIs, err := s.menuRepo.GetByIDs(platformCtx, tplIDs)
	if err != nil {
		return err
	}
	tplByID := make(map[uint]model.SysMenu, len(tplWithAPIs))
	for _, m := range tplWithAPIs {
		tplByID[m.ID] = m
	}

	err = repository.Transaction(ctx, func(txctx context.Context) error {
		inner := repository.WithTenant(txctx, tenantID)

		existing, err := s.menuRepo.ListAll(inner)
		if err != nil {
			return err
		}
		existingByTemplate := make(map[uint]uint, len(existing))
		var removeIDs []uint
		for i := range existing {
			e := existing[i]
			if e.TemplateID > 0 && desiredSet[e.TemplateID] {
				existingByTemplate[e.TemplateID] = e.ID
				continue
			}
			// 不在白名单：模板菜单与租户自定义菜单一并收敛删除。
			removeIDs = append(removeIDs, e.ID)
		}
		if err := s.menuRepo.RemoveMenus(inner, removeIDs); err != nil {
			return err
		}

		// 补齐缺失白名单模板，并按需维护菜单→接口关联。
		for _, tid := range ordered {
			if _, ok := existingByTemplate[tid]; ok {
				continue
			}
			tpl := tplByID[tid]
			newMenu := tpl
			newMenu.ID = 0
			newMenu.TenantID = tenantID
			newMenu.TemplateID = tid
			if tpl.ParentID != 0 {
				parentTID := tpl.ParentID
				if pid, ok := existingByTemplate[parentTID]; ok {
					newMenu.ParentID = pid
				}
			}
			if err := s.menuRepo.Create(inner, &newMenu); err != nil {
				return err
			}
			existingByTemplate[tid] = newMenu.ID

			if len(tpl.APIs) > 0 {
				apiIDs := make([]uint, 0, len(tpl.APIs))
				for _, api := range tpl.APIs {
					apiIDs = append(apiIDs, api.ID)
				}
				if err := s.menuRepo.SetAPIs(inner, newMenu.ID, apiIDs); err != nil {
					return err
				}
			}
		}

		// 租户超管角色绑定白名单全集。
		adminRole, err := s.roleRepo.GetOne(inner, &repository.QueryOptions{
			Where: map[string]interface{}{"code": model.SuperAdminRoleCode},
		})
		if err != nil {
			return errors.New("租户超管角色不存在")
		}
		allIDs := make([]uint, 0, len(existingByTemplate))
		for _, mid := range existingByTemplate {
			allIDs = append(allIDs, mid)
		}
		if err := s.roleRepo.SetMenus(inner, adminRole.ID, allIDs); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}

	// 事务提交后按各角色“剩余菜单”重建策略，回收被移除菜单的权限。
	targetCtx := repository.WithTenant(ctx, tenantID)
	roles, err := s.roleRepo.List(targetCtx, &repository.QueryOptions{Order: []string{"id ASC"}})
	if err != nil {
		return err
	}
	for i := range roles {
		menus, err := s.roleRepo.GetMenusByRoleID(targetCtx, roles[i].ID)
		if err != nil {
			return err
		}
		menuIDs := make([]uint, 0, len(menus))
		for _, m := range menus {
			menuIDs = append(menuIDs, m.ID)
		}
		if err := s.roleSvc.SetMenus(targetCtx, roles[i].ID, menuIDs); err != nil {
			return err
		}
	}

	if app.Log != nil {
		app.Log.Infof("tenant [%d] menus assigned: %d template menus (白名单已收敛)", tenantID, len(ordered))
	}
	return nil
}

// assignableTemplateMenus 返回平台模板中“可分配”的菜单列表（排除平台专属的租户管理子树）。
func (s *TenantService) assignableTemplateMenus(ctx context.Context) ([]model.SysMenu, error) {
	platformCtx := repository.WithTenant(ctx, model.PlatformTenantID)
	list, err := s.menuRepo.ListAll(platformCtx)
	if err != nil {
		return nil, err
	}
	excluded := excludedPlatformMenus(list)
	assignable := make([]model.SysMenu, 0, len(list))
	for i := range list {
		if !excluded[list[i].ID] {
			assignable = append(assignable, list[i])
		}
	}
	return assignable, nil
}

// closeMenuAncestors 在 allowed（模板全集）内把请求集合补全为“含全部祖先”的闭合集。
func closeMenuAncestors(allowed map[uint]model.SysMenu, ids []uint) map[uint]bool {
	result := make(map[uint]bool)
	for _, id := range ids {
		cur := id
		for cur != 0 {
			m, ok := allowed[cur]
			if !ok {
				break
			}
			result[cur] = true
			cur = m.ParentID
		}
	}
	return result
}

// sortedMenuIDsByDepth 按“从根到叶的深度”升序排列白名单菜单 ID，保证父节点先创建。
func sortedMenuIDsByDepth(allowed map[uint]model.SysMenu, set map[uint]bool) []uint {
	depth := func(id uint) int {
		n := 0
		cur := id
		for cur != 0 {
			if !set[cur] {
				break
			}
			m := allowed[cur]
			cur = m.ParentID
			n++
		}
		return n
	}
	ids := make([]uint, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		di, dj := depth(ids[i]), depth(ids[j])
		if di != dj {
			return di < dj
		}
		return ids[i] < ids[j]
	})
	return ids
}
