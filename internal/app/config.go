package app

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	Timezone string         `mapstructure:"timezone"`
	Server   ServerConfig   `mapstructure:"server"`
	Login    LoginConfig    `mapstructure:"login"`
	Tenancy  TenancyConfig  `mapstructure:"tenancy"`
	Database DatabaseConfig `mapstructure:"database"`
	Redis    RedisConfig    `mapstructure:"redis"`
	JWT      JWTConfig      `mapstructure:"jwt"`
	Casbin   CasbinConfig   `mapstructure:"casbin"`
	Log      LogConfig      `mapstructure:"log"`
	Storage  StorageConfig  `mapstructure:"storage"`
	Task     TaskConfig     `mapstructure:"task"`
}

type TaskConfig struct {
	Concurrency int      `mapstructure:"concurrency"`
	Queues      []string `mapstructure:"queues"`
}

type ServerConfig struct {
	Port         int      `mapstructure:"port"`
	Mode         string   `mapstructure:"mode"`
	AllowOrigins []string `mapstructure:"allow_origins"`
	// TrustedProxies 是允许其 X-Forwarded-For / X-Real-IP 被采信的代理地址（IP 或 CIDR）。
	// 留空表示不信任任何代理，ClientIP 直接取 TCP 对端地址——否则客户端可伪造
	// X-Forwarded-For 绕过按 IP 的登录/验证码限流，并污染审计日志里的来源 IP。
	// 部署在 Nginx/Traefik 等反向代理之后时，填代理自身的地址或网段。
	TrustedProxies []string `mapstructure:"trusted_proxies"`
}

// LoginConfig 是登录安全策略：图形验证码、账户锁定与按 IP 的请求限流。
// 这几项都是「失败尝试」维度上的防线：
//   - 验证码抬高自动化撞库的成本；
//   - 账户锁定按账号维度封禁（不随换 IP 失效），挡住分布式撞库；
//   - IP 限流限制单个来源的总请求速率，挡住刷验证码与广撒网式尝试。
type LoginConfig struct {
	CaptchaEnabled      bool `mapstructure:"captcha_enabled"`
	MaxFailures         int  `mapstructure:"max_failures"`
	LockMinutes         int  `mapstructure:"lock_minutes"`
	IPRateLimit         int  `mapstructure:"ip_rate_limit"`
	IPRateWindowSeconds int  `mapstructure:"ip_rate_window_seconds"`
}

// LockDuration 返回账户锁定时长。
func (c LoginConfig) LockDuration() time.Duration {
	return time.Duration(c.LockMinutes) * time.Minute
}

// IPRateWindow 返回 IP 限流窗口长度。
func (c LoginConfig) IPRateWindow() time.Duration {
	return time.Duration(c.IPRateWindowSeconds) * time.Second
}

// TenancyConfig 控制「多租户模式」开关，默认开启。
// 关闭后系统以单租户方式运行：
//   - 登录忽略请求中的 tenant_code（及 username@租户 写法），一律落到平台租户(0)；
//   - 不再做多租户同名账号的「选择租户」流程；
//   - 租户管理接口不注册；公开接口（配置/上传/租户列表）不再按 tenant_code 解析，
//     固定读平台租户的数据；/api/tenants 只返回平台租户一项。
//
// 可通过配置文件 tenancy.enabled 或环境变量 TENANCY_ENABLED（true/false）控制。
type TenancyConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

type DatabaseConfig struct {
	Driver       string `mapstructure:"driver"`
	Host         string `mapstructure:"host"`
	Port         int    `mapstructure:"port"`
	Username     string `mapstructure:"username"`
	Password     string `mapstructure:"password"`
	DBName       string `mapstructure:"dbname"`
	Charset      string `mapstructure:"charset"`
	MaxIdleConns int    `mapstructure:"max_idle_conns"`
	MaxOpenConns int    `mapstructure:"max_open_conns"`
	LogLevel     string `mapstructure:"log_level"`
}

// DSN 生成数据库连接串。timezone（IANA 时区名，如 Asia/Shanghai）会直接写入
// PostgreSQL 的连接串；MySQL 则使用 loc=Local，跟随 InitTimezone 设置的进程级
// time.Local，让两种数据库共用同一个时区。
func (d *DatabaseConfig) DSN(timezone string) string {
	switch d.Driver {
	case "postgres":
		return fmt.Sprintf(
			"host=%s port=%d user=%s password=%s dbname=%s sslmode=disable TimeZone=%s",
			d.Host, d.Port, d.Username, d.Password, d.DBName, timezone,
		)
	default:
		return fmt.Sprintf(
			"%s:%s@tcp(%s:%d)/%s?charset=%s&parseTime=True&loc=Local",
			d.Username, d.Password, d.Host, d.Port, d.DBName, d.Charset,
		)
	}
}

