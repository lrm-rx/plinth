// Package utils 提供跨模块复用的零散工具：密码哈希（bcrypt）、
// cron 快捷表达式与分页参数解析等。
package utils

import (
	"sync"

	"golang.org/x/crypto/bcrypt"
)

// HashPassword 用 bcrypt 对明文密码做加盐哈希（代价因子取默认值），返回可直接存入数据库的哈希串。
// bcrypt 是单向算法：只能校验、无法还原明文，因此即使数据库泄露，原始密码也不会暴露。
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

// CheckPassword 校验明文密码与 bcrypt 哈希是否匹配。
// 盐值内嵌在哈希串中，CompareHashAndPassword 会自动取出，因此无需单独保存盐。
func CheckPassword(password, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// dummyHash 是一个合法的 bcrypt 哈希（首次使用时按与真实口令相同的代价因子生成），
// 只用于「用户不存在」分支消耗与真实校验相当的时间。
var dummyHash = sync.OnceValue(func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("plinth-dummy-password"), bcrypt.DefaultCost)
	return h
})

// DummyPasswordCheck 做一次与真实密码校验等价的 bcrypt 比较并丢弃结果。
// 调用方在用户不存在时调用它，使「用户名不存在」与「密码错误」两条路径耗时接近，
// 避免攻击者通过响应时间差异枚举有效用户名（时序攻击防护）。
func DummyPasswordCheck(password string) {
	_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
}
