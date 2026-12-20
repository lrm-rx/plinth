package service

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/repository"
	"gorm.io/gorm"
)

// policyMu 序列化所有修改全局 Casbin Enforcer（内存策略 + 数据库策略）的操作。
// 两个管理员同时给同一/不同角色分配菜单或接口时，删除-新增-落库必须原子执行，
// 否则可能互相覆盖、把内存/数据库策略改成混杂结果。
var policyMu sync.Mutex

// RoleService 处理角色管理及"角色-菜单/接口"授权业务。
// 授权变更后需要同步重建该角色在 Casbin 中的策略并清空权限缓存，保持内存策略与数据库一致。
type RoleService struct {
	roleRepo *repository.RoleRepo
	menuRepo *repository.MenuRepo
}

// NewRoleService 由 fx 注入角色与菜单仓储（SetMenus 重建策略时需要查菜单关联的接口）。
func NewRoleService(roleRepo *repository.RoleRepo, menuRepo *repository.MenuRepo) *RoleService {
	return &RoleService{roleRepo: roleRepo, menuRepo: menuRepo}
}

type CreateRoleRequest struct {
	Name   string `json:"name" binding:"required"`
	Code   string `json:"code" binding:"required"`
	Sort   int    `json:"sort"`
	Status *int8  `json:"status"`
	Remark string `json:"remark"`
}

type UpdateRoleRequest struct {
	Name   string `json:"name"`
	Sort   int    `json:"sort"`
	Status *int8  `json:"status"`
	Remark string `json:"remark"`
}

type SetRoleMenusRequest struct {
	MenuIDs []uint `json:"menu_ids" binding:"required"`
}

type SetRoleAPIsRequest struct {
	APIs []RoleAPIItem `json:"apis" binding:"required"`
}

type RoleAPIItem struct {
	Path   string `json:"path"`
	Method string `json:"method"`
}

func (s *RoleService) Create(ctx context.Context, req *CreateRoleRequest) error {
	if req.Code == model.SuperAdminRoleCode {
		return errors.New("该角色编码为系统保留，不可使用")
	}
	_, err := s.roleRepo.GetByCode(ctx, req.Code)
	if err == nil {
		return errors.New("角色编码已存在")
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	status := int8(1)
	if req.Status != nil {
		status = *req.Status
	}

	role := &model.SysRole{
		Name:   req.Name,
		Code:   req.Code,
		Sort:   req.Sort,
		Status: status,
		Remark: req.Remark,
	}
	if err := s.roleRepo.Create(ctx, role); err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return errors.New("角色编码已存在")
		}
		return err
	}
	return nil
}

func (s *RoleService) GetByID(ctx context.Context, id uint) (*model.SysRole, error) {
	return s.roleRepo.GetByID(ctx, id)
}

func (s *RoleService) Update(ctx context.Context, id uint, req *UpdateRoleRequest) error {
	role, err := s.roleRepo.GetByID(ctx, id)
	if err != nil {
		return notFoundOr(err, "角色不存在")
	}
	if role.Code == model.SuperAdminRoleCode && req.Status != nil && *req.Status == 0 {
		return errors.New("系统内置超级管理员角色不可停用")
	}
	wasEnabled := role.Status == 1

	if req.Name != "" {
		role.Name = req.Name
	}
	role.Sort = req.Sort
	if req.Status != nil {
		role.Status = *req.Status
	}
	if req.Remark != "" {
		role.Remark = req.Remark
	}
	if req.Status == nil {
		return s.roleRepo.Update(ctx, role)
	}

	policyMu.Lock()
	defer policyMu.Unlock()
	return cache.WithPolicyLock(func() error {
		if err := s.roleRepo.Update(ctx, role); err != nil {
			return err
		}
		if wasEnabled && role.Status == 0 {
			// 让现有会话真正失效，避免管理员稍后重新启用角色时旧令牌自动恢复权限。
			if err := repository.NewUserRepo().IncrementTokenVersionForRole(ctx, id); err != nil {
				return err
			}
		}
		updated, err := s.roleRepo.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if err := s.applyRolePolicyLocked(ctx, updated); err != nil {
			return reloadPolicyError("同步角色状态权限失败", err)
		}
		return s.savePolicyLocked()
	})
}

