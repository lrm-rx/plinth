// Package errcode 定义统一的业务错误码：业务码与 HTTP 状态码相互独立，
// 约定 0 表示成功、非 0 表示失败，各业务域分段见下方常量注释。
package errcode

// 业务错误码约定：
// 0 表示成功，非 0 表示失败；码值按业务域分段——
// 1xxxx 通用错误、2xxxx 用户模块、3xxxx 令牌模块、4xxxx 角色模块、5xxxx 菜单模块、6xxxx 租户模块。
const (
	Success         = 0
	ErrServer       = 10000
	ErrParam        = 10001
	ErrNotFound     = 10002
	ErrUnauthorized = 10003
	ErrForbidden    = 10004
	// ErrTooManyRequests 表示请求过于频繁（按 IP 的登录 / 验证码限流触发）。
	ErrTooManyRequests = 10005

	ErrUserExist     = 20001
	ErrUserNotFound  = 20002
	ErrPasswordWrong = 20003
	ErrUserDisabled  = 20004
	// ErrCaptchaInvalid 表示验证码缺失、错误、过期或已使用。
	ErrCaptchaInvalid = 20005
	// ErrAccountLocked 表示账户因连续登录失败处于锁定期。
	ErrAccountLocked = 20006

	ErrTokenInvalid = 30001
	ErrTokenExpired = 30002

	ErrRoleExist    = 40001
	ErrRoleNotFound = 40002

	ErrMenuNotFound = 50001

	// 租户模块（6xxxx）
	ErrTenantSelectRequired = 60001 // 用户名在多个租户存在同名账号，需要先选择租户
)
