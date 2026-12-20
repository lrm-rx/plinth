// Package jwt 封装基于 golang-jwt 的 JWT 签发与校验（HS256），
// 业务声明见 Claims，密钥统一取自全局配置 app.Cfg.JWT.Secret。
//
// 登录会签发一对令牌：
//   - access token：短期（jwt.expire 秒），随业务请求的 Authorization 头发送；
//   - refresh token：长期（jwt.refresh_expire 秒），只用于 /admin/refresh 换取新的一对令牌。
//
// 两者用 TokenType 声明区分：业务中间件只接受 access token，刷新接口只接受 refresh token，
// 避免「拿长期令牌当短期用」或「拿短期令牌无限续期」。
package jwt

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/lrm-rx/plinth/internal/app"
)

// 令牌类型：写在 Claims.TokenType 中，用于区分 access 与 refresh。
const (
	TokenTypeAccess  = "access"
	TokenTypeRefresh = "refresh"
)

// Claims 是写入 JWT 的自定义声明：除业务字段（租户、用户 ID、用户名、角色码、
// 令牌版本、令牌类型）外，还内嵌 jwt.RegisteredClaims，携带标准声明
// （ExpiresAt 过期时间、IssuedAt 签发时间、Issuer 签发者）。
// 多租户下 TenantID/TenantCode 决定该 token 只能在哪个租户内使用，
// 鉴权中间件与仓储过滤都以它为准。
type Claims struct {
	TenantID     uint     `json:"tenant_id"`
	TenantCode   string   `json:"tenant_code"`
	UserID       uint     `json:"user_id"`
	Username     string   `json:"username"`
	RoleCodes    []string `json:"role_codes"`
	TokenVersion int      `json:"token_version"`
	TokenType    string   `json:"token_type"`
	jwt.RegisteredClaims
}

// TokenPair 是登录 / 刷新接口签发的一对令牌及其过期时间。
type TokenPair struct {
	AccessToken      string
	RefreshToken     string
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
}

// GenerateTokenPair 用 HS256 签发 access + refresh 两个令牌。
// 两个令牌携带相同的业务声明（租户、用户、角色、token 版本），仅 TokenType 与
// 过期时间不同：access 用 jwt.expire，refresh 用 jwt.refresh_expire（默认 7 天）。
func GenerateTokenPair(tenantID uint, tenantCode string, userID uint, username string, roleCodes []string, tokenVersion int) (*TokenPair, error) {
	cfg := app.Cfg.JWT
	now := time.Now()
	pair := &TokenPair{
		AccessExpiresAt:  now.Add(time.Duration(cfg.Expire) * time.Second),
		RefreshExpiresAt: now.Add(cfg.RefreshTTL()),
	}

	base := func(tokenType string, expiresAt time.Time) Claims {
		return Claims{
			TenantID:     tenantID,
			TenantCode:   tenantCode,
			UserID:       userID,
			Username:     username,
			RoleCodes:    roleCodes,
			TokenVersion: tokenVersion,
			TokenType:    tokenType,
			RegisteredClaims: jwt.RegisteredClaims{
				ExpiresAt: jwt.NewNumericDate(expiresAt),
				IssuedAt:  jwt.NewNumericDate(now),
				Issuer:    cfg.Issuer,
				// jti 保证同一秒内签发的同名令牌也互不相同；否则同一用户同一秒
				// 刷新会得到一模一样的 refresh token，轮换形同虚设。
				ID: newTokenID(),
			},
		}
	}

	accessToken, err := sign(base(TokenTypeAccess, pair.AccessExpiresAt))
	if err != nil {
		return nil, err
	}
	refreshToken, err := sign(base(TokenTypeRefresh, pair.RefreshExpiresAt))
	if err != nil {
		return nil, err
	}
	pair.AccessToken = accessToken
	pair.RefreshToken = refreshToken
	return pair, nil
}

// newTokenID 生成一个 16 字节随机的 JWT ID（jti）。
func newTokenID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// GenerateToken 兼容旧调用方：只签发 access token。
func GenerateToken(tenantID uint, tenantCode string, userID uint, username string, roleCodes []string, tokenVersion int) (string, error) {
	pair, err := GenerateTokenPair(tenantID, tenantCode, userID, username, roleCodes, tokenVersion)
	if err != nil {
		return "", err
	}
	return pair.AccessToken, nil
}

func sign(claims Claims) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(app.Cfg.JWT.Secret))
}

// ParseToken 解析并校验 JWT：先用 keyfunc 校验签名算法与密钥，再校验签名与过期时间
// （jwt/v5 默认校验 ExpiresAt 等标准声明），全部通过后才返回其中的 Claims。
// 调用方必须自行判断 Claims.TokenType 是否符合预期。
func ParseToken(tokenString string) (*Claims, error) {
	return parse(tokenString, true)
}

// ParseTokenIgnoreExpiry 解析并校验签名，但忽略过期时间——仅供「登出时把已过期的
// 令牌也加入黑名单」「刷新接口识别旧 refresh token 的过期时间」等场景使用。
// 不能用于业务鉴权。
func ParseTokenIgnoreExpiry(tokenString string) (*Claims, error) {
	return parse(tokenString, false)
}

func parse(tokenString string, validateExpiry bool) (*Claims, error) {
	// keyfunc 在校验签名前先确认令牌使用的算法属于 HMAC 族，再把全局密钥交给库去验签。
	// 显式校验算法可以防止“算法混淆攻击”（例如把 alg 篡改为 none 或非对称算法）。
	opts := []jwt.ParserOption{jwt.WithValidMethods([]string{"HS256"})}
	if !validateExpiry {
		opts = append(opts, jwt.WithoutClaimsValidation())
	}
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		// 返回 HMAC 验签所需的共享密钥。
		return []byte(app.Cfg.JWT.Secret), nil
	}, opts...)
	if err != nil {
		return nil, err
	}

	// token.Valid 表示验签、过期时间等标准校验均已通过。
	if claims, ok := token.Claims.(*Claims); ok && token.Valid {
		return claims, nil
	}
	return nil, errors.New("invalid token")
}
