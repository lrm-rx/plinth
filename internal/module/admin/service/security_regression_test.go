package service

import (
	"context"
	"testing"

	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/repository"
)

func setupSecurityServiceTest(t *testing.T) {
	t.Helper()
	setupRolePolicyTestEnvironment(t)
	if err := app.DB.AutoMigrate(&model.SysTenant{}, &model.SysUser{}, &model.SysConfig{}); err != nil {
		t.Fatalf("migrate extra security tables: %v", err)
	}
}

func TestTenantCanOnlyBindAssignedAPIsAndReadRolePolicies(t *testing.T) {
	setupSecurityServiceTest(t)
	ctx := context.Background()
	tenant := model.SysTenant{ID: 10, Code: "acme", Name: "Acme", Status: 1}
	if err := app.DB.Create(&tenant).Error; err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	allowedAPI := model.SysAPI{Path: "/admin/users", Method: "GET", Group: "用户管理", Description: "用户列表"}
	platformAPI := model.SysAPI{Path: "/admin/tenants", Method: "GET", Group: "租户管理", Description: "租户列表"}
	if err := app.DB.Create(&allowedAPI).Error; err != nil {
		t.Fatalf("create allowed API: %v", err)
	}
	if err := app.DB.Create(&platformAPI).Error; err != nil {
		t.Fatalf("create platform API: %v", err)
	}
	platformMenu := model.SysMenu{ID: 20, TenantID: 0, Name: "用户管理", Path: "/system/user", Type: 1, Status: 1, Visible: 1}
	tenantMenu := model.SysMenu{ID: 30, TenantID: tenant.ID, TemplateID: 20, Name: "用户管理", Path: "/system/user", Type: 1, Status: 1, Visible: 1}
	if err := app.DB.Create(&platformMenu).Error; err != nil {
		t.Fatalf("create platform menu: %v", err)
	}
	if err := app.DB.Create(&tenantMenu).Error; err != nil {
		t.Fatalf("create tenant menu: %v", err)
	}
	if err := app.DB.Model(&platformMenu).Association("APIs").Replace(&allowedAPI); err != nil {
		t.Fatalf("bind platform menu API: %v", err)
	}
	if err := app.DB.Model(&tenantMenu).Association("APIs").Replace(&allowedAPI); err != nil {
		t.Fatalf("bind tenant menu API: %v", err)
	}
	role := model.SysRole{TenantID: tenant.ID, Name: "Tenant Admin", Code: model.SuperAdminRoleCode, Status: 1}
	if err := app.DB.Create(&role).Error; err != nil {
		t.Fatalf("create tenant role: %v", err)
	}

	tenantCtx := repository.WithTenant(ctx, tenant.ID)
	menuSvc := NewMenuService(repository.NewMenuRepo(), repository.NewRoleRepo(), repository.NewUserRepo())
	if err := menuSvc.Create(tenantCtx, &CreateMenuRequest{Name: "越权菜单", APIIDs: []uint{platformAPI.ID}}); err == nil {
		t.Fatal("tenant menu create accepted a platform-only API")
	}
	if err := menuSvc.Create(tenantCtx, &CreateMenuRequest{Name: "合法菜单", APIIDs: []uint{allowedAPI.ID}}); err != nil {
		t.Fatalf("tenant menu create rejected an assigned API: %v", err)
	}

	roleSvc := NewRoleService(repository.NewRoleRepo(), repository.NewMenuRepo())
	if err := roleSvc.SetAPIs(tenantCtx, role.ID, []RoleAPIItem{{Path: platformAPI.Path, Method: platformAPI.Method}}); err == nil {
		t.Fatal("tenant role SetAPIs accepted a platform-only API")
	}
	if err := roleSvc.SetAPIs(tenantCtx, role.ID, []RoleAPIItem{{Path: allowedAPI.Path, Method: allowedAPI.Method}}); err != nil {
		t.Fatalf("tenant role SetAPIs rejected an assigned API: %v", err)
	}
	items, err := roleSvc.GetAPIs(tenantCtx, role.ID)
	if err != nil {
		t.Fatalf("GetAPIs() error = %v", err)
	}
	if len(items) != 1 || items[0].Path != allowedAPI.Path || items[0].Method != allowedAPI.Method {
		t.Fatalf("GetAPIs() = %+v, want the assigned user-list API", items)
	}
	allowed, err := app.Enforcer.Enforce("10:admin", allowedAPI.Path, allowedAPI.Method)
	if err != nil || !allowed {
		t.Fatalf("assigned API enforce = %v, %v; want true", allowed, err)
	}
	allowed, err = app.Enforcer.Enforce("10:admin", platformAPI.Path, platformAPI.Method)
	if err != nil || allowed {
		t.Fatalf("platform-only API enforce = %v, %v; want false", allowed, err)
	}
}

