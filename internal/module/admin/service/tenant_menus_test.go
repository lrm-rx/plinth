package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/casbin/casbin/v2"
	casbinmodel "github.com/casbin/casbin/v2/model"
	fileadapter "github.com/casbin/casbin/v2/persist/file-adapter"
	"github.com/glebarez/sqlite"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/repository"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// tenantMenusTestModel 是租户菜单收敛测试用的最小 Casbin 模型。
const tenantMenusTestModel = `
[request_definition]
r = sub, obj, act

[policy_definition]
p = sub, obj, act

[role_definition]
g = _, _

[policy_effect]
e = some(where (p.eft == allow))

[matchers]
m = g(r.sub, p.sub) && keyMatch2(r.obj, p.obj) && r.act == p.act
`

// TestAssignTenantMenusConvergesWhitelist 验证“平台给租户分配菜单白名单”的收敛行为：
//  1. 提交子菜单后会自动补齐祖先目录，并把该租户超管角色绑定全集、生成策略；
//  2. 重新分配为空时，租户菜单库清空、角色绑定清空、策略被回收。
func TestAssignTenantMenusConvergesWhitelist(t *testing.T) {
	// 测试环境：sqlite 替换 app.DB；miniredis 替换缓存存储；内存 enforcer 替换 app.Enforcer。
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.SysTenant{}, &model.SysAPI{}, &model.SysMenu{}, &model.SysRole{}, &model.SysUser{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prevDB := app.DB
	app.DB = db
	t.Cleanup(func() { app.DB = prevDB })

	server := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: server.Addr()})
	prevStore := cache.GetStore()
	cache.InitStore(cache.NewRedisStore(redisClient, "assign-test:"))
	t.Cleanup(func() {
		cache.InitStore(prevStore)
		_ = redisClient.Close()
	})

	modelConfig, err := casbinmodel.NewModelFromString(tenantMenusTestModel)
	if err != nil {
		t.Fatalf("model from string: %v", err)
	}
	policyFile := filepath.Join(t.TempDir(), "policy.csv")
	if err := os.WriteFile(policyFile, nil, 0o600); err != nil {
		t.Fatalf("create policy file: %v", err)
	}
	enforcer, err := casbin.NewEnforcer(modelConfig, fileadapter.NewAdapter(policyFile))
	if err != nil {
		t.Fatalf("new enforcer: %v", err)
	}
	prevEnforcer := app.Enforcer
	app.Enforcer = enforcer
	t.Cleanup(func() { app.Enforcer = prevEnforcer })

	// 平台模板：目录“系统管理”→菜单“用户管理”；以及“平台专属”的租户管理根（应不可分配）。
	platformTenant := &model.SysTenant{ID: model.PlatformTenantID, Code: model.PlatformTenantCode, Name: "平台", Status: 1}
	if err := db.Create(platformTenant).Error; err != nil {
		t.Fatalf("create platform tenant: %v", err)
	}
	api := &model.SysAPI{ID: 1, Path: "/admin/users", Method: "GET", Group: "用户管理", Description: "用户列表"}
	if err := db.Create(api).Error; err != nil {
		t.Fatalf("create api: %v", err)
	}
	rootMenu := &model.SysMenu{ID: 1, TenantID: 0, Name: "系统管理", Path: "/system", Type: 0, Sort: 1, Status: 1, Visible: 1}
	userMenu := &model.SysMenu{ID: 2, TenantID: 0, ParentID: 1, Name: "用户管理", Path: "/system/user", Type: 1, Permission: "system:user:list", Status: 1, Visible: 1}
	platformOnlyMenu := &model.SysMenu{ID: 3, TenantID: 0, Name: "租户管理", Path: "/system/tenant", Type: 1, Permission: "system:tenant:list", Status: 1, Visible: 1}
	for _, m := range []*model.SysMenu{rootMenu, userMenu, platformOnlyMenu} {
		if err := db.Create(m).Error; err != nil {
			t.Fatalf("create menu: %v", err)
		}
	}
	if err := db.Model(userMenu).Association("APIs").Replace(api); err != nil {
		t.Fatalf("bind api: %v", err)
	}

	// 租户与超管角色。
	acme := &model.SysTenant{ID: 10, Code: "acme", Name: "示例公司", Status: 1}
	if err := db.Create(acme).Error; err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	adminRole := &model.SysRole{TenantID: 10, Name: "租户管理员", Code: model.SuperAdminRoleCode, Status: 1}
	if err := db.Create(adminRole).Error; err != nil {
		t.Fatalf("create admin role: %v", err)
	}

	svc := NewTenantService(
		repository.NewTenantRepo(),
		repository.NewRoleRepo(),
		repository.NewMenuRepo(),
		repository.NewUserRepo(),
		NewRoleService(repository.NewRoleRepo(), repository.NewMenuRepo()),
	)

	platformCtx := repository.WithTenant(context.Background(), model.PlatformTenantID)

	// 1) 分配“用户管理”，应自动补齐祖先“系统管理”。
	if err := svc.AssignTenantMenus(platformCtx, acme.ID, []uint{userMenu.ID}); err != nil {
		t.Fatalf("assign menus: %v", err)
	}
	tenantCtx := repository.WithTenant(context.Background(), acme.ID)
	menus, err := repository.NewMenuRepo().ListAll(tenantCtx)
	if err != nil {
		t.Fatalf("list tenant menus: %v", err)
	}
	if len(menus) != 2 {
		t.Fatalf("tenant menus = %d, want 2 (目录+菜单)", len(menus))
	}
	for _, m := range menus {
		if m.TemplateID == 0 {
			t.Fatalf("menu %d template_id missing", m.ID)
		}
	}
	var adminMenus []model.SysMenu
	if err := db.Model(adminRole).Association("Menus").Find(&adminMenus); err != nil {
		t.Fatalf("load admin role menus: %v", err)
	}
	if len(adminMenus) != 2 {
		t.Fatalf("admin role menus = %d, want 2", len(adminMenus))
	}
	allowed, err := enforcer.Enforce("10:admin", "/admin/users", "GET")
	if err != nil {
		t.Fatalf("enforce: %v", err)
	}
	if !allowed {
		t.Fatal("assigned menu API should be allowed for tenant admin")
	}

	// 2) 重新分配为空 → 收敛清空，策略回收。
	if err := svc.AssignTenantMenus(platformCtx, acme.ID, nil); err != nil {
		t.Fatalf("assign empty: %v", err)
	}
	menus, err = repository.NewMenuRepo().ListAll(tenantCtx)
	if err != nil {
		t.Fatalf("list tenant menus: %v", err)
	}
	if len(menus) != 0 {
		t.Fatalf("tenant menus after empty assign = %d, want 0", len(menus))
	}
	adminMenus = nil
	if err := db.Model(adminRole).Association("Menus").Find(&adminMenus); err != nil {
		t.Fatalf("load admin role menus: %v", err)
	}
	if len(adminMenus) != 0 {
		t.Fatalf("admin role menus after empty assign = %d, want 0", len(adminMenus))
	}
	allowed, err = enforcer.Enforce("10:admin", "/admin/users", "GET")
	if err != nil {
		t.Fatalf("enforce: %v", err)
	}
	if allowed {
		t.Fatal("removed menu API should no longer be allowed for tenant admin")
	}
}
