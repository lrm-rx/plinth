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

// rolePolicyTestModel 是测试专用的 Casbin 模型：
// 请求与策略均为 (sub, obj, act) 三元组；matcher 中 keyMatch2 支持路径参数匹配
// （策略 /admin/users/:id 可命中实际请求 /admin/users/42），
// 且 r.sub == "admin" 时直接放行（模拟超管兜底）。
const rolePolicyTestModel = `
[request_definition]
r = sub, obj, act

[policy_definition]
p = sub, obj, act

[role_definition]
g = _, _

[policy_effect]
e = some(where (p.eft == allow))

[matchers]
m = g(r.sub, p.sub) && keyMatch2(r.obj, p.obj) && r.act == p.act || r.sub == "admin"
`

// TestSetMenusSynchronizesCasbinPolicies 验证"角色分配菜单后自动同步 Casbin 策略"：
// 菜单关联的 API 会写入该角色策略（授权即时生效），换绑菜单后旧策略被清除、新策略生效；
// 最后用一个新的 Enforcer 从策略文件重新加载，确认策略确实已持久化。
func TestSetMenusSynchronizesCasbinPolicies(t *testing.T) {
	policyFile := setupRolePolicyTestEnvironment(t)
	ctx := context.Background()

	role := model.SysRole{Name: "Editor", Code: "editor", Status: 1}
	if err := app.DB.Create(&role).Error; err != nil {
		t.Fatalf("create role: %v", err)
	}
	readAPI := model.SysAPI{Path: "/admin/users/:id", Method: "GET", Group: "user"}
	writeAPI := model.SysAPI{Path: "/admin/configs", Method: "PUT", Group: "config"}
	if err := app.DB.Create(&readAPI).Error; err != nil {
		t.Fatalf("create read API: %v", err)
	}
	if err := app.DB.Create(&writeAPI).Error; err != nil {
		t.Fatalf("create write API: %v", err)
	}
	readMenu := model.SysMenu{Name: "用户查看", Type: 2, Status: 1, Visible: 1}
	writeMenu := model.SysMenu{Name: "配置保存", Type: 2, Status: 1, Visible: 1}
	if err := app.DB.Create(&readMenu).Error; err != nil {
		t.Fatalf("create read menu: %v", err)
	}
	if err := app.DB.Create(&writeMenu).Error; err != nil {
		t.Fatalf("create write menu: %v", err)
	}
	if err := app.DB.Model(&readMenu).Association("APIs").Replace(&readAPI); err != nil {
		t.Fatalf("associate read API: %v", err)
	}
	if err := app.DB.Model(&writeMenu).Association("APIs").Replace(&writeAPI); err != nil {
		t.Fatalf("associate write API: %v", err)
	}

	// 仓储在测试环境里读取被替换的 app.DB 全局句柄（见 setupRolePolicyTestEnvironment）。
	service := NewRoleService(repository.NewRoleRepo(), repository.NewMenuRepo())
	if err := service.SetMenus(ctx, role.ID, []uint{readMenu.ID}); err != nil {
		t.Fatalf("SetMenus(read) error = %v", err)
	}
	// 测试环境未指定租户，角色落在平台租户(0)，策略主体为 "0:editor"。
	subject := "0:editor"
	assertEnforced(t, app.Enforcer, subject, "/admin/users/42", "GET", true)
	assertEnforced(t, app.Enforcer, subject, "/admin/configs", "PUT", false)

	if err := service.SetMenus(ctx, role.ID, []uint{writeMenu.ID}); err != nil {
		t.Fatalf("SetMenus(write) error = %v", err)
	}
	assertEnforced(t, app.Enforcer, subject, "/admin/users/42", "GET", false)
	assertEnforced(t, app.Enforcer, subject, "/admin/configs", "PUT", true)

	var associatedMenus []model.SysMenu
	if err := app.DB.Model(&role).Association("Menus").Find(&associatedMenus); err != nil {
		t.Fatalf("load role menus: %v", err)
	}
	if len(associatedMenus) != 1 || associatedMenus[0].ID != writeMenu.ID {
		t.Fatalf("associated menus = %+v", associatedMenus)
	}

	reloaded := newFileEnforcer(t, policyFile)
	assertEnforced(t, reloaded, subject, "/admin/configs", "PUT", true)
}

// setupRolePolicyTestEnvironment 搭建一套与全局隔离的测试环境：
// 1) 内存 SQLite 替换 app.DB；2) miniredis 替换全局缓存存储；
// 3) 基于临时策略文件的 Casbin Enforcer 替换 app.Enforcer。
// 全部通过 t.Cleanup 在用例结束时还原，避免影响其他测试。
func setupRolePolicyTestEnvironment(t *testing.T) string {
	t.Helper()

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open SQLite: %v", err)
	}
	if err := db.AutoMigrate(&model.SysRole{}, &model.SysMenu{}, &model.SysAPI{}); err != nil {
		t.Fatalf("AutoMigrate() error = %v", err)
	}
	previousDB := app.DB
	app.DB = db
	t.Cleanup(func() { app.DB = previousDB })

	server := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previousStore := cache.GetStore()
	cache.InitStore(cache.NewRedisStore(redisClient, "role-test:"))
	t.Cleanup(func() {
		cache.InitStore(previousStore)
		_ = redisClient.Close()
	})

	policyFile := filepath.Join(t.TempDir(), "policy.csv")
	if err := os.WriteFile(policyFile, nil, 0o600); err != nil {
		t.Fatalf("create policy file: %v", err)
	}
	previousEnforcer := app.Enforcer
	app.Enforcer = newFileEnforcer(t, policyFile)
	t.Cleanup(func() { app.Enforcer = previousEnforcer })
	return policyFile
}

// newFileEnforcer 用测试模型字符串 + 文件适配器新建一个 Casbin Enforcer，
// 策略文件由调用方传入（每次新建都会从该文件读取既有策略）。
func newFileEnforcer(t *testing.T, policyFile string) *casbin.Enforcer {
	t.Helper()

	modelConfig, err := casbinmodel.NewModelFromString(rolePolicyTestModel)
	if err != nil {
		t.Fatalf("NewModelFromString() error = %v", err)
	}
	enforcer, err := casbin.NewEnforcer(modelConfig, fileadapter.NewAdapter(policyFile))
	if err != nil {
		t.Fatalf("NewEnforcer() error = %v", err)
	}
	return enforcer
}

// assertEnforced 断言 enforcer 对 (role, path, method) 的鉴权结果与 want 一致，
// 相当于把测试里反复出现的"Enforce + 比较结果"样板代码收拢成一个辅助函数。
func assertEnforced(t *testing.T, enforcer *casbin.Enforcer, role, path, method string, want bool) {
	t.Helper()

	got, err := enforcer.Enforce(role, path, method)
	if err != nil {
		t.Fatalf("Enforce(%q, %q, %q) error = %v", role, path, method, err)
	}
	if got != want {
		t.Fatalf("Enforce(%q, %q, %q) = %v, want %v", role, path, method, got, want)
	}
}