type RedisConfig struct {
	Host      string `mapstructure:"host"`
	Port      int    `mapstructure:"port"`
	Password  string `mapstructure:"password"`
	DB        int    `mapstructure:"db"`
	KeyPrefix string `mapstructure:"key_prefix"`
}

func (r *RedisConfig) Addr() string {
	return fmt.Sprintf("%s:%d", r.Host, r.Port)
}

type JWTConfig struct {
	Secret string `mapstructure:"secret"`
	// Expire 是 access token 有效期（秒）。
	Expire int64 `mapstructure:"expire"`
	// RefreshExpire 是 refresh token 有效期（秒），为 0 时按 7 天处理。
	RefreshExpire int64  `mapstructure:"refresh_expire"`
	Issuer        string `mapstructure:"issuer"`
}

// RefreshTTL 返回 refresh token 的有效期；未配置时回退为 7 天。
func (c JWTConfig) RefreshTTL() time.Duration {
	if c.RefreshExpire <= 0 {
		return 7 * 24 * time.Hour
	}
	return time.Duration(c.RefreshExpire) * time.Second
}

type CasbinConfig struct {
	ModelPath string `mapstructure:"model_path"`
}

type LogConfig struct {
	Level      string `mapstructure:"level"`
	Format     string `mapstructure:"format"`
	Directory  string `mapstructure:"directory"`
	MaxSize    int    `mapstructure:"max_size"`
	MaxBackups int    `mapstructure:"max_backups"`
	MaxAge     int    `mapstructure:"max_age"`
}

type StorageConfig struct {
	Directory         string            `mapstructure:"directory"`
	PublicURL         string            `mapstructure:"public_url"`
	MaxSize           int64             `mapstructure:"max_size"`
	RateLimit         int               `mapstructure:"rate_limit"`
	RateWindowSeconds int               `mapstructure:"rate_window_seconds"`
	AllowedTypes      map[string]string `mapstructure:"allowed_types"`
}

// Cfg 是全局配置对象：InitConfig 解析完配置文件后填充它，包内各处直接读取。
var Cfg Config

// defaultJWTSecret 是 config.yaml.example 中自带的公开占位密钥，生产环境绝不可使用。
// legacyJWTSecret 是早期示例/默认配置使用过的公开密钥，也必须一并拒绝，避免升级后留下已知密钥。
const (
	defaultJWTSecret = "plinth-jwt-secret-key-change-in-production"
	legacyJWTSecret  = "d919498c-f836-4a65-e6de-1a4f26959e64"
)

func isInsecureJWTSecret(secret string) bool {
	return secret == defaultJWTSecret || secret == legacyJWTSecret
}

// replaceInsecureJWTSecret 把模板/历史默认密钥替换为进程级随机密钥。
// 这样即便以 debug 模式直接复制模板启动，公开密钥也不能用于伪造令牌；
// 重启后旧令牌失效，这是使用不安全默认值时的预期安全代价。
func replaceInsecureJWTSecret() error {
	if !isInsecureJWTSecret(Cfg.JWT.Secret) {
		return nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("generate ephemeral jwt secret: %w", err)
	}
	Cfg.JWT.Secret = hex.EncodeToString(b)
	return nil
}

func InitConfig(cfgFile string) error {
	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
	} else {
		viper.SetConfigName("config")
		viper.SetConfigType("yaml")
		viper.AddConfigPath("./configs")
		viper.AddConfigPath(".")
	}

	setConfigDefaults()

	// 允许环境变量覆盖嵌套的配置键，例如环境变量
	// DATABASE_HOST 可以覆盖 database.host（供 deployments/docker-compose.yaml 等部署方式使用）。
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	if err := viper.ReadInConfig(); err != nil {
		return fmt.Errorf("read config failed: %w", err)
	}
	if err := viper.Unmarshal(&Cfg); err != nil {
		return fmt.Errorf("unmarshal config failed: %w", err)
	}
	// viper 的 AutomaticEnv 对「只靠默认值存在、配置文件里没写」的键在 Unmarshal 时
	// 可能拿不到环境变量，因此多租户开关单独显式读取 TENANCY_ENABLED，保证无论
	// 配置文件是否包含 tenancy 段都能用环境变量控制。
	if raw, ok := os.LookupEnv("TENANCY_ENABLED"); ok {
		enabled, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return fmt.Errorf("invalid TENANCY_ENABLED %q (want true/false): %w", raw, err)
		}
		Cfg.Tenancy.Enabled = enabled
	}
	if err := validateConfig(); err != nil {
		return err
	}
	return nil
}

