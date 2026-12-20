package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lrm-rx/plinth/internal/app"
)

func TestCORSAllowsFrontendCustomHeaders(t *testing.T) {
	previous := app.Cfg
	t.Cleanup(func() { app.Cfg = previous })
	app.Cfg.Server.AllowOrigins = []string{"https://admin.example.test"}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(Cors())
	router.GET("/admin/users", func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(http.MethodOptions, "/admin/users", nil)
	req.Header.Set("Origin", "https://admin.example.test")
	req.Header.Set("Access-Control-Request-Method", "GET")
	req.Header.Set("Access-Control-Request-Headers", "authorization,x-tenant-code,x-refresh-token")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	allowHeaders := strings.ToLower(rec.Header().Get("Access-Control-Allow-Headers"))
	for _, want := range []string{"authorization", "x-tenant-code", "x-refresh-token"} {
		if !strings.Contains(allowHeaders, want) {
			t.Fatalf("Access-Control-Allow-Headers = %q, missing %q", allowHeaders, want)
		}
	}
}
