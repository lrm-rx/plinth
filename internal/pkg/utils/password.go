package utils

import (
	"errors"
	"fmt"
	"regexp"
	"unicode/utf8"
)

// 密码强度规则（与 go-vue-admin-api 的 password 校验一致）：
//   - 长度 8~18 个字符；
//   - 不能包含中文；
//   - 至少包含 数字 / 字母 / 符号 三类中的两类。
const (
	PasswordMinLength = 8
	PasswordMaxLength = 18
)

var (
	passwordDigits  = regexp.MustCompile(`[0-9]`)
	passwordLetters = regexp.MustCompile(`[A-Za-z]`)
	passwordSymbols = regexp.MustCompile(`[^0-9A-Za-z]`)
	passwordHan     = regexp.MustCompile(`\p{Han}`)
)

// ValidatePasswordStrength 校验明文密码的强度，不满足时返回可直接展示给用户的中文错误。
// 只用于「设置新密码」的入口（创建用户 / 修改用户密码）；登录校验不走这里，
// 以免历史遗留的弱密码账户被直接锁定在门外。
func ValidatePasswordStrength(password string) error {
	n := utf8.RuneCountInString(password)
	if n < PasswordMinLength || n > PasswordMaxLength {
		return fmt.Errorf("密码长度需为 %d-%d 个字符", PasswordMinLength, PasswordMaxLength)
	}
	if passwordHan.MatchString(password) {
		return errors.New("密码不能包含中文")
	}

	classes := 0
	if passwordDigits.MatchString(password) {
		classes++
	}
	if passwordLetters.MatchString(password) {
		classes++
	}
	if passwordSymbols.MatchString(password) {
		classes++
	}
	if classes < 2 {
		return errors.New("密码需至少包含数字、字母、符号中的两类")
	}
	return nil
}
