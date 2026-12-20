// Package service 实现后台管理模块的业务逻辑层：
// 接收 Handler 传来的请求参数，编排仓储完成业务，并负责权限策略同步等联动。
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/pkg/captcha"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	jwtpkg "github.com/lrm-rx/plinth/internal/pkg/jwt"
	"github.com/lrm-rx/plinth/internal/pkg/utils"
	"github.com/lrm-rx/plinth/internal/repository"
	"gorm.io/gorm"
)

type AuthService struct {
	userRepo   *repository.UserRepo
	tenantRepo *repository.TenantRepo
}

// NewAuthService 由 fx 注入用户/租户仓储；依赖由各模块统一装配，服务不再自行 new。
func NewAuthService(userRepo *repository.UserRepo, tenantRepo *repository.TenantRepo) *AuthService {
	return &AuthService{userRepo: userRepo, tenantRepo: tenantRepo}
}

type LoginRequest struct {
	Username    string `json:"username" binding:"required"`
	Password    string `json:"password" binding:"required"`
	TenantCode  string `json:"tenant_code"`
	CaptchaID   string `json:"captcha_id"`
	CaptchaCode string `json:"captcha_code"`
}

// RefreshTokenRequest 是 POST /admin/refresh（以及登出时可选 body）的请求体。
// 也可以把 refresh token 放在 Authorization: Bearer 头里，二者取其一即可。
type RefreshTokenRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// LoginError 是携带业务错误码的登录失败（验证码错误、账户被锁定等）：
// Handler 据此返回对应的业务码，前端可针对错误码刷新验证码或提示锁定剩余时间。
type LoginError struct {
	Code     int
	Message  string
	TenantID uint
}

func (e *LoginError) Error() string { return e.Message }

// LoginTenantID 让审计层在登录失败时也能把事件归属到实际尝试的租户。
func (e *LoginError) LoginTenantID() uint { return e.TenantID }

// LoginAttemptError 为普通的登录失败错误补充已解析的租户 ID，
// 同时通过 Unwrap 保留原错误类型（errors.As 对 *LoginError 的判断仍成立）。
type LoginAttemptError struct {
	TenantID uint
	Err      error
}

func (e *LoginAttemptError) Error() string       { return e.Err.Error() }
func (e *LoginAttemptError) Unwrap() error       { return e.Err }
func (e *LoginAttemptError) LoginTenantID() uint { return e.TenantID }

// LoginErrorTenantID 返回登录错误已经解析出的租户 ID；无法确定时返回 0。
func LoginErrorTenantID(err error) uint {
	var withTenant interface{ LoginTenantID() uint }
	if errors.As(err, &withTenant) {
		return withTenant.LoginTenantID()
	}
	return 0
}

func newLoginError(code int, message string) *LoginError {
	return &LoginError{Code: code, Message: message}
}

type LoginResponse struct {
	Token string `json:"token"` // access token
	// RefreshToken 只用于 POST /admin/refresh 换发新令牌对，不能访问业务接口。
	RefreshToken     string `json:"refresh_token"`
	ExpiresAt        int64  `json:"expires_at"`         // access token 过期时间（Unix 秒）
	RefreshExpiresAt int64  `json:"refresh_expires_at"` // refresh token 过期时间（Unix 秒）
	TenantID         uint   `json:"tenant_id"`
	TenantCode       string `json:"tenant_code"`
	UserID           uint   `json:"user_id"`
	Username         string `json:"username"`
	Nickname         string `json:"nickname"`
}

// TenantChoice 是“同名账号需要选择租户”时返回给前端的候选租户。
type TenantChoice struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// TenantSelectError 表示“该用户名在多个租户存在同名账号（含与平台账号同名），
// 系统无法自动确定”，需要用户先选择租户。Tenants 为候选租户列表
// （仅包含“租户启用且该用户名账号状态正常”的租户）。
type TenantSelectError struct {
	Tenants []TenantChoice
}

func (e *TenantSelectError) Error() string {
	return "检测到多个同名账号，请选择要登录的租户"
}