// setConfigDefaults 为各项配置注册默认值（优先级最低，配置文件与环境变量会覆盖它们）。
func setConfigDefaults() {
	viper.SetDefault("timezone", "Asia/Shanghai")
	viper.SetDefault("server.port", 8080)
	viper.SetDefault("server.mode", "debug")
	viper.SetDefault("server.trusted_proxies", []string{})
	// 登录安全默认值：开启验证码、5 次失败锁定 30 分钟、每 IP 每分钟 20 次登录请求。
	viper.SetDefault("login.captcha_enabled", true)
	viper.SetDefault("login.max_failures", 5)
	viper.SetDefault("login.lock_minutes", 30)
	viper.SetDefault("login.ip_rate_limit", 20)
	viper.SetDefault("login.ip_rate_window_seconds", 60)
	// 多租户模式默认开启；单租户部署可设 tenancy.enabled=false 或 TENANCY_ENABLED=false。
	viper.SetDefault("tenancy.enabled", true)
	viper.SetDefault("database.max_idle_conns", 10)
	viper.SetDefault("database.max_open_conns", 100)
	viper.SetDefault("jwt.expire", 7200)
	viper.SetDefault("jwt.refresh_expire", 604800)
	viper.SetDefault("storage.directory", "storage/uploads")
	viper.SetDefault("storage.public_url", "/uploads")
	viper.SetDefault("storage.max_size", 10)
	viper.SetDefault("storage.rate_limit", 60)
	viper.SetDefault("storage.rate_window_seconds", 60)
	viper.SetDefault("storage.allowed_types", map[string]string{
		"jpg":  "image/jpeg",
		"jpeg": "image/jpeg",
		"png":  "image/png",
		"gif":  "image/gif",
		"webp": "image/webp",
	})
	viper.SetDefault("task.concurrency", 10)
}

// InitTimezone 根据配置设置进程级的 time.Local，让所有依赖 time.Now()/time.Local 的
// 场景——日志、JWT、GORM 时间戳、MySQL 的 loc=Local、asynq 调度器——共用同一个
// 时区。应在 InitConfig 之后立即调用。
func InitTimezone() error {
	loc, err := time.LoadLocation(Cfg.Timezone)
	if err != nil {
		return fmt.Errorf("load timezone %q: %w", Cfg.Timezone, err)
	}
	time.Local = loc
	return nil
}

// validateConfig 在必填字段缺失时快速失败；若运行在 release（生产）模式下，
// 还会拒绝默认值或强度不足的 JWT 密钥。
func validateConfig() error {
	if Cfg.Database.Driver == "" {
		return fmt.Errorf("database.driver is required")
	}
	if Cfg.Database.DBName == "" {
		return fmt.Errorf("database.dbname is required")
	}
	if Cfg.JWT.Secret == "" {
		return fmt.Errorf("jwt.secret is required")
	}
	if Cfg.JWT.Expire <= 0 {
		return fmt.Errorf("jwt.expire must be > 0")
	}
	if Cfg.JWT.RefreshExpire <= 0 {
		return fmt.Errorf("jwt.refresh_expire must be > 0")
	}
	if Cfg.Server.Mode == "release" {
		if isInsecureJWTSecret(Cfg.JWT.Secret) {
			return fmt.Errorf("jwt.secret must be changed from the default value in release mode")
		}
		if len(Cfg.JWT.Secret) < 32 {
			return fmt.Errorf("jwt.secret must be at least 32 bytes in release mode")
		}
	}

	// 登录安全配置的取值校验：小于 1 的阈值没有安全意义，直接拒绝启动。
	login := Cfg.Login
	if login.MaxFailures < 1 {
		return fmt.Errorf("login.max_failures must be >= 1")
	}
	if login.LockMinutes < 1 {
		return fmt.Errorf("login.lock_minutes must be >= 1")
	}
	if login.IPRateLimit < 1 {
		return fmt.Errorf("login.ip_rate_limit must be >= 1")
	}
	if login.IPRateWindowSeconds < 1 {
		return fmt.Errorf("login.ip_rate_window_seconds must be >= 1")
	}

	// 可信代理条目必须是合法 IP 或 CIDR，否则 gin 会拒绝设置，这里提前在启动期报错。
	for _, proxy := range Cfg.Server.TrustedProxies {
		if net.ParseIP(proxy) != nil {
			continue
		}
		if _, _, err := net.ParseCIDR(proxy); err != nil {
			return fmt.Errorf("server.trusted_proxies contains invalid address %q", proxy)
		}
	}
	return nil
}
