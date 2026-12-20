package captcha

import (
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/redis/go-redis/v9"
)

// setupCaptchaRedis 把全局缓存存储替换为指向 miniredis 的 RedisStore，
// 测试结束后恢复。验证码状态只存在 Redis 里，所以每个用例都需要它。
func setupCaptchaRedis(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previous := cache.GetStore()
	cache.InitStore(cache.NewRedisStore(client, "captcha-test:"))
	t.Cleanup(func() {
		cache.InitStore(previous)
		_ = client.Close()
	})
	return server
}

func TestGenerateAndVerifyOnce(t *testing.T) {
	setupCaptchaRedis(t)

	entry, err := Generate()
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if len(entry.ID) == 0 {
		t.Fatal("Generate() returned an empty id")
	}
	if len(entry.Code) != Length {
		t.Fatalf("code length = %d, want %d", len(entry.Code), Length)
	}
	for _, c := range entry.Code {
		if c < '0' || c > '9' {
			t.Fatalf("code %q contains non-digit %q", entry.Code, c)
		}
	}
	if !strings.HasPrefix(entry.Image, "data:image/png;base64,") {
		t.Fatalf("image is not a png data url: %.40q", entry.Image)
	}

	// 正确答案通过；同一组 (id, code) 只能使用一次。
	if !Verify(entry.ID, entry.Code) {
		t.Fatal("valid captcha was rejected")
	}
	if Verify(entry.ID, entry.Code) {
		t.Fatal("captcha was accepted twice (must be single-use)")
	}

	other, err := Generate()
	if err != nil {
		t.Fatalf("Generate() second error = %v", err)
	}
	if other.ID == entry.ID {
		t.Fatal("Generate() reused a captcha id")
	}
}

func TestVerifyRejectsWrongAndMissing(t *testing.T) {
	setupCaptchaRedis(t)

	if Verify("", "1234") {
		t.Fatal("empty id accepted")
	}
	if Verify("unknown-id", "1234") {
		t.Fatal("unknown id accepted")
	}

	entry, err := Generate()
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	// 未达到失败上限前答错不会废掉验证码：此后提交正确答案仍应通过。
	if Verify(entry.ID, "wrong-answer") {
		t.Fatal("wrong answer accepted")
	}
	if Verify(entry.ID, "") {
		t.Fatal("empty answer accepted")
	}
	if !Verify(entry.ID, entry.Code) {
		t.Fatal("captcha rejected after fewer than MaxFailures wrong answers")
	}
}

func TestVerifyInvalidatesAfterTooManyWrongAnswers(t *testing.T) {
	setupCaptchaRedis(t)

	entry, err := Generate()
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	for i := 0; i < MaxFailures; i++ {
		if Verify(entry.ID, "wrong-answer") {
			t.Fatalf("wrong answer accepted at attempt %d", i+1)
		}
	}
	// 达到失败上限后验证码已作废：正确答案也不能再用。
	if Verify(entry.ID, entry.Code) {
		t.Fatal("captcha survived MaxFailures wrong answers")
	}
}

func TestVerifyRejectsExpiredCaptcha(t *testing.T) {
	server := setupCaptchaRedis(t)

	entry, err := Generate()
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	server.FastForward(TTL + time.Second)
	if Verify(entry.ID, entry.Code) {
		t.Fatal("expired captcha accepted")
	}
}
