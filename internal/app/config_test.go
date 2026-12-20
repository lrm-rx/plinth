package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/viper"
)

// writeMinimalConfig 写一份只含必填项的最小配置，用于验证 login.* 等默认值。
func writeMinimalConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := "database:\n  driver: mysql\n  dbname: plinth\njwt:\n  secret: test-secret-at-least-32-chars-long-0000\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// TestLoginConfigDefaults 验证未显式配置 login 段时登录安全取默认值（验证码默认开启）。
func TestLoginConfigDefaults(t *testing.T) {
	previous := Cfg
	t.Cleanup(func() {
		Cfg = previous
		viper.Reset()
	})

	if err := InitConfig(writeMinimalConfig(t)); err != nil {
		t.Fatalf("InitConfig() error = %v", err)
	}

	login := Cfg.Login
	if !login.CaptchaEnabled {
		t.Fatal("login.captcha_enabled should default to true")
	}
	if login.MaxFailures != 5 || login.LockMinutes != 30 {
		t.Fatalf("lockout defaults = %d failures / %d minutes, want 5 / 30", login.MaxFailures, login.LockMinutes)
	}
	if login.IPRateLimit != 20 || login.IPRateWindowSeconds != 60 {
		t.Fatalf("rate limit defaults = %d / %ds, want 20 / 60s", login.IPRateLimit, login.IPRateWindowSeconds)
	}
	if login.LockDuration() != 30*time.Minute {
		t.Fatalf("LockDuration() = %v", login.LockDuration())
	}

	// 明显非法的值必须在启动期被拒绝。
	bad := Cfg
	bad.Login.MaxFailures = 0
	Cfg = bad
	if err := validateConfig(); err == nil {
		t.Fatal("validateConfig() accepted login.max_failures = 0")
	}

	bad = Cfg
	bad.Login.MaxFailures = 5
	bad.Server.TrustedProxies = []string{"not-an-ip-or-cidr"}
	Cfg = bad
	if err := validateConfig(); err == nil {
		t.Fatal("validateConfig() accepted an invalid trusted proxy")
	}
}

// TestExampleConfigLoads 确保随仓库提供的配置模板能被正常解析（含 login 段）。
func TestExampleConfigLoads(t *testing.T) {
	previous := Cfg
	t.Cleanup(func() {
		Cfg = previous
		viper.Reset()
	})

	// viper 用文件扩展名判断配置格式，模板的 .example 后缀不被识别，
	// 这里先复制成 .yaml 再加载（真实部署也是 cp 成 config.yaml 使用）。
	raw, err := os.ReadFile(filepath.Join("..", "..", "configs", "config.yaml.example"))
	if err != nil {
		t.Fatalf("read config example: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := InitConfig(path); err != nil {
		t.Fatalf("configs/config.yaml.example does not load: %v", err)
	}
	if !Cfg.Login.CaptchaEnabled {
		t.Fatal("example config should enable captcha by default")
	}
}

// TestTenancyDefaultsAndEnvOverride 验证多租户模式默认开启，且能用环境变量 TENANCY_ENABLED 关闭。
func TestTenancyDefaultsAndEnvOverride(t *testing.T) {
	previous := Cfg
	t.Cleanup(func() {
		Cfg = previous
		viper.Reset()
	})

	if err := InitConfig(writeMinimalConfig(t)); err != nil {
		t.Fatalf("InitConfig() error = %v", err)
	}
	if !Cfg.Tenancy.Enabled {
		t.Fatal("tenancy.enabled should default to true")
	}
	if Cfg.JWT.RefreshExpire != 604800 {
		t.Fatalf("jwt.refresh_expire default = %d, want 604800", Cfg.JWT.RefreshExpire)
	}

	viper.Reset()
	t.Setenv("TENANCY_ENABLED", "false")
	if err := InitConfig(writeMinimalConfig(t)); err != nil {
		t.Fatalf("InitConfig() with TENANCY_ENABLED=false error = %v", err)
	}
	if Cfg.Tenancy.Enabled {
		t.Fatal("TENANCY_ENABLED=false did not disable tenancy")
	}

	viper.Reset()
	t.Setenv("TENANCY_ENABLED", "not-a-bool")
	if err := InitConfig(writeMinimalConfig(t)); err == nil {
		t.Fatal("invalid TENANCY_ENABLED should fail fast")
	}
}

// TestJWTRefreshExpireEnvOverride 验证新增的 jwt.refresh_expire 也能被环境变量覆盖。
func TestJWTRefreshExpireEnvOverride(t *testing.T) {
	previous := Cfg
	t.Cleanup(func() {
		Cfg = previous
		viper.Reset()
	})
	t.Setenv("JWT_REFRESH_EXPIRE", "1234")
	if err := InitConfig(writeMinimalConfig(t)); err != nil {
		t.Fatalf("InitConfig() error = %v", err)
	}
	if Cfg.JWT.RefreshExpire != 1234 {
		t.Fatalf("jwt.refresh_expire env override = %d, want 1234", Cfg.JWT.RefreshExpire)
	}
}

// TestReleaseRejectsPlaceholderJWTSecrets 验证 release 模式拒绝公开模板密钥与历史默认密钥。
func TestReleaseRejectsPlaceholderJWTSecrets(t *testing.T) {
	previous := Cfg
	t.Cleanup(func() {
		Cfg = previous
		viper.Reset()
	})
	for name, secret := range map[string]string{
		"template": defaultJWTSecret,
		"legacy":   legacyJWTSecret,
	} {
		t.Run(name, func(t *testing.T) {
			viper.Reset()
			path := filepath.Join(t.TempDir(), "config.yaml")
			content := fmt.Sprintf("server:\n  mode: release\ndatabase:\n  driver: mysql\n  dbname: plinth\njwt:\n  secret: %s\n", secret)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatalf("write config: %v", err)
			}
			if err := InitConfig(path); err == nil {
				t.Fatalf("release mode accepted insecure JWT secret %q", secret)
			}
		})
	}

	viper.Reset()
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := "server:\n  mode: release\ndatabase:\n  driver: mysql\n  dbname: plinth\njwt:\n  secret: test-only-strong-secret-at-least-32-bytes-12345\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := InitConfig(path); err != nil {
		t.Fatalf("release mode rejected strong JWT secret: %v", err)
	}
}

func TestRuntimeReplacesInsecureJWTSecret(t *testing.T) {
	previous := Cfg
	t.Cleanup(func() { Cfg = previous })
	for _, secret := range []string{defaultJWTSecret, legacyJWTSecret} {
		Cfg.JWT.Secret = secret
		if err := replaceInsecureJWTSecret(); err != nil {
			t.Fatalf("replaceInsecureJWTSecret() error = %v", err)
		}
		if isInsecureJWTSecret(Cfg.JWT.Secret) || len(Cfg.JWT.Secret) < 32 {
			t.Fatalf("runtime secret was not replaced with a strong random value: len=%d", len(Cfg.JWT.Secret))
		}
	}
}