// Login 走完整登录流程：
//
//   - 填了 tenant_code（表单选择或 username@租户编码 语法）→ 按指定租户登录；
//   - 没填时由系统自动匹配：默认按平台租户尝试；平台无此账号时，
//     全局唯一命中则直接登录；多个租户同名（或与平台账号同名且平台尝试失败）
//     时返回 TenantSelectError，前端据此弹出“选择租户”让用户点选一次后自动重试。
//
// 用户无需预先知道自己是否与其他租户同名——系统只有在真正无法确定时才询问。
func (s *AuthService) Login(ctx context.Context, req *LoginRequest, ip string) (*LoginResponse, error) {
	// 验证码最先校验：它挡在所有数据库查询之前，未通过验证的请求连用户名是否存在
	// 都无法探测。
	if err := verifyLoginCaptcha(req); err != nil {
		return nil, err
	}

	// 单租户模式：固定在平台租户(0)，忽略请求里的 tenant_code 与 username@租户 写法，
	// 也不走多租户同名账号的候选租户流程。
	if !app.Cfg.Tenancy.Enabled {
		return s.attemptLogin(ctx, model.PlatformTenantID, model.PlatformTenantCode, req, ip)
	}

	// 用户名支持 "账号@租户编码" 形式（如 admin@acme），作为快速指定的高级写法。
	splitTenantFromUsername(req)

	code := strings.TrimSpace(req.TenantCode)
	if code != "" {
		tenant, err := s.resolveTenant(ctx, code)
		if err != nil {
			return nil, err
		}
		return s.attemptLogin(ctx, tenant.ID, tenant.Code, req, ip)
	}

	return s.loginByAutoMatch(ctx, req, ip)
}

// verifyLoginCaptcha 在配置开启验证码时校验并消费本次验证码。
// 验证码是一次性凭证：无论后续登录是否成功，同一个 (id, code) 都不能再次使用。
func verifyLoginCaptcha(req *LoginRequest) error {
	if !app.Cfg.Login.CaptchaEnabled {
		return nil
	}
	if req.CaptchaID == "" || req.CaptchaCode == "" {
		return newLoginError(errcode.ErrCaptchaInvalid, "请输入验证码")
	}
	if !captcha.Verify(req.CaptchaID, req.CaptchaCode) {
		return newLoginError(errcode.ErrCaptchaInvalid, "验证码错误或已过期")
	}
	return nil
}

// loginByAutoMatch 在“未指定租户”时自动决定登录目标：
//  1. 平台存在该账号 → 默认按平台尝试（平台管理员不填即登录）；平台失败且
//     其它租户也有同名账号 → 返回 TenantSelectError 让用户选择（用户可能是租户账号）；
//  2. 平台无此账号 → 在启用租户中找“账号正常”的同名用户：
//     唯一命中直接登录；多个命中返回 TenantSelectError。
func (s *AuthService) loginByAutoMatch(ctx context.Context, req *LoginRequest, ip string) (*LoginResponse, error) {
	users, err := s.userRepo.FindByUsername(ctx, req.Username)
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		// 用户名不存在（计入平台失败次数，防爆破探测）。
		utils.DummyPasswordCheck(req.Password)
		_, _ = cache.IncrLoginFail(model.PlatformTenantID, req.Username, ip)
		return nil, errors.New("用户名或密码错误")
	}

	// 只保留“账号启用(status=1)”且“所属租户启用”的用户，并按租户去重。
	enabled, err := s.tenantRepo.ListEnabled(ctx)
	if err != nil {
		return nil, err
	}
	tenantByID := make(map[uint]model.SysTenant, len(enabled))
	for _, t := range enabled {
		tenantByID[t.ID] = t
	}
	var actives []model.SysUser
	seen := make(map[uint]bool, len(users))
	for i := range users {
		u := users[i]
		if u.Status != 1 {
			continue
		}
		if _, ok := tenantByID[u.TenantID]; !ok {
			continue
		}
		if !seen[u.TenantID] {
			seen[u.TenantID] = true
			actives = append(actives, u)
		}
	}
	if len(actives) == 0 {
		// 账号全部处于禁用/停用租户：与「密码错误」保持一致的耗时与文案。
		utils.DummyPasswordCheck(req.Password)
		_, _ = cache.IncrLoginFail(model.PlatformTenantID, req.Username, ip)
		return nil, errors.New("用户名或密码错误")
	}

	choices := make([]TenantChoice, 0, len(actives))
	for _, u := range actives {
		choices = append(choices, TenantChoice{Code: tenantByID[u.TenantID].Code, Name: tenantByID[u.TenantID].Name})
	}

	// 平台账号存在 → 默认语义仍是平台（与平台同名的租户账号，失败后由用户选择租户）。
	for i := range actives {
		if actives[i].TenantID == model.PlatformTenantID {
			if res, err := s.attemptLogin(ctx, model.PlatformTenantID, model.PlatformTenantCode, req, ip); err == nil {
				return res, nil
			} else if len(actives) > 1 {
				return nil, &TenantSelectError{Tenants: choices}
			} else {
				return nil, err
			}
		}
	}

	if len(actives) == 1 {
		u := actives[0]
		t := tenantByID[u.TenantID]
		return s.attemptLogin(ctx, t.ID, t.Code, req, ip)
	}
	return nil, &TenantSelectError{Tenants: choices}
}