// Delete 删除角色：先删数据库记录，再同步清除该角色在 Casbin 中的策略并清空权限缓存。
// 临界区同样同时持有 policyMu 与 Redis 分布式锁，
// 避免与并发的 SetMenus/SetAPIs（同实例或跨实例）交错导致策略残留或丢更新。
func (s *RoleService) Delete(ctx context.Context, id uint) error {
	policyMu.Lock()
	defer policyMu.Unlock()

	return cache.WithPolicyLock(func() error {
		role, err := s.roleRepo.GetByID(ctx, id)
		if err != nil {
			return notFoundOr(err, "角色不存在")
		}
		if role.Code == model.SuperAdminRoleCode {
			return errors.New("系统内置超级管理员角色不可删除")
		}

		if err := s.roleRepo.Delete(ctx, id); err != nil {
			return err
		}
		if _, err := app.Enforcer.RemoveFilteredPolicy(0, rolePolicySubject(role)); err != nil {
			return reloadPolicyError("清除角色权限策略失败", err)
		}
		cache.ClearAllPermissionCache()
		return nil
	})
}

func (s *RoleService) List(ctx context.Context, page, pageSize int) ([]model.SysRole, int64, error) {
	return s.roleRepo.PageList(ctx, page, pageSize, &repository.QueryOptions{
		Order: []string{"sort ASC", "id ASC"},
	})
}

func (s *RoleService) ListAll(ctx context.Context) ([]model.SysRole, error) {
	return s.roleRepo.ListAll(ctx)
}

// SetMenus 为角色绑定菜单，并按菜单关联的 API 重建该角色在 Casbin 中的权限策略。
// 临界区 = 进程内 policyMu + Redis 分布式锁（cache.WithPolicyLock）：
//   - policyMu：同一实例内多 goroutine 串行；
//   - WithPolicyLock：多实例部署时跨进程串行，保证任何实例都不会在
//     其它实例“删除旧策略→写入新策略→落库”的中间态插入自己的改动。
func (s *RoleService) SetMenus(ctx context.Context, roleID uint, menuIDs []uint) error {
	policyMu.Lock()
	defer policyMu.Unlock()

	return cache.WithPolicyLock(func() error {
		if err := s.roleRepo.SetMenus(ctx, roleID, menuIDs); err != nil {
			return err
		}
		role, err := s.roleRepo.GetByID(ctx, roleID)
		if err != nil {
			return err
		}
		if err := s.applyRolePolicyLocked(ctx, role); err != nil {
			return reloadPolicyError("重建角色权限策略失败", err)
		}
		if err := s.savePolicyLocked(); err != nil {
			return reloadPolicyError("保存权限策略失败", err)
		}
		return nil
	})
}

// SetAPIs 直接用接口列表重建该角色的 Casbin 策略（不依赖菜单的补充授权方式）。
// 与 SetMenus 一样同时持有进程内互斥与 Redis 分布式锁。
func (s *RoleService) SetAPIs(ctx context.Context, roleID uint, apis []RoleAPIItem) error {
	if err := validateRoleAPIItems(ctx, apis); err != nil {
		return err
	}
	policyMu.Lock()
	defer policyMu.Unlock()

	return cache.WithPolicyLock(func() error {
		role, err := s.roleRepo.GetByID(ctx, roleID)
		if err != nil {
			return notFoundOr(err, "角色不存在")
		}
		subject := rolePolicySubject(role)

		if _, err := app.Enforcer.RemoveFilteredPolicy(0, subject); err != nil {
			return reloadPolicyError("清除旧权限策略失败", err)
		}
		var policies [][]string
		if role.Status == 1 {
			for _, api := range apis {
				policies = append(policies, []string{subject, api.Path, api.Method})
			}
		}
		// 同上：去除重复策略行，避免 casbin_rule 唯一约束报错。
		policies = dedupePolicies(policies)
		if len(policies) > 0 {
			if _, err := app.Enforcer.AddPolicies(policies); err != nil {
				return reloadPolicyError("写入权限策略失败", err)
			}
		}
		if err := s.savePolicyLocked(); err != nil {
			return reloadPolicyError("保存权限策略失败", err)
		}
		return nil
	})
}

// applyRolePolicyLocked 用角色当前状态与当前绑定的菜单重建其内存策略。
// 调用方必须持有 policyMu 与分布式策略锁。
func (s *RoleService) applyRolePolicyLocked(ctx context.Context, role *model.SysRole) error {
	subject := rolePolicySubject(role)
	if _, err := app.Enforcer.RemoveFilteredPolicy(0, subject); err != nil {
		return err
	}
	if role.Status != 1 || len(role.Menus) == 0 {
		return nil
	}
	menuIDs := make([]uint, 0, len(role.Menus))
	for i := range role.Menus {
		menuIDs = append(menuIDs, role.Menus[i].ID)
	}
	menus, err := s.menuRepo.GetByIDs(ctx, menuIDs)
	if err != nil {
		return err
	}
	var policies [][]string
	for i := range menus {
		// 停用菜单不能再向任何角色贡献接口权限。
		if menus[i].Status != 1 {
			continue
		}
		for _, api := range menus[i].APIs {
			policies = append(policies, []string{subject, api.Path, api.Method})
		}
	}
	policies = dedupePolicies(policies)
	if len(policies) > 0 {
		if _, err := app.Enforcer.AddPolicies(policies); err != nil {
			return err
		}
	}
	return nil
}

