package jwt

import (
	"strings"
	"testing"
	"time"

	"github.com/lrm-rx/plinth/internal/app"
)

// TestGenerateAndParseToken 先备份并替换全局 JWT 配置，再签发并解析令牌，
// 断言各业务声明被完整保留；t.Cleanup 保证测试结束后恢复原配置。
func TestGenerateAndParseToken(t *testing.T) {
	original := app.Cfg.JWT
	t.Cleanup(func() { app.Cfg.JWT = original })
	app.Cfg.JWT = app.JWTConfig{
		Secret: "unit-test-secret",
		Expire: 120,
		Issuer: "plinth-test",
	}

	// 平台租户（ID=0）+ 用户 42：多租户下 token 携带租户信息用于数据隔离。
	token, err := GenerateToken(0, "platform", 42, "alice", []string{"editor", "auditor"}, 3)
	if err != nil {
		t.Fatalf("GenerateToken() error = %v", err)
	}

	claims, err := ParseToken(token)
	if err != nil {
		t.Fatalf("ParseToken() error = %v", err)
	}
	if claims.TenantID != 0 || claims.TenantCode != "platform" {
		t.Fatalf("tenant claims = %d/%q", claims.TenantID, claims.TenantCode)
	}
	if claims.UserID != 42 || claims.Username != "alice" || claims.TokenVersion != 3 {
		t.Fatalf("claims = %+v", claims)
	}
	if strings.Join(claims.RoleCodes, ",") != "editor,auditor" {
		t.Fatalf("role codes = %v", claims.RoleCodes)
	}
	if claims.Issuer != "plinth-test" {
		t.Fatalf("issuer = %q", claims.Issuer)
	}
	if claims.ExpiresAt == nil || time.Until(claims.ExpiresAt.Time) <= 0 {
		t.Fatalf("expires_at = %v", claims.ExpiresAt)
	}
}

// TestParseTokenRejectsInvalidTokens 验证两类无效令牌会被拒绝：
// 被篡改的令牌（签名不匹配）与已过期的令牌。
func TestParseTokenRejectsInvalidTokens(t *testing.T) {
	original := app.Cfg.JWT
	t.Cleanup(func() { app.Cfg.JWT = original })
	app.Cfg.JWT = app.JWTConfig{Secret: "unit-test-secret", Expire: 60, Issuer: "plinth-test"}

	token, err := GenerateToken(0, "platform", 1, "admin", []string{"admin"}, 1)
	if err != nil {
		t.Fatalf("GenerateToken() error = %v", err)
	}
	// 篡改令牌的最后一个字符会破坏签名，解析应当报错。
	tampered := token[:len(token)-1] + "x"
	if _, err := ParseToken(tampered); err == nil {
		t.Fatal("ParseToken() accepted a tampered token")
	}

	// 把过期时长设为负数，签发出的令牌会立即过期。
	app.Cfg.JWT.Expire = -1
	expired, err := GenerateToken(0, "platform", 1, "admin", []string{"admin"}, 1)
	if err != nil {
		t.Fatalf("GenerateToken() expired token error = %v", err)
	}
	if _, err := ParseToken(expired); err == nil {
		t.Fatal("ParseToken() accepted an expired token")
	}
}

// TestGenerateTokenPair 验证双令牌：TokenType 不同、有效期不同（refresh 更长），
// 且未配置 refresh_expire 时回退为 7 天。
func TestGenerateTokenPair(t *testing.T) {
	original := app.Cfg.JWT
	t.Cleanup(func() { app.Cfg.JWT = original })
	app.Cfg.JWT = app.JWTConfig{Secret: "unit-test-secret", Expire: 120, RefreshExpire: 3600, Issuer: "plinth-test"}

	pair, err := GenerateTokenPair(0, "platform", 42, "alice", []string{"editor"}, 3)
	if err != nil {
		t.Fatalf("GenerateTokenPair() error = %v", err)
	}
	access, err := ParseToken(pair.AccessToken)
	if err != nil || access.TokenType != TokenTypeAccess {
		t.Fatalf("access token claims = %+v, err = %v", access, err)
	}
	refresh, err := ParseToken(pair.RefreshToken)
	if err != nil || refresh.TokenType != TokenTypeRefresh {
		t.Fatalf("refresh token claims = %+v, err = %v", refresh, err)
	}
	if refresh.UserID != access.UserID || refresh.TokenVersion != access.TokenVersion {
		t.Fatal("access and refresh token should share the same business claims")
	}
	if !pair.RefreshExpiresAt.After(pair.AccessExpiresAt) {
		t.Fatalf("refresh expiry %v should be after access expiry %v", pair.RefreshExpiresAt, pair.AccessExpiresAt)
	}

	// RefreshExpire 未配置（0）时回退 7 天。
	app.Cfg.JWT.RefreshExpire = 0
	fallback, err := GenerateTokenPair(0, "platform", 42, "alice", nil, 3)
	if err != nil {
		t.Fatalf("GenerateTokenPair() fallback error = %v", err)
	}
	if d := time.Until(fallback.RefreshExpiresAt); d < 6*24*time.Hour || d > 7*24*time.Hour+time.Minute {
		t.Fatalf("default refresh TTL = %v, want about 7 days", d)
	}
}

// TestParseTokenIgnoreExpiry 验证登出场景下可解析已过期令牌。
func TestParseTokenIgnoreExpiry(t *testing.T) {
	original := app.Cfg.JWT
	t.Cleanup(func() { app.Cfg.JWT = original })
	app.Cfg.JWT = app.JWTConfig{Secret: "unit-test-secret", Expire: -1, Issuer: "plinth-test"}

	token, err := GenerateToken(0, "platform", 7, "bob", []string{"admin"}, 2)
	if err != nil {
		t.Fatalf("GenerateToken() error = %v", err)
	}
	if _, err := ParseToken(token); err == nil {
		t.Fatal("ParseToken() accepted an expired token")
	}
	claims, err := ParseTokenIgnoreExpiry(token)
	if err != nil || claims.UserID != 7 || claims.TokenVersion != 2 {
		t.Fatalf("ParseTokenIgnoreExpiry() = %+v, %v", claims, err)
	}
}
