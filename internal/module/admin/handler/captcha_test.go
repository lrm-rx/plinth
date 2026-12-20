package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"github.com/lrm-rx/plinth/internal/pkg/cache"
	"github.com/lrm-rx/plinth/internal/pkg/errcode"
	"github.com/redis/go-redis/v9"
)

func setupCaptchaHandlerTest(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previousStore := cache.GetStore()
	cache.InitStore(cache.NewRedisStore(client, "handler-test:"))
	t.Cleanup(func() {
		cache.InitStore(previousStore)
		_ = client.Close()
	})

	previousCfg := app.Cfg
	app.Cfg.Login = app.LoginConfig{
		CaptchaEnabled:      true,
		MaxFailures:         5,
		LockMinutes:         30,
		IPRateLimit:         20,
		IPRateWindowSeconds: 60,
	}
	t.Cleanup(func() { app.Cfg = previousCfg })
}

func getCaptchaResponse(t *testing.T) (int, map[string]interface{}) {
	t.Helper()
	engine := gin.New()
	engine.GET("/admin/captcha", NewCaptchaHandler().Get)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/captcha", nil)
	req.RemoteAddr = "192.0.2.10:12345"
	engine.ServeHTTP(w, req)

	var body struct {
		Code    int                    `json:"code"`
		Message string                 `json:"message"`
		Data    map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode captcha response: %v (body=%s)", err, w.Body.String())
	}
	return body.Code, body.Data
}

// TestCaptchaHandlerEnabled 验证开启验证码时接口返回 id 与 PNG data URL。
func TestCaptchaHandlerEnabled(t *testing.T) {
	setupCaptchaHandlerTest(t)

	code, data := getCaptchaResponse(t)
	if code != 0 {
		t.Fatalf("captcha response code = %d, want 0", code)
	}
	if enabled, _ := data["enabled"].(bool); !enabled {
		t.Fatalf("enabled = %v, want true", data["enabled"])
	}
	id, _ := data["captcha_id"].(string)
	if id == "" {
		t.Fatal("captcha_id is empty")
	}
	image, _ := data["image"].(string)
	if !strings.HasPrefix(image, "data:image/png;base64,") {
		t.Fatalf("image is not a png data url: %.40q", image)
	}
}

// TestCaptchaHandlerDisabled 验证关闭验证码时接口返回 enabled=false 且不生成图片。
func TestCaptchaHandlerDisabled(t *testing.T) {
	setupCaptchaHandlerTest(t)
	app.Cfg.Login.CaptchaEnabled = false

	code, data := getCaptchaResponse(t)
	if code != 0 {
		t.Fatalf("captcha response code = %d, want 0", code)
	}
	if enabled, _ := data["enabled"].(bool); enabled {
		t.Fatalf("enabled = %v, want false", data["enabled"])
	}
	if _, ok := data["image"]; ok {
		t.Fatal("disabled captcha response should not contain an image")
	}
}

// TestCaptchaHandlerRateLimited 验证验证码接口受按 IP 的固定窗口限流保护。
func TestCaptchaHandlerRateLimited(t *testing.T) {
	setupCaptchaHandlerTest(t)
	app.Cfg.Login.IPRateLimit = 2

	for i := 1; i <= 2; i++ {
		if code, _ := getCaptchaResponse(t); code != 0 {
			t.Fatalf("request %d: captcha response code = %d, want 0", i, code)
		}
	}
	code, _ := getCaptchaResponse(t)
	if code != errcode.ErrTooManyRequests {
		t.Fatalf("request over limit: code = %d, want ErrTooManyRequests(%d)", code, errcode.ErrTooManyRequests)
	}
}
