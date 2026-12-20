package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/pkg/setting"
	"github.com/lrm-rx/plinth/internal/pkg/utils"
	"github.com/lrm-rx/plinth/internal/repository"
	"gorm.io/gorm"
)

// tenantDefaultAdminPassword 是创建租户时自动生成的租户超管初始密码，
// 与平台默认管理员一致：首次登录后应要求/提醒修改。
const tenantDefaultAdminPassword = "admin123"

// platformOnlyMenuPathPrefix 是“仅平台租户可见”的菜单根路径前缀：
// 复制平台菜单模板给新租户时会整棵跳过以它为根的子树（如租户管理）。
const platformOnlyMenuPathPrefix = "/system/tenant"

// TenantService 负责租户管理（仅平台超级管理员可调用）：
// 租户 CRUD，以及创建租户时自动完成“复制平台菜单模板 → 建立租户超管角色与
// 初始账号 → 生成租户超管的完整授权策略”。
type TenantService struct {
	tenantRepo *repository.TenantRepo
	roleRepo   *repository.RoleRepo
	menuRepo   *repository.MenuRepo
	userRepo   *repository.UserRepo
	roleSvc    *RoleService
}

// NewTenantService 由 fx 注入租户/角色/菜单/用户仓储与角色服务。
func NewTenantService(
	tenantRepo *repository.TenantRepo,
	roleRepo *repository.RoleRepo,
	menuRepo *repository.MenuRepo,
	userRepo *repository.UserRepo,
	roleSvc *RoleService,
) *TenantService {
	return &TenantService{tenantRepo: tenantRepo, roleRepo: roleRepo, menuRepo: menuRepo, userRepo: userRepo, roleSvc: roleSvc}
}

type CreateTenantRequest struct {
	Code   string `json:"code" binding:"required"`
	Name   string `json:"name" binding:"required"`
	Remark string `json:"remark"`
}

type UpdateTenantRequest struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Remark string `json:"remark"`
	Status *int8  `json:"status"`
}

// List 分页返回全部租户（租户为平台级数据，不做租户过滤）。
func (s *TenantService) List(ctx context.Context, page, pageSize int) ([]model.SysTenant, int64, error) {
	if err := requirePlatformOperator(ctx); err != nil {
		return nil, 0, err
	}
	return s.tenantRepo.PageList(ctx, page, pageSize, &repository.QueryOptions{
		Order: []string{"id ASC"},
	})
}

func (s *TenantService) GetByID(ctx context.Context, id uint) (*model.SysTenant, error) {
	if err := requirePlatformOperator(ctx); err != nil {
		return nil, err
	}
	t, err := s.tenantRepo.GetByID(ctx, id)
	if err != nil {
		return nil, notFoundOr(err, "租户不存在")
	}
	return t, nil
}

// Create 创建租户并完成初始化：租户行、租户超管角色、复制菜单、初始管理员账号
// 与默认配置都在“同一事务”内完成（避免失败留下半成品租户）；
// 事务提交后再为超管角色同步 Casbin 授权策略（Casbin 与数据库事务相互独立）。
func (s *TenantService) Create(ctx context.Context, req *CreateTenantRequest) (*model.SysTenant, error) {
	if err := requirePlatformOperator(ctx); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(req.Code)
	if err := validateTenantCode(code); err != nil {
		return nil, err
	}
	if _, err := s.tenantRepo.GetByCode(ctx, code); err == nil {
		return nil, errors.New("租户编码已存在")
	}

	tenant := &model.SysTenant{
		Code:   code,
		Name:   strings.TrimSpace(req.Name),
		Status: 1,
		Remark: req.Remark,
	}
	if tenant.Name == "" {
		return nil, errors.New("租户名称不能为空")
	}

	var roleID uint
	var menuIDs []uint
	err := repository.Transaction(ctx, func(txctx context.Context) error {
		// 先写租户行（ID 由数据库分配）。
		if err := s.tenantRepo.Create(txctx, tenant); err != nil {
			// 两个管理员同时创建同编码租户时，由全局唯一索引兜底，
			// 把重复键映射成友好错误，而不是回滚报"初始化失败"。
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return errors.New("租户编码已存在")
			}
			return err
		}
		role, ids, err := s.provisionTenantData(txctx, tenant)
		if err != nil {
			return err
		}
		roleID = role.ID
		menuIDs = ids
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("租户初始化失败: %w", err)
	}

	// 事务提交后同步授权策略（主体为 租户ID:admin，见 rolePolicySubject）。
	// Casbin 与数据库事务相互独立，若此处失败则自动清理刚创建的租户数据并返回错误，
	// 保证“创建租户”对调用方整体原子：失败后刷新列表不应看到半成品租户。
	if err := s.roleSvc.SetMenus(repository.WithTenant(ctx, tenant.ID), roleID, menuIDs); err != nil {
		_ = repository.PurgeTenantData(ctx, tenant.ID)
		_ = s.tenantRepo.HardDelete(ctx, tenant.ID)
		return nil, fmt.Errorf("租户初始化失败: %w", err)
	}

	app.Log.Infof("tenant [%s] provisioned with admin role and account [%s]", tenant.Code, "admin")
	app.Log.Warnf("tenant [%s] 初始管理员 admin/%s 已创建，请通知租户管理员尽快修改密码", tenant.Code, tenantDefaultAdminPassword)
	return tenant, nil
}