// splitTenantFromUsername 解析“账号@租户编码”形式的用户名：
// 仅当请求未显式携带 tenant_code 且用户名含 @ 时，按最后一个 @ 拆分，
// @ 前作为用户名、@ 后作为租户编码（租户编码本身不允许包含 @）。
// 因此约定：账号名不能包含 @（创建用户时请避免使用 @ 开头的样式）。
func splitTenantFromUsername(req *LoginRequest) {
	if req.Username == "" || strings.TrimSpace(req.TenantCode) != "" {
		return
	}
	at := strings.LastIndex(req.Username, "@")
	if at <= 0 || at == len(req.Username)-1 {
		// 没有 @，或 @ 位于开头/结尾（视为普通用户名），交给默认自动匹配。
		return
	}
	req.TenantCode = req.Username[at+1:]
	req.Username = req.Username[:at]
}

// attemptLogin 在“已确定租户”内完成登录：失败次数限制 → 校验密码与账号状态 → 签发 JWT。
//
// 登录失败有三道相互独立的防线：
//  1. 同一租户+用户名+IP 的失败计数（Redis，窗口 15 分钟）——同一来源的快速重试；
//  2. 账户级锁定（数据库 login_fail_count / locked_until）——换 IP 也不会重置，
//     挡住分布式撞库；锁定期内密码正确仍放行并解锁，避免被恶意锁死；
//  3. 按 IP 的请求速率限制（见 Handler）——挡住广撒网式尝试与刷验证码。
//
// 用户不存在时同样执行一次 bcrypt 比较（DummyPasswordCheck），使两条失败路径的
// 响应耗时接近，防止通过响应时间枚举有效用户名。
// 成功签发的 JWT 中携带租户、角色编码与 TokenVersion：租户决定 token 只能在哪个
// 租户内生效，角色编码供 Casbin 鉴权识别身份，TokenVersion 用于改密/改角色后
// 使旧 token 失效。
func (s *AuthService) attemptLogin(ctx context.Context, tenantID uint, tenantCode string, req *LoginRequest, ip string) (*LoginResponse, error) {
	res, err := s.attemptLoginCore(ctx, tenantID, tenantCode, req, ip)
	if err != nil {
		return nil, &LoginAttemptError{TenantID: tenantID, Err: err}
	}
	return res, nil
}

