package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/model"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/pkg/captcha"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/lrm-rx/plinth/internal/pkg/utils"
	"github.com/lrm-rx/plinth/internal/repository"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// setupAuthTestEnvironment 搭建与真实环境隔离的登录测试环境：
// 内存 SQLite 替换 app.DB，miniredis 替换全局缓存，并写入一份等价的登录安全配置。
// 测试结束后全部还原，避免影响同包其它用例。
func setupAuthTestEnvironment(t *testing.T) {
	t.Helper()

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open SQLite: %v", err)
	}
	if err := db.AutoMigrate(&model.SysUser{}, &model.SysRole{}, &model.SysTenant{}); err != nil {
		t.Fatalf("AutoMigrate() error = %v", err)
	}
	previousDB := app.DB
	app.DB = db
	t.Cleanup(func() { app.DB = previousDB })

	server := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previousStore := cache.GetStore()
	cache.InitStore(cache.NewRedisStore(redisClient, "auth-test:"))
	t.Cleanup(func() {
		cache.InitStore(previousStore)
		_ = redisClient.Close()
	})

	previousCfg := app.Cfg
	app.Cfg.JWT.Secret = "auth-test-secret-key-at-least-32-bytes!!"
	app.Cfg.JWT.Expire = 7200
	app.Cfg.JWT.RefreshExpire = 604800
	app.Cfg.JWT.Issuer = "plinth-test"
	app.Cfg.Tenancy.Enabled = true
	app.Cfg.Login = app.LoginConfig{
		CaptchaEnabled:      false,
		MaxFailures:         5,
		LockMinutes:         30,
		IPRateLimit:         20,
		IPRateWindowSeconds: 60,
	}
	t.Cleanup(func() { app.Cfg = previousCfg })
}

func newAuthTestService() *AuthService {
	return NewAuthService(repository.NewUserRepo(), repository.NewTenantRepo())
}

func createAuthTestUser(t *testing.T, username, password string, tenantID uint) *model.SysUser {
	t.Helper()
	hash, err := utils.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	user := &model.SysUser{Username: username, Password: hash, Status: 1, TenantID: tenantID}
	if err := app.DB.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return user
}

func reloadAuthTestUser(t *testing.T, id uint) model.SysUser {
	t.Helper()
	var user model.SysUser
	if err := app.DB.First(&user, id).Error; err != nil {
		t.Fatalf("reload user: %v", err)
	}
	return user
}

func assertLoginErrorCode(t *testing.T, err error, wantCode int) {
	t.Helper()
	var le *LoginError
	if !errors.As(err, &le) {
		t.Fatalf("error %v is not *LoginError", err)
	}
	if le.Code != wantCode {
		t.Fatalf("LoginError.Code = %d, want %d (message %q)", le.Code, wantCode, le.Message)
	}
}

