package service

import (
	"context"
	"errors"

	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/repository"
)

// MenuService 负责菜单与权限相关业务：菜单 CRUD、菜单树构建，
// 以及"按用户汇总其角色下分配的菜单/权限标识"（多角色取并集去重）。
type MenuService struct {
	menuRepo *repository.MenuRepo
	roleRepo *repository.RoleRepo
	userRepo *repository.UserRepo
	roleSvc  *RoleService
}

// NewMenuService 由 fx 注入菜单/角色/用户仓储（汇总用户菜单与权限时需要查用户角色）。
func NewMenuService(menuRepo *repository.MenuRepo, roleRepo *repository.RoleRepo, userRepo *repository.UserRepo) *MenuService {
	return &MenuService{menuRepo: menuRepo, roleRepo: roleRepo, userRepo: userRepo, roleSvc: NewRoleService(roleRepo, menuRepo)}
}

type CreateMenuRequest struct {
	ParentID   uint   `json:"parent_id"`
	Name       string `json:"name" binding:"required"`
	Path       string `json:"path"`
	Component  string `json:"component"`
	Icon       string `json:"icon"`
	Sort       int    `json:"sort"`
	Type       int8   `json:"type"`
	Permission string `json:"permission"`
	Visible    int8   `json:"visible"`
	Status     int8   `json:"status"`
	APIIDs     []uint `json:"api_ids"`
}

type UpdateMenuRequest struct {
	ParentID   *uint   `json:"parent_id"`
	Name       string  `json:"name"`
	Path       string  `json:"path"`
	Component  string  `json:"component"`
	Icon       string  `json:"icon"`
	Sort       int     `json:"sort"`
	Type       int8    `json:"type"`
	Permission string  `json:"permission"`
	Visible    int8    `json:"visible"`
	Status     int8    `json:"status"`
	APIIDs     *[]uint `json:"api_ids"`
}

func (s *MenuService) Create(ctx context.Context, req *CreateMenuRequest) error {
	if err := validateMenuAPIIDs(ctx, req.APIIDs); err != nil {
		return err
	}
	menu := &model.SysMenu{
		ParentID:   req.ParentID,
		Name:       req.Name,
		Path:       req.Path,
		Component:  req.Component,
		Icon:       req.Icon,
		Sort:       req.Sort,
		Type:       req.Type,
		Permission: req.Permission,
		Visible:    req.Visible,
		Status:     req.Status,
	}
	return repository.Transaction(ctx, func(ctx context.Context) error {
		if err := s.menuRepo.Create(ctx, menu); err != nil {
			return err
		}
		if len(req.APIIDs) > 0 {
			return s.menuRepo.SetAPIs(ctx, menu.ID, req.APIIDs)
		}
		return nil
	})
}

func (s *MenuService) GetByID(ctx context.Context, id uint) (*model.SysMenu, error) {
	return s.menuRepo.GetByID(ctx, id)
}

func (s *MenuService) Update(ctx context.Context, id uint, req *UpdateMenuRequest) error {
	if req.APIIDs != nil {
		if err := validateMenuAPIIDs(ctx, *req.APIIDs); err != nil {
			return err
		}
	}
	menu, err := s.menuRepo.GetByID(ctx, id)
	if err != nil {
		return notFoundOr(err, "菜单不存在")
	}

	if req.ParentID != nil {
		menu.ParentID = *req.ParentID
	}
	if req.Name != "" {
		menu.Name = req.Name
	}
	if req.Path != "" {
		menu.Path = req.Path
	}
	if req.Component != "" {
		menu.Component = req.Component
	}
	if req.Icon != "" {
		menu.Icon = req.Icon
	}
	menu.Sort = req.Sort
	menu.Type = req.Type
	if req.Permission != "" {
		menu.Permission = req.Permission
	}
	menu.Visible = req.Visible
	menu.Status = req.Status

	if err := repository.Transaction(ctx, func(ctx context.Context) error {
		if err := s.menuRepo.Update(ctx, menu); err != nil {
			return err
		}
		if req.APIIDs != nil {
			return s.menuRepo.SetAPIs(ctx, id, *req.APIIDs)
		}
		return nil
	}); err != nil {
		return err
	}
	// 菜单启停或 API 绑定变化会影响已绑定该菜单的角色，必须同步重建策略。
	return s.roleSvc.RebuildTenantPolicies(ctx)
}

func (s *MenuService) Delete(ctx context.Context, id uint) error {
	has, err := s.menuRepo.HasChildren(ctx, id)
	if err != nil {
		return err
	}
	if has {
		return errors.New("存在子菜单，无法删除")
	}
	if err := s.menuRepo.Delete(ctx, id); err != nil {
		return err
	}
	return s.roleSvc.RebuildTenantPolicies(ctx)
}

func (s *MenuService) GetTree(ctx context.Context) ([]*model.SysMenu, error) {
	menus, err := s.menuRepo.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	return repository.BuildMenuTree(menus, 0), nil
}

// GetUserMenuTree 返回某用户可看到的菜单树：取该用户所有角色被分配菜单的并集，
// 只保留可见(Visible=1)、启用(Status=1)的目录(0)/菜单(1)，再组装成树。
func (s *MenuService) GetUserMenuTree(ctx context.Context, userID uint) ([]*model.SysMenu, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, notFoundOr(err, "用户不存在")
	}

	menuIDSet := make(map[uint]bool)
	for _, role := range user.Roles {
		if role.Status != 1 {
			continue
		}
		menus, err := s.roleRepo.GetMenusByRoleID(ctx, role.ID)
		if err != nil {
			continue
		}
		for _, m := range menus {
			menuIDSet[m.ID] = true
		}
	}

	if len(menuIDSet) == 0 {
		return []*model.SysMenu{}, nil
	}

	ids := make([]uint, 0, len(menuIDSet))
	for id := range menuIDSet {
		ids = append(ids, id)
	}

	menus, err := s.menuRepo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	// 只保留目录(0)与菜单(1)，且可见、启用（按钮不进左侧导航）
	visible := make([]model.SysMenu, 0, len(menus))
	for _, m := range menus {
		if m.Type <= 1 && m.Visible == 1 && m.Status == 1 {
			visible = append(visible, m)
		}
	}

	return repository.BuildMenuTree(visible, 0), nil
}

// GetUserPermissions 返回用户拥有的全部权限标识（含按钮级权限）。
func (s *MenuService) GetUserPermissions(ctx context.Context, userID uint) ([]string, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, notFoundOr(err, "用户不存在")
	}

	// 超级管理员拥有全部权限：直接返回通配符 "*"
	for _, role := range user.Roles {
		if role.Status == 1 && role.Code == model.SuperAdminRoleCode {
			return []string{"*"}, nil
		}
	}

	menuIDSet := make(map[uint]bool)
	for _, role := range user.Roles {
		if role.Status != 1 {
			continue
		}
		menus, err := s.roleRepo.GetMenusByRoleID(ctx, role.ID)
		if err != nil {
			continue
		}
		for _, m := range menus {
			menuIDSet[m.ID] = true
		}
	}

	if len(menuIDSet) == 0 {
		return []string{}, nil
	}

	ids := make([]uint, 0, len(menuIDSet))
	for id := range menuIDSet {
		ids = append(ids, id)
	}

	menus, err := s.menuRepo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	perms := make([]string, 0)
	for _, m := range menus {
		if m.Permission != "" && m.Status == 1 {
			perms = append(perms, m.Permission)
		}
	}
	return perms, nil
}
