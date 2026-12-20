package service

import (
	"context"
	"fmt"

	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/repository"
)

// loadAssignableAPIs 返回当前租户允许绑定的接口集合。
// 平台租户拥有全局接口字典的全部权限；普通租户只能使用平台已分配给它的
// 模板菜单所携带的接口，自定义菜单/custom API 不能成为越权媒介。
func loadAssignableAPIs(ctx context.Context) ([]model.SysAPI, error) {
	all, err := repository.NewAPIRepo().ListAll(ctx)
	if err != nil {
		return nil, err
	}
	tid, ok := repository.TenantFrom(ctx)
	if !ok || tid == model.PlatformTenantID {
		return all, nil
	}

	menuRepo := repository.NewMenuRepo()
	menus, err := menuRepo.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	templateMenuIDs := make([]uint, 0, len(menus))
	for i := range menus {
		// 只有从平台模板复制来的菜单代表租户获授功能；租户自建菜单不扩大 API 授权池。
		if menus[i].TemplateID > 0 {
			templateMenuIDs = append(templateMenuIDs, menus[i].ID)
		}
	}
	if len(templateMenuIDs) == 0 {
		return []model.SysAPI{}, nil
	}
	allowedMenus, err := menuRepo.GetByIDs(ctx, templateMenuIDs)
	if err != nil {
		return nil, err
	}
	allowedIDs := make(map[uint]bool)
	for i := range allowedMenus {
		for j := range allowedMenus[i].APIs {
			allowedIDs[allowedMenus[i].APIs[j].ID] = true
		}
	}
	out := make([]model.SysAPI, 0, len(all))
	for i := range all {
		if allowedIDs[all[i].ID] {
			out = append(out, all[i])
		}
	}
	return out, nil
}

func validateMenuAPIIDs(ctx context.Context, apiIDs []uint) error {
	if len(apiIDs) == 0 {
		return nil
	}
	allowed, err := loadAssignableAPIs(ctx)
	if err != nil {
		return err
	}
	allowedIDs := make(map[uint]bool, len(allowed))
	for i := range allowed {
		allowedIDs[allowed[i].ID] = true
	}
	for _, id := range apiIDs {
		if !allowedIDs[id] {
			return fmt.Errorf("包含未授权或不存在的接口: %d", id)
		}
	}
	return nil
}

func validateRoleAPIItems(ctx context.Context, apis []RoleAPIItem) error {
	allowed, err := loadAssignableAPIs(ctx)
	if err != nil {
		return err
	}
	allowedKeys := make(map[string]bool, len(allowed))
	for i := range allowed {
		allowedKeys[roleAPIKey(allowed[i].Path, allowed[i].Method)] = true
	}
	for _, item := range apis {
		if !allowedKeys[roleAPIKey(item.Path, item.Method)] {
			return fmt.Errorf("包含未授权或不存在的接口: %s %s", item.Method, item.Path)
		}
	}
	return nil
}

func roleAPIKey(path, method string) string {
	return method + "\x00" + path
}