// TestAccountLockoutAfterMaxFailures 验证账户级锁定：连续失败达到上限后即使换 IP
// 也会被拒绝；锁定期内错误密码不增加计数、不延长锁定；锁定期内正确密码可解锁登录。
func TestAccountLockoutAfterMaxFailures(t *testing.T) {
	setupAuthTestEnvironment(t)
	svc := newAuthTestService()
	user := createAuthTestUser(t, "alice", "correct-password", 0)
	ctx := context.Background()
	cfg := app.Cfg.Login

	for i := 1; i <= cfg.MaxFailures; i++ {
		_, err := svc.attemptLogin(ctx, 0, "platform",
			&LoginRequest{Username: "alice", Password: "wrong-password"}, "10.0.0.1")
		if err == nil {
			t.Fatalf("attempt %d: expected login failure", i)
		}
		if i < cfg.MaxFailures {
			// 未达阈值：只提示剩余次数，不应提前锁定。
			var le *LoginError
			if errors.As(err, &le) {
				t.Fatalf("attempt %d returned LoginError too early: %v", i, err)
			}
			continue
		}
		assertLoginErrorCode(t, err, errcode.ErrAccountLocked)
	}

	stored := reloadAuthTestUser(t, user.ID)
	if stored.LoginFailCount != cfg.MaxFailures {
		t.Fatalf("login_fail_count = %d, want %d", stored.LoginFailCount, cfg.MaxFailures)
	}
	if stored.LockedUntil == nil || !stored.LockedUntil.After(time.Now()) {
		t.Fatalf("locked_until = %v, want a future time", stored.LockedUntil)
	}
	lockedUntil := *stored.LockedUntil

	// 换一个 IP 继续试错：Redis 的「租户+用户名+IP」计数虽是新的，
	// 但账户级锁定在数据库里，仍然拒绝；且不增加计数、不延长锁定。
	_, err := svc.attemptLogin(ctx, 0, "platform",
		&LoginRequest{Username: "alice", Password: "wrong-password"}, "10.0.0.2")
	assertLoginErrorCode(t, err, errcode.ErrAccountLocked)
	stored = reloadAuthTestUser(t, user.ID)
	if stored.LoginFailCount != cfg.MaxFailures || !stored.LockedUntil.Equal(lockedUntil) {
		t.Fatalf("wrong password during lock changed state: count=%d locked_until=%v",
			stored.LoginFailCount, stored.LockedUntil)
	}

	// 锁定期内用正确密码登录：放行并解除锁定（防止被恶意锁死）。
	res, err := svc.attemptLogin(ctx, 0, "platform",
		&LoginRequest{Username: "alice", Password: "correct-password"}, "10.0.0.3")
	if err != nil {
		t.Fatalf("correct password during lock should succeed: %v", err)
	}
	if res.Token == "" {
		t.Fatal("login response has an empty token")
	}
	stored = reloadAuthTestUser(t, user.ID)
	if stored.LoginFailCount != 0 || stored.LockedUntil != nil {
		t.Fatalf("lock state not reset after successful login: count=%d locked_until=%v",
			stored.LoginFailCount, stored.LockedUntil)
	}
}

// TestLoginSuccessResetsFailureCount 验证未触发锁定的失败次数会在成功登录后清零。
func TestLoginSuccessResetsFailureCount(t *testing.T) {
	setupAuthTestEnvironment(t)
	svc := newAuthTestService()
	user := createAuthTestUser(t, "bob", "correct-password", 0)
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		if _, err := svc.attemptLogin(ctx, 0, "platform",
			&LoginRequest{Username: "bob", Password: "wrong-password"}, "10.0.1.1"); err == nil {
			t.Fatalf("attempt %d: expected login failure", i+1)
		}
	}
	if got := reloadAuthTestUser(t, user.ID).LoginFailCount; got != 2 {
		t.Fatalf("login_fail_count = %d, want 2", got)
	}

	if _, err := svc.attemptLogin(ctx, 0, "platform",
		&LoginRequest{Username: "bob", Password: "correct-password"}, "10.0.1.1"); err != nil {
		t.Fatalf("login with correct password failed: %v", err)
	}
	stored := reloadAuthTestUser(t, user.ID)
	if stored.LoginFailCount != 0 || stored.LockedUntil != nil {
		t.Fatalf("failure state not reset after success: count=%d locked_until=%v",
			stored.LoginFailCount, stored.LockedUntil)
	}
}