func TestDisableRoleAndMenuRevokeAndRestorePolicies(t *testing.T) {
	setupSecurityServiceTest(t)
	ctx := context.Background()
	role := model.SysRole{Name: "Editor", Code: "editor", Status: 1}
	if err := app.DB.Create(&role).Error; err != nil {
		t.Fatalf("create role: %v", err)
	}
	api := model.SysAPI{Path: "/admin/users", Method: "GET", Group: "user"}
	if err := app.DB.Create(&api).Error; err != nil {
		t.Fatalf("create API: %v", err)
	}
	menu := model.SysMenu{Name: "用户查看", Type: 2, Status: 1, Visible: 1}
	if err := app.DB.Create(&menu).Error; err != nil {
		t.Fatalf("create menu: %v", err)
	}
	if err := app.DB.Model(&menu).Association("APIs").Replace(&api); err != nil {
		t.Fatalf("bind menu API: %v", err)
	}

	roleSvc := NewRoleService(repository.NewRoleRepo(), repository.NewMenuRepo())
	if err := roleSvc.SetMenus(ctx, role.ID, []uint{menu.ID}); err != nil {
		t.Fatalf("SetMenus() error = %v", err)
	}
	assertEnforced(t, app.Enforcer, "0:editor", api.Path, api.Method, true)

	disabled := int8(0)
	if err := roleSvc.Update(ctx, role.ID, &UpdateRoleRequest{Name: role.Name, Status: &disabled}); err != nil {
		t.Fatalf("disable role: %v", err)
	}
	assertEnforced(t, app.Enforcer, "0:editor", api.Path, api.Method, false)
	items, err := roleSvc.GetAPIs(ctx, role.ID)
	if err != nil {
		t.Fatalf("GetAPIs(disabled) error = %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("GetAPIs(disabled) = %+v, want empty", items)
	}

	enabled := int8(1)
	if err := roleSvc.Update(ctx, role.ID, &UpdateRoleRequest{Name: role.Name, Status: &enabled}); err != nil {
		t.Fatalf("enable role: %v", err)
	}
	assertEnforced(t, app.Enforcer, "0:editor", api.Path, api.Method, true)

	menuSvc := NewMenuService(repository.NewMenuRepo(), repository.NewRoleRepo(), repository.NewUserRepo())
	apiIDs := []uint{api.ID}
	if err := menuSvc.Update(ctx, menu.ID, &UpdateMenuRequest{Name: menu.Name, Sort: menu.Sort, Type: menu.Type, Visible: menu.Visible, Status: 0, APIIDs: &apiIDs}); err != nil {
		t.Fatalf("disable menu: %v", err)
	}
	assertEnforced(t, app.Enforcer, "0:editor", api.Path, api.Method, false)

	if err := menuSvc.Update(ctx, menu.ID, &UpdateMenuRequest{Name: menu.Name, Sort: menu.Sort, Type: menu.Type, Visible: menu.Visible, Status: 1, APIIDs: &apiIDs}); err != nil {
		t.Fatalf("enable menu: %v", err)
	}
	assertEnforced(t, app.Enforcer, "0:editor", api.Path, api.Method, true)
}

func TestSuperAdminRoleCannotBeDisabled(t *testing.T) {
	setupSecurityServiceTest(t)
	role := model.SysRole{TenantID: model.PlatformTenantID, Name: "Super Admin", Code: model.SuperAdminRoleCode, Status: 1}
	if err := app.DB.Create(&role).Error; err != nil {
		t.Fatalf("create super admin role: %v", err)
	}
	disabled := int8(0)
	roleSvc := NewRoleService(repository.NewRoleRepo(), repository.NewMenuRepo())
	if err := roleSvc.Update(context.Background(), role.ID, &UpdateRoleRequest{Name: role.Name, Status: &disabled}); err == nil {
		t.Fatal("super admin role was disabled")
	}
	var stored model.SysRole
	if err := app.DB.First(&stored, role.ID).Error; err != nil {
		t.Fatalf("reload role: %v", err)
	}
	if stored.Status != 1 {
		t.Fatalf("super admin role status = %d, want 1", stored.Status)
	}
}

func TestLoginErrorCarriesResolvedTenantID(t *testing.T) {
	setupAuthTestEnvironment(t)
	tenant := model.SysTenant{Code: "acme", Name: "Acme", Status: 1}
	if err := app.DB.Create(&tenant).Error; err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	createAuthTestUser(t, "tenant-user", "correct-password", tenant.ID)
	svc := newAuthTestService()
	_, err := svc.attemptLogin(context.Background(), tenant.ID, tenant.Code,
		&LoginRequest{Username: "tenant-user", Password: "wrong-password"}, "10.0.0.1")
	if err == nil {
		t.Fatal("wrong password unexpectedly succeeded")
	}
	if got := LoginErrorTenantID(err); got != tenant.ID {
		t.Fatalf("LoginErrorTenantID() = %d, want %d (err=%v)", got, tenant.ID, err)
	}
}
