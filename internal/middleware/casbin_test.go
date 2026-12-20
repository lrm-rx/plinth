package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/casbin/casbin/v2"
	casbinmodel "github.com/casbin/casbin/v2/model"
	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	bizmodel "github.com/lrm-rx/plinth/internal/model"
)

// testRBACModel 是测试用的 Casbin RBAC 模型，内容与生产配置 configs/rbac_model.conf
// 完全一致：
//   - 请求三元组 r = sub, obj, act：主体是“租户ID:角色编码”、对象是 URL 路径、
//     操作是 HTTP 方法；
//   - g = _, _ 表示角色间存在继承（本测试未使用，保留语法占位）；
//   - 匹配器用 keyMatch2，允许策略中的对象带 :id 这类路径参数去匹配真实路径；
//   - 最后兜底 r.sub == "admin" 只对字面主体 admin 生效——多租户下平台超管
//     （主体 0:admin）在中间件层直接放行，租户超管的主体形如 2:admin，
//     仍需凭策略授权。
const testRBACModel = `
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

// TestCasbinRBAC 在纯内存环境下验证 CasbinRBAC 中间件：先用模型字符串构造一个
// enforcer，并临时替换全局 app.Enforcer（t.Cleanup 保证测试结束后恢复原值），
// 再通过下面的表驱动用例覆盖中间件的各个分支。
func TestCasbinRBAC(t *testing.T) {
	model, err := casbinmodel.NewModelFromString(testRBACModel)
	if err != nil {
		t.Fatalf("NewModelFromString() error = %v", err)
	}
	enforcer, err := casbin.NewEnforcer(model)
	if err != nil {
		t.Fatalf("NewEnforcer() error = %v", err)
	}
	// 中间件按 “租户ID:角色编码” 构造主体，这里用平台租户(0)下的 editor/writer。
	if _, err := enforcer.AddPolicy("0:editor", "/projects/:id", http.MethodGet); err != nil {
		t.Fatalf("AddPolicy(editor) error = %v", err)
	}
	if _, err := enforcer.AddPolicy("0:writer", "/projects/:id", http.MethodPost); err != nil {
		t.Fatalf("AddPolicy(writer) error = %v", err)
	}

	previous := app.Enforcer
	app.Enforcer = enforcer
	t.Cleanup(func() { app.Enforcer = previous })

	// 用例设计：同一路由 /projects/:id 上，editor 仅有 GET 权限、writer 仅有 POST 权限，
	// 借此覆盖「路径参数匹配」「方法维度拒绝」「多角色取任一命中」「平台超管绕过」以及
	// 「无角色一律拒绝」等关键分支。
	tests := []struct {
		name       string
		roles      []string
		method     string
		wantStatus int
	}{
		{name: "matching role and keyMatch2 path", roles: []string{"editor"}, method: http.MethodGet, wantStatus: http.StatusNoContent},
		{name: "one of multiple roles is allowed", roles: []string{"viewer", "writer"}, method: http.MethodPost, wantStatus: http.StatusNoContent},
		{name: "method is denied", roles: []string{"editor"}, method: http.MethodDelete, wantStatus: http.StatusForbidden},
		{name: "platform super admin bypasses policies", roles: []string{"admin"}, method: http.MethodDelete, wantStatus: http.StatusNoContent},
		{name: "missing roles are denied", roles: nil, method: http.MethodGet, wantStatus: http.StatusForbidden},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set(CtxTenantIDKey, bizmodel.PlatformTenantID)
				c.Set(CtxRoleCodesKey, test.roles)
				c.Next()
			})
			router.Use(CasbinRBAC())
			router.Any("/projects/:id", func(c *gin.Context) { c.Status(http.StatusNoContent) })

			request := httptest.NewRequest(test.method, "/projects/42", nil)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", recorder.Code, test.wantStatus, recorder.Body.String())
			}
		})
	}
}