// provisionTenantData 在事务上下文内完成新建租户的数据初始化（供 Create 的事务闭包调用）：
//  1. 创建租户超管角色（code=admin）；
//  2. 复制平台菜单模板（跳过平台专属的“租户管理”子树）；
//  3. 创建初始管理员账号（admin/admin123）并绑定超管角色；
//  4. 为本租户种入注册表中的默认配置并预热缓存。
//
// 返回超管角色与新建菜单 ID 列表，供调用方在事务提交后同步 Casbin 策略。
func (s *TenantService) provisionTenantData(ctx context.Context, tenant *model.SysTenant) (*model.SysRole, []uint, error) {
	role := &model.SysRole{
		TenantID: tenant.ID,
		Name:     "租户管理员",
		Code:     model.SuperAdminRoleCode,
		Sort:     0,
		Status:   1,
		Remark:   "租户超级管理员，可配置本租户的全部系统",
	}
	if err := s.roleRepo.Create(ctx, role); err != nil {
		return nil, nil, err
	}

	ids, err := s.clonePlatformMenus(ctx, tenant.ID)
	if err != nil {
		return nil, nil, err
	}

	hashed, err := utils.HashPassword(tenantDefaultAdminPassword)
	if err != nil {
		return nil, nil, err
	}
	adminUser := &model.SysUser{
		TenantID: tenant.ID,
		Username: "admin",
		Password: hashed,
		Nickname: fmt.Sprintf("%s管理员", tenant.Name),
		Status:   1,
		Roles:    []model.SysRole{*role},
	}
	if err := s.userRepo.Create(ctx, adminUser); err != nil {
		return nil, nil, err
	}
	// 为本租户种入注册表中的默认配置并预热其缓存（与平台租户初始化同源）。
	if err := setting.Seed(repository.WithTenant(ctx, tenant.ID)); err != nil {
		return nil, nil, err
	}
	return role, ids, nil
}

// clonePlatformMenus 复制平台租户(tenant_id=0)的菜单模板到新租户：
// 平台专属子树（platformOnlyMenuPathPrefix 为根的“租户管理”）整棵跳过；
// 复制时保持树形结构（ParentID 重新映射）并复用全局接口字典的 API 关联。
func (s *TenantService) clonePlatformMenus(ctx context.Context, tenantID uint) ([]uint, error) {
	// 读取平台模板（含菜单绑定的接口）。
	platformCtx := repository.WithTenant(ctx, model.PlatformTenantID)
	template, err := s.menuRepo.ListAll(platformCtx)
	if err != nil {
		return nil, err
	}
	if len(template) == 0 {
		return nil, errors.New("平台菜单模板为空，无法初始化租户")
	}
	allIDs := make([]uint, 0, len(template))
	for i := range template {
		allIDs = append(allIDs, template[i].ID)
	}
	tplWithAPIs, err := s.menuRepo.GetByIDs(platformCtx, allIDs)
	if err != nil {
		return nil, err
	}

	// 计算需要排除的节点（平台专属子树根及其全部子孙）。
	excluded := excludedPlatformMenus(tplWithAPIs)

	// 复制：老 ID → 新 ID 映射，用于重写 ParentID。
	// 注意：写入侧必须使用“新租户”的上下文（而非调用方可能携带的平台租户），
	// 否则仓储的租户过滤/回填会作用到错误的租户上。
	newCtx := repository.WithTenant(ctx, tenantID)
	idMap := make(map[uint]uint, len(tplWithAPIs))
	var createdIDs []uint

	for _, m := range tplWithAPIs {
		if excluded[m.ID] {
			continue
		}
		copy := m
		copy.ID = 0
		copy.TenantID = tenantID
		copy.TemplateID = m.ID // 记录平台模板来源，供“平台给租户分配菜单白名单”映射使用
		copy.ParentID = idMap[m.ParentID]
		if err := s.menuRepo.Create(newCtx, &copy); err != nil {
			return nil, err
		}
		idMap[m.ID] = copy.ID
		createdIDs = append(createdIDs, copy.ID)

		// 复用接口字典：把原模板菜单绑定的全局 API ID 关联到新菜单。
		apiIDs := make([]uint, 0, len(m.APIs))
		for _, api := range m.APIs {
			apiIDs = append(apiIDs, api.ID)
		}
		if len(apiIDs) > 0 {
			if err := s.menuRepo.SetAPIs(newCtx, copy.ID, apiIDs); err != nil {
				return nil, err
			}
		}
	}
	return createdIDs, nil
}