// TestLoginCaptchaRequiredAndSingleUse 验证验证码是登录的前置条件：
// 缺失/错误一律返回 ErrCaptchaInvalid；校验通过即消费，重放会被拒绝；
// 密码错误同样会消耗掉本次验证码。
func TestLoginCaptchaRequiredAndSingleUse(t *testing.T) {
	setupAuthTestEnvironment(t)
	app.Cfg.Login.CaptchaEnabled = true
	svc := newAuthTestService()
	ctx := context.Background()

	tenant := model.SysTenant{Code: "acme", Name: "Acme", Status: 1}
	if err := app.DB.Create(&tenant).Error; err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	createAuthTestUser(t, "carol", "correct-password", tenant.ID)

	// 未携带验证码
	_, err := svc.Login(ctx, &LoginRequest{
		Username: "carol", Password: "correct-password", TenantCode: "acme",
	}, "10.0.2.1")
	assertLoginErrorCode(t, err, errcode.ErrCaptchaInvalid)

	// 验证码错误
	entry, err := captcha.Generate()
	if err != nil {
		t.Fatalf("captcha.Generate() error = %v", err)
	}
	_, err = svc.Login(ctx, &LoginRequest{
		Username: "carol", Password: "correct-password", TenantCode: "acme",
		CaptchaID: entry.ID, CaptchaCode: "wrong-answer",
	}, "10.0.2.1")
	assertLoginErrorCode(t, err, errcode.ErrCaptchaInvalid)

	// 正确验证码 + 正确密码 → 登录成功
	valid, err := captcha.Generate()
	if err != nil {
		t.Fatalf("captcha.Generate() error = %v", err)
	}
	res, err := svc.Login(ctx, &LoginRequest{
		Username: "carol", Password: "correct-password", TenantCode: "acme",
		CaptchaID: valid.ID, CaptchaCode: valid.Code,
	}, "10.0.2.2")
	if err != nil {
		t.Fatalf("login with valid captcha failed: %v", err)
	}
	if res.Token == "" {
		t.Fatal("login response has an empty token")
	}

	// 同一组 (id, code) 不能重放
	_, err = svc.Login(ctx, &LoginRequest{
		Username: "carol", Password: "correct-password", TenantCode: "acme",
		CaptchaID: valid.ID, CaptchaCode: valid.Code,
	}, "10.0.2.2")
	assertLoginErrorCode(t, err, errcode.ErrCaptchaInvalid)

	// 密码错误也会消费验证码：同一验证码不能留着继续试密码
	reused, err := captcha.Generate()
	if err != nil {
		t.Fatalf("captcha.Generate() error = %v", err)
	}
	_, err = svc.Login(ctx, &LoginRequest{
		Username: "carol", Password: "wrong-password", TenantCode: "acme",
		CaptchaID: reused.ID, CaptchaCode: reused.Code,
	}, "10.0.2.3")
	if err == nil || !strings.Contains(err.Error(), "用户名或密码错误") {
		t.Fatalf("wrong password error = %v, want 用户名或密码错误", err)
	}

	_, err = svc.Login(ctx, &LoginRequest{
		Username: "carol", Password: "correct-password", TenantCode: "acme",
		CaptchaID: reused.ID, CaptchaCode: reused.Code,
	}, "10.0.2.3")
	assertLoginErrorCode(t, err, errcode.ErrCaptchaInvalid)
}

// TestLoginWithoutCaptchaWhenDisabled 验证关闭验证码时原有登录行为不变。
func TestLoginWithoutCaptchaWhenDisabled(t *testing.T) {
	setupAuthTestEnvironment(t)
	svc := newAuthTestService()
	ctx := context.Background()

	tenant := model.SysTenant{Code: "acme", Name: "Acme", Status: 1}
	if err := app.DB.Create(&tenant).Error; err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	createAuthTestUser(t, "dave", "correct-password", tenant.ID)

	res, err := svc.Login(ctx, &LoginRequest{
		Username: "dave", Password: "correct-password", TenantCode: "acme",
	}, "10.0.3.1")
	if err != nil {
		t.Fatalf("login without captcha failed: %v", err)
	}
	if res.UserID == 0 || res.Token == "" {
		t.Fatalf("unexpected login response: %+v", res)
	}
}

// TestRefreshTokenRotation 验证双 token 的刷新与轮换：换发的新令牌对可用，
// 旧 refresh token 立即失效（重放失败），access token 不能用于刷新。
func TestRefreshTokenRotation(t *testing.T) {
	setupAuthTestEnvironment(t)
	svc := newAuthTestService()
	createAuthTestUser(t, "erin", "correct-password", 0)
	ctx := context.Background()

	login, err := svc.attemptLogin(ctx, 0, "platform",
		&LoginRequest{Username: "erin", Password: "correct-password"}, "10.1.0.1")
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}
	if login.RefreshToken == "" || login.ExpiresAt == 0 || login.RefreshExpiresAt == 0 {
		t.Fatalf("login response is missing token metadata: %+v", login)
	}
	if login.RefreshExpiresAt <= login.ExpiresAt {
		t.Fatalf("refresh expiry %d should be after access expiry %d", login.RefreshExpiresAt, login.ExpiresAt)
	}

	// access token 不能当 refresh token 用（TokenType 校验）。
	_, err = svc.Refresh(ctx, login.Token)
	assertLoginErrorCode(t, err, errcode.ErrTokenInvalid)

	rotated, err := svc.Refresh(ctx, login.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if rotated.Token == "" || rotated.RefreshToken == "" {
		t.Fatalf("refresh response is missing tokens: %+v", rotated)
	}
	if rotated.RefreshToken == login.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}

	// 旧 refresh token 已被消费：重放失败。
	_, err = svc.Refresh(ctx, login.RefreshToken)
	assertLoginErrorCode(t, err, errcode.ErrTokenInvalid)

	// 新的 refresh token 可继续使用。
	if _, err := svc.Refresh(ctx, rotated.RefreshToken); err != nil {
		t.Fatalf("second Refresh() with rotated token error = %v", err)
	}
}