func (s *RoleService) savePolicyLocked() error {
	if err := app.Enforcer.SavePolicy(); err != nil {
		return err
	}
	cache.ClearAllPermissionCache()
	return nil
}

// RebuildTenantPolicies 重建当前租户全部角色的策略：菜单启用状态、菜单 API 绑定或
// 角色状态变化后调用，确保已回收的权限不会残留在 Casbin 内存/数据库中。
func (s *RoleService) RebuildTenantPolicies(ctx context.Context) error {
	policyMu.Lock()
	defer policyMu.Unlock()
	return cache.WithPolicyLock(func() error {
		roles, err := s.roleRepo.List(ctx, &repository.QueryOptions{Preloads: []string{"Menus"}})
		if err != nil {
			return err
		}
		for i := range roles {
			if err := s.applyRolePolicyLocked(ctx, &roles[i]); err != nil {
				return reloadPolicyError("重建租户角色权限策略失败", err)
			}
		}
		if err := s.savePolicyLocked(); err != nil {
			return reloadPolicyError("保存租户权限策略失败", err)
		}
		return nil
	})
}

// RemoveTenantPolicies 删除某租户全部角色的策略，供删除租户时清理。
func (s *RoleService) RemoveTenantPolicies(ctx context.Context, tenantID uint, roleCodes []string) error {
	if len(roleCodes) == 0 {
		return nil
	}
	policyMu.Lock()
	defer policyMu.Unlock()
	return cache.WithPolicyLock(func() error {
		for _, code := range roleCodes {
			if _, err := app.Enforcer.RemoveFilteredPolicy(0, fmt.Sprintf("%d:%s", tenantID, code)); err != nil {
				return reloadPolicyError("清除租户权限策略失败", err)
			}
		}
		if err := s.savePolicyLocked(); err != nil {
			return reloadPolicyError("保存租户权限策略清理结果失败", err)
		}
		return nil
	})
}

// rolePolicySubject 返回该角色在 Casbin 策略中的主体标识：租户ID:角色编码。
// 数据上角色编码仅在租户内唯一，加上租户前缀才能让不同租户的策略互不干扰。
func rolePolicySubject(role *model.SysRole) string {
	return fmt.Sprintf("%d:%s", role.TenantID, role.Code)
}

// dedupePolicies 按 (sub, obj, act) 去重策略行：
// 角色绑定的多个菜单可能引用同一接口，逐菜单展开会产生重复策略，
// 而 casbin_rule 的唯一约束会拒绝重复写入，因此写入前必须先合并。
func dedupePolicies(policies [][]string) [][]string {
	seen := make(map[string]struct{}, len(policies))
	out := make([][]string, 0, len(policies))
	for _, p := range policies {
		if len(p) < 3 {
			continue
		}
		key := p[0] + "\x00" + p[1] + "\x00" + p[2]
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	return out
}

// reloadPolicyError 包装 Casbin 写策略失败的错误；同时尝试从 DB 重新加载策略到内存，
// 尽力避免内存策略与数据库不一致。
func reloadPolicyError(operation string, cause error) error {
	if err := app.Enforcer.LoadPolicy(); err != nil {
		return fmt.Errorf("%s: %w; 回滚内存策略失败: %v", operation, cause, err)
	}
	return fmt.Errorf("%s: %w", operation, cause)
}

// GetAPIs 从 Casbin 内存策略反查该角色已授权的接口列表（策略形如 [角色, 路径, 方法]）。
func (s *RoleService) GetAPIs(ctx context.Context, roleID uint) ([]RoleAPIItem, error) {
	role, err := s.roleRepo.GetByID(ctx, roleID)
	if err != nil {
		return nil, notFoundOr(err, "角色不存在")
	}

	policies := app.Enforcer.GetFilteredPolicy(0, rolePolicySubject(role))
	items := make([]RoleAPIItem, 0, len(policies))
	for _, p := range policies {
		if len(p) >= 3 {
			items = append(items, RoleAPIItem{Path: p[1], Method: p[2]})
		}
	}
	return items, nil
}
