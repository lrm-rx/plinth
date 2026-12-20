package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
	"go.uber.org/zap"
)

// TestSwaggerRoutes 验证 /swagger/doc.json 与 /swagger/index.html 可访问，
// 且生成的规范包含核心路由。测试结束恢复全局配置与日志。
func TestSwaggerRoutes(t *testing.T) {
	previousCfg := app.Cfg
	previousLog := app.Log
	t.Cleanup(func() {
		app.Cfg = previousCfg
		app.Log = previousLog
	})
	app.Log = zap.NewNop().Sugar()
	app.Cfg.Server.Mode = gin.TestMode
	app.Cfg.Server.AllowOrigins = nil
	app.Cfg.Server.TrustedProxies = nil

	engine, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}

	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/swagger/doc.json", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("/swagger/doc.json status = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "Plinth Admin API") {
		t.Fatal("swagger doc is missing the generated API title")
	}
	for _, route := range []string{"/admin/login", "/admin/refresh", "/admin/users/{id}", "/api/upload"} {
		if !strings.Contains(body, route) {
			t.Fatalf("swagger doc is missing route %q", route)
		}
	}

	ui := httptest.NewRecorder()
	engine.ServeHTTP(ui, httptest.NewRequest(http.MethodGet, "/swagger/index.html", nil))
	if ui.Code != http.StatusOK {
		t.Fatalf("/swagger/index.html status = %d, want 200", ui.Code)
	}
	if !strings.Contains(ui.Body.String(), "swagger") {
		t.Fatal("swagger UI page does not look like the swagger index")
	}
}

func TestUploadedFileStaticRoute(t *testing.T) {
	previousCfg := app.Cfg
	previousLog := app.Log
	t.Cleanup(func() {
		app.Cfg = previousCfg
		app.Log = previousLog
	})
	app.Log = zap.NewNop().Sugar()
	app.Cfg.Server.Mode = gin.TestMode
	app.Cfg.Server.AllowOrigins = nil
	app.Cfg.Server.TrustedProxies = nil
	dir := t.TempDir()
	app.Cfg.Storage.PublicURL = "/uploads"
	app.Cfg.Storage.Directory = dir
	if err := os.MkdirAll(filepath.Join(dir, "2026", "01"), 0o755); err != nil {
		t.Fatalf("mkdir upload dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026", "01", "a.txt"), []byte("uploaded"), 0o644); err != nil {
		t.Fatalf("write uploaded file: %v", err)
	}

	engine, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/uploads/2026/01/a.txt", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "uploaded" {
		t.Fatalf("GET uploaded file = status %d body %q", rec.Code, rec.Body.String())
	}
	list := httptest.NewRecorder()
	engine.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/uploads/2026/01/", nil))
	if list.Code == http.StatusOK && strings.Contains(list.Body.String(), "a.txt") {
		t.Fatal("upload static route exposed a directory listing")
	}
}