// TestRefreshRejectedAfterTokenVersionChange 验证改密/禁用等使 TokenVersion 变化后，
// 旧 refresh token 立即失效。
func TestRefreshRejectedAfterTokenVersionChange(t *testing.T) {
	setupAuthTestEnvironment(t)
	svc := newAuthTestService()
	user := createAuthTestUser(t, "gina", "correct-password", 0)
	ctx := context.Background()

	login, err := svc.attemptLogin(ctx, 0, "platform",
		&LoginRequest{Username: "gina", Password: "correct-password"}, "10.1.0.2")
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}
	if err := app.DB.Model(&model.SysUser{}).Where("id = ?", user.ID).
		Update("token_version", user.TokenVersion+1).Error; err != nil {
		t.Fatalf("bump token_version: %v", err)
	}
	_, err = svc.Refresh(ctx, login.RefreshToken)
	assertLoginErrorCode(t, err, errcode.ErrTokenInvalid)
}

// TestLogoutBlacklistsAccessAndRefresh 验证登出同时拉黑 access 与 refresh token。
func TestLogoutBlacklistsAccessAndRefresh(t *testing.T) {
	setupAuthTestEnvironment(t)
	svc := newAuthTestService()
	createAuthTestUser(t, "hank", "correct-password", 0)
	ctx := context.Background()

	login, err := svc.attemptLogin(ctx, 0, "platform",
		&LoginRequest{Username: "hank", Password: "correct-password"}, "10.1.0.3")
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}
	if err := svc.Logout(ctx, login.Token, login.RefreshToken); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	if !cache.IsTokenBlacklisted(login.Token) {
		t.Fatal("access token was not blacklisted on logout")
	}
	if !cache.IsTokenBlacklisted(login.RefreshToken) {
		t.Fatal("refresh token was not blacklisted on logout")
	}
	_, err = svc.Refresh(ctx, login.RefreshToken)
	assertLoginErrorCode(t, err, errcode.ErrTokenInvalid)
}

// TestSingleTenantModeIgnoresTenantCode 验证 TENANCY 关闭后的单租户行为：
// 登录忽略 tenant_code 直接落在平台租户；仅属于其他租户的账号无法登录。
func TestSingleTenantModeIgnoresTenantCode(t *testing.T) {
	setupAuthTestEnvironment(t)
	app.Cfg.Tenancy.Enabled = false
	svc := newAuthTestService()
	ctx := context.Background()

	createAuthTestUser(t, "frank", "correct-password", 0)
	res, err := svc.Login(ctx, &LoginRequest{
		Username: "frank", Password: "correct-password", TenantCode: "does-not-exist",
	}, "10.2.0.1")
	if err != nil {
		t.Fatalf("single-tenant login should ignore tenant_code: %v", err)
	}
	if res.TenantID != 0 || res.TenantCode != model.PlatformTenantCode {
		t.Fatalf("tenant = %d/%q, want platform tenant", res.TenantID, res.TenantCode)
	}

	tenant := model.SysTenant{Code: "acme", Name: "Acme", Status: 1}
	if err := app.DB.Create(&tenant).Error; err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	createAuthTestUser(t, "frank2", "correct-password", tenant.ID)
	if _, err := svc.Login(ctx, &LoginRequest{
		Username: "frank2", Password: "correct-password", TenantCode: "acme",
	}, "10.2.0.2"); err == nil {
		t.Fatal("tenant-only user should not be able to log in when tenancy is disabled")
	}
}