// excludedPlatformMenus 返回应当从模板中排除的菜单 ID 集合：
// 以 platformOnlyMenuPathPrefix 为路径根的节点整棵跳过（其子孙也排除）。
func excludedPlatformMenus(menus []model.SysMenu) map[uint]bool {
	excluded := make(map[uint]bool)
	// 第一次遍历：找出平台专属子树的根。
	roots := make(map[uint]bool)
	parent := make(map[uint]uint)
	pathOf := make(map[uint]string)
	for i := range menus {
		m := &menus[i]
		parent[m.ID] = m.ParentID
		pathOf[m.ID] = m.Path
	}
	for i := range menus {
		if strings.HasPrefix(menus[i].Path, platformOnlyMenuPathPrefix) && menus[i].ParentID == 0 {
			roots[menus[i].ID] = true
		}
	}
	// 第二次遍历：自身是平台专属根，或祖先链上存在平台专属根，则排除。
	for i := range menus {
		cur := menus[i].ID
		for cur != 0 {
			if roots[cur] {
				excluded[menus[i].ID] = true
				break
			}
			cur = parent[cur]
		}
	}
	return excluded
}

func (s *TenantService) Update(ctx context.Context, id uint, req *UpdateTenantRequest) error {
	if err := requirePlatformOperator(ctx); err != nil {
		return err
	}
	tenant, err := s.tenantRepo.GetByID(ctx, id)
	if err != nil {
		return notFoundOr(err, "租户不存在")
	}
	if tenant.ID == model.PlatformTenantID {
		return errors.New("平台租户不可修改，请联系系统维护")
	}

	// 支持修改租户编码：格式校验 + 唯一性校验（排除自身）。
	code := strings.TrimSpace(req.Code)
	if code != "" && code != tenant.Code {
		if err := validateTenantCode(code); err != nil {
			return err
		}
		if existing, err := s.tenantRepo.GetByCode(ctx, code); err == nil && existing.ID != tenant.ID {
			return errors.New("租户编码已存在")
		}
		tenant.Code = code
	}

	if req.Name != "" {
		tenant.Name = req.Name
	}
	if req.Remark != "" {
		tenant.Remark = req.Remark
	}
	if req.Status != nil {
		tenant.Status = *req.Status
	}
	if err := s.tenantRepo.Update(ctx, tenant, "Code", "Name", "Remark", "Status"); err != nil {
		// 唯一索引兜底（并发修改成同一编码时）
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return errors.New("租户编码已存在")
		}
		return err
	}
	if req.Status != nil && *req.Status == 0 {
		if err := s.userRepo.IncrementTokenVersionForTenant(ctx, tenant.ID); err != nil {
			return err
		}
		cache.ClearAllPermissionCache()
	}
	return nil
}

func (s *TenantService) Delete(ctx context.Context, id uint) error {
	if err := requirePlatformOperator(ctx); err != nil {
		return err
	}
	tenant, err := s.tenantRepo.GetByID(ctx, id)
	if err != nil {
		return notFoundOr(err, "租户不存在")
	}
	if tenant.ID == model.PlatformTenantID {
		return errors.New("平台租户不可删除")
	}
	roles, err := s.roleRepo.List(repository.WithTenant(ctx, id), &repository.QueryOptions{})
	if err != nil {
		return err
	}
	if err := repository.PurgeTenantData(ctx, id); err != nil {
		return err
	}
	if err := s.tenantRepo.Delete(ctx, id); err != nil {
		return err
	}
	roleCodes := make([]string, 0, len(roles))
	for i := range roles {
		roleCodes = append(roleCodes, roles[i].Code)
	}
	return s.roleSvc.RemoveTenantPolicies(ctx, id, roleCodes)
}

// validateTenantCode 校验租户编码格式：2~32 位小写字母/数字/下划线/连字符。
func validateTenantCode(code string) error {
	if len(code) < 2 || len(code) > 32 {
		return errors.New("租户编码长度须为 2~32 位")
	}
	for _, r := range code {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return errors.New("租户编码只能包含小写字母、数字、下划线与连字符")
		}
	}
	return nil
}

// requirePlatformOperator 校验调用方处于平台租户（或未携带租户的内部调用）。
// 租户管理接口只允许平台超级管理员使用——请求带租户且租户非 0 时直接拒绝。
func requirePlatformOperator(ctx context.Context) error {
	if tid, ok := repository.TenantFrom(ctx); ok && tid != model.PlatformTenantID {
		return errors.New("仅平台超级管理员可进行该操作")
	}
	return nil
}