func (s *AuthService) attemptLoginCore(ctx context.Context, tenantID uint, tenantCode string, req *LoginRequest, ip string) (*LoginResponse, error) {
	loginCfg := app.Cfg.Login
	now := time.Now()

	if cache.IsLoginLocked(tenantID, req.Username, ip) {
		ttl := cache.GetLoginLockTTL(tenantID, req.Username, ip)
		minutes := int(ttl.Minutes()) + 1
		return nil, fmt.Errorf("登录失败次数过多，请 %d 分钟后重试", minutes)
	}

	// 后续仓储查询一律以该租户为界（username 在“租户内”唯一）。
	tenantCtx := repository.WithTenant(ctx, tenantID)

	user, err := s.userRepo.GetByUsername(tenantCtx, req.Username)
	if err != nil {
		// 账号不存在：同样走一次等价的 bcrypt 比较，避免响应时间差异暴露用户名是否存在。
		utils.DummyPasswordCheck(req.Password)
		_, _ = cache.IncrLoginFail(tenantID, req.Username, ip)
		return nil, errors.New("用户名或密码错误")
	}

	// 账户级锁定期内仍校验密码：密码正确就放行并解锁（防止攻击者用错误密码把
	// 合法用户长期锁在外面）；密码错误则维持锁定，不增加计数、不延长锁定时长。
	locked := user.LockedUntil != nil && user.LockedUntil.After(now)

	if !utils.CheckPassword(req.Password, user.Password) {
		if locked {
			minutes := int(time.Until(*user.LockedUntil).Minutes()) + 1
			return nil, newLoginError(errcode.ErrAccountLocked, fmt.Sprintf("账户已被锁定，请 %d 分钟后重试", minutes))
		}

		_, _ = cache.IncrLoginFail(tenantID, req.Username, ip)
		// 账户级失败计数：原子地 +1，并在达到阈值时写入锁定截止时间。
		// 它存在数据库里，攻击者换 IP 也不会清零（Redis 的失败计数是「租户+用户名+IP」维度）。
		failures, recordErr := s.userRepo.RecordLoginFailure(tenantCtx, user.ID, loginCfg.MaxFailures, loginCfg.LockDuration(), now)
		if recordErr != nil {
			app.Log.Errorw("record login failure failed", "user_id", user.ID, "err", recordErr)
			return nil, errors.New("用户名或密码错误")
		}
		if failures >= loginCfg.MaxFailures {
			return nil, newLoginError(errcode.ErrAccountLocked,
				fmt.Sprintf("登录失败次数过多，账户已被锁定 %d 分钟", loginCfg.LockMinutes))
		}
		return nil, fmt.Errorf("用户名或密码错误，还可尝试 %d 次", loginCfg.MaxFailures-failures)
	}

	// 密码正确：清零失败计数并解除锁定（锁定期内用正确密码登录同样解锁）。
	if locked || user.LoginFailCount > 0 || user.LockedUntil != nil {
		if err := s.userRepo.ResetLoginFailure(tenantCtx, user.ID); err != nil {
			app.Log.Errorw("reset login failure failed", "user_id", user.ID, "err", err)
		}
	}
	cache.ClearLoginFail(tenantID, req.Username, ip)

	// 密码校验通过后再检查账号状态，避免向未认证的请求泄露“该账号存在但被禁用”。
	if user.Status != 1 {
		return nil, errors.New("用户已被禁用")
	}

	roleCodes := make([]string, 0, len(user.Roles))
	for _, r := range user.Roles {
		if r.Status == 1 {
			roleCodes = append(roleCodes, r.Code)
		}
	}

	pair, err := jwtpkg.GenerateTokenPair(tenantID, tenantCode, user.ID, user.Username, roleCodes, user.TokenVersion)
	if err != nil {
		return nil, errors.New("生成 Token 失败")
	}

	return &LoginResponse{
		Token:            pair.AccessToken,
		RefreshToken:     pair.RefreshToken,
		ExpiresAt:        pair.AccessExpiresAt.Unix(),
		RefreshExpiresAt: pair.RefreshExpiresAt.Unix(),
		TenantID:         tenantID,
		TenantCode:       tenantCode,
		UserID:           user.ID,
		Username:         user.Username,
		Nickname:         user.Nickname,
	}, nil
}

