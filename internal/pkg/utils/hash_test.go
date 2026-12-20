package utils

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// TestPasswordHashAndCheck 覆盖密码哈希与校验的核心路径。
func TestPasswordHashAndCheck(t *testing.T) {
	const password = "correct horse battery staple"

	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if hash == password {
		t.Fatal("password hash must not contain the plain password")
	}
	if !CheckPassword(password, hash) {
		t.Fatal("CheckPassword() rejected the correct password")
	}
	if CheckPassword("wrong password", hash) {
		t.Fatal("CheckPassword() accepted an incorrect password")
	}

	// bcrypt 每次哈希都会使用随机盐，因此同一密码两次哈希的结果必然不同。
	secondHash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("second HashPassword() error = %v", err)
	}
	if secondHash == hash {
		t.Fatal("bcrypt hashes should use distinct salts")
	}
}

// TestDummyPasswordCheckUsesValidHash 验证时序防护用的假哈希是合法的 bcrypt 串：
// 若它无法被解析，bcrypt.CompareHashAndPassword 会立刻返回错误，起不到等时作用。
func TestDummyPasswordCheckUsesValidHash(t *testing.T) {
	cost, err := bcrypt.Cost(dummyHash())
	if err != nil {
		t.Fatalf("dummy hash is not a valid bcrypt hash: %v", err)
	}
	if cost != bcrypt.DefaultCost {
		t.Fatalf("dummy hash cost = %d, want DefaultCost(%d)", cost, bcrypt.DefaultCost)
	}
	DummyPasswordCheck("any-password") // 不应 panic
}
