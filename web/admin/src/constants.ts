// 业务码常量：与后端 internal/pkg/errcode 中的定义保持一致。
export const CODE_SUCCESS = 0

// 登录时用户名在多个租户存在同名账号（含与平台账号同名），需要先选择租户。
// 该错误的 data 为候选租户列表：[{ code, name }]。
export const CODE_TENANT_SELECT_REQUIRED = 60001

// 登录验证码缺失/错误/过期/已使用（后端 errcode.ErrCaptchaInvalid）。
export const CODE_CAPTCHA_INVALID = 20005

// 账户因连续登录失败被锁定（后端 errcode.ErrAccountLocked）。
export const CODE_ACCOUNT_LOCKED = 20006