// Refresh 用 refresh token 换发新的一对令牌（refresh token 轮换）：
//   - 校验签名、过期时间与 TokenType；
//   - 校验黑名单、用户状态与 TokenVersion（改密/禁用/改角色后旧 refresh 立即失效）；
//   - 用 SET NX 原子消费旧 refresh token：同一个 refresh token 只能成功使用一次，
//     并发重放也只有一个请求能成功；
//   - 重新读取用户与角色，签发新的 access + refresh。
func (s *AuthService) Refresh(ctx context.Context, refreshToken string) (*LoginResponse, error) {
	if refreshToken == "" {
		return nil, newLoginError(errcode.ErrTokenInvalid, "缺少 refresh token")
	}
	if cache.IsTokenBlacklisted(refreshToken) {
		return nil, newLoginError(errcode.ErrTokenInvalid, "登录状态已失效，请重新登录")
	}
	claims, err := jwtpkg.ParseToken(refreshToken)
	if err != nil {
		return nil, newLoginError(errcode.ErrTokenInvalid, "refresh token 无效或已过期，请重新登录")
	}
	if claims.TokenType != jwtpkg.TokenTypeRefresh {
		return nil, newLoginError(errcode.ErrTokenInvalid, "令牌类型错误，请使用 refresh token")
	}
	if claims.ExpiresAt == nil {
		return nil, newLoginError(errcode.ErrTokenInvalid, "refresh token 无效")
	}

	// 租户停用或被删除后，已签发的 refresh token 也必须立即失效；
	// 同时读取最新租户编码，租户改码后新令牌不再携带旧编码。
	tenantCode := claims.TenantCode
	if claims.TenantID != model.PlatformTenantID {
		tenant, err := s.tenantRepo.GetByID(ctx, claims.TenantID)
		if err != nil || tenant.Status != 1 {
			return nil, newLoginError(errcode.ErrTokenInvalid, "所属租户不存在或已停用，请重新登录")
		}
		tenantCode = tenant.Code
	}

	// 以 refresh token 自带的租户为界读取用户（用户与角色都重新从数据库取）。
	tenantCtx := repository.WithTenant(ctx, claims.TenantID)
	user, err := s.userRepo.GetByID(tenantCtx, claims.UserID)
	if err != nil {
		return nil, newLoginError(errcode.ErrTokenInvalid, "用户不存在或已失效，请重新登录")
	}
	if user.Status != 1 || user.TokenVersion != claims.TokenVersion {
		return nil, newLoginError(errcode.ErrTokenInvalid, "登录状态已失效，请重新登录")
	}

	// 轮换：旧 refresh token 立即作废。用 SET NX 原子消费，并发重放只有一个能成功。
	if !cache.ConsumeToken(refreshToken, time.Until(claims.ExpiresAt.Time)) {
		return nil, newLoginError(errcode.ErrTokenInvalid, "refresh token 已失效，请重新登录")
	}

	roleCodes := make([]string, 0, len(user.Roles))
	for _, r := range user.Roles {
		if r.Status == 1 {
			roleCodes = append(roleCodes, r.Code)
		}
	}
	pair, err := jwtpkg.GenerateTokenPair(claims.TenantID, tenantCode, user.ID, user.Username, roleCodes, user.TokenVersion)
	if err != nil {
		return nil, errors.New("生成 Token 失败")
	}
	return &LoginResponse{
		Token:            pair.AccessToken,
		RefreshToken:     pair.RefreshToken,
		ExpiresAt:        pair.AccessExpiresAt.Unix(),
		RefreshExpiresAt: pair.RefreshExpiresAt.Unix(),
		TenantID:         claims.TenantID,
		TenantCode:       tenantCode,
		UserID:           user.ID,
		Username:         user.Username,
		Nickname:         user.Nickname,
	}, nil
}

// resolveTenant 根据登录请求中的 tenant_code 解析租户：
// 未传 / 空串时默认平台租户（platform）；租户不存在或已停用时返回友好错误。
func (s *AuthService) resolveTenant(ctx context.Context, code string) (*model.SysTenant, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		code = model.PlatformTenantCode
	}
	t, err := s.tenantRepo.GetByCode(ctx, code)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("租户不存在或已停用")
		}
		return nil, err
	}
	if t.Status != 1 {
		return nil, errors.New("租户不存在或已停用")
	}
	return t, nil
}

// Logout 把 access 与 refresh 两个令牌都加入黑名单（各按剩余寿命保留）。
// 已过期或无法解析的令牌本来就无法通过鉴权，无需拉黑。
func (s *AuthService) Logout(ctx context.Context, accessToken, refreshToken string) error {
	var firstErr error
	blacklist := func(token string) {
		if token == "" {
			return
		}
		// 允许已过期令牌：登出时 token 可能刚好过期，但它仍可能被用于换取新令牌。
		claims, err := jwtpkg.ParseTokenIgnoreExpiry(token)
		if err != nil || claims.ExpiresAt == nil {
			return
		}
		ttl := time.Until(claims.ExpiresAt.Time)
		if ttl <= 0 {
			return
		}
		// 只按 token 的剩余寿命拉黑，避免黑名单条目长期占用 Redis。
		if err := cache.BlacklistToken(token, ttl); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	blacklist(accessToken)
	blacklist(refreshToken)
	return firstErr
}
