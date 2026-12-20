package utils

import "testing"

// TestValidatePasswordStrength 覆盖 gva 风格的密码强度规则：
// 8~18 个字符、不含中文、数字/字母/符号至少两类。
func TestValidatePasswordStrength(t *testing.T) {
	valid := []string{
		"Abcd1234",           // 字母 + 数字
		"abcd1234!",          // 字母 + 数字 + 符号
		"ABCDEFG1",           // 大写 + 数字
		"P@ssw0rd",           // 混合
		"a1!aaaaa",           // 8 位，刚好下限
		"Abcd12345678901234", // 18 位，刚好上限
	}
	for _, pw := range valid {
		if err := ValidatePasswordStrength(pw); err != nil {
			t.Errorf("ValidatePasswordStrength(%q) = %v, want nil", pw, err)
		}
	}

	invalid := []string{
		"",                    // 空
		"abc123",              // 太短
		"abcdefgh",            // 只有字母
		"12345678",            // 只有数字
		"!@#$%^&*",            // 只有符号
		"ab12中文",              // 含中文
		"Abcd123456789012345", // 19 位，超过上限
		"aaaaaaaaaaaaaaaaaaa", // 19 位，只有字母
	}
	for _, pw := range invalid {
		if err := ValidatePasswordStrength(pw); err == nil {
			t.Errorf("ValidatePasswordStrength(%q) = nil, want error", pw)
		}
	}
}
