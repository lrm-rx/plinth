package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRedactJSONNeverReturnsRawInvalidContent(t *testing.T) {
	raw := []byte(`{"password":"very-secret","pad":"` + strings.Repeat("A", 9000))
	got := redactJSON(raw)
	if strings.Contains(got, "very-secret") {
		t.Fatalf("redactJSON leaked raw invalid JSON: %q", got[:200])
	}
	if got != redactedBodyPlaceholder {
		t.Fatalf("redactJSON invalid input = %q, want placeholder", got)
	}
}

func TestCaptureRequestOversizedBodyIsRedactedAndRestored(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := "LeakPass123!"
	body := `{"username":"u1","password":"` + secret + `","pad":"` + strings.Repeat("A", 9000) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req

	captured := captureRequest(c)
	if strings.Contains(captured, secret) {
		t.Fatalf("captured audit body leaked password: %q", captured[:300])
	}
	if !strings.Contains(captured, redactedBodyPlaceholder) {
		t.Fatalf("captured audit body missing truncation placeholder: %q", captured)
	}
	restored, err := io.ReadAll(c.Request.Body)
	if err != nil {
		t.Fatalf("read restored request body: %v", err)
	}
	if string(restored) != body {
		t.Fatalf("request body was not restored after capture (len=%d, want=%d)", len(restored), len(body))
	}
}

func TestCaptureRequestFormRedactsSensitiveFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	req := httptest.NewRequest(http.MethodPut, "/admin/users/1", strings.NewReader("username=alice&password=FormSecret123&new_password=AnotherSecret"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req
	captured := captureRequest(c)
	if strings.Contains(captured, "FormSecret123") || strings.Contains(captured, "AnotherSecret") {
		t.Fatalf("urlencoded capture leaked password: %q", captured)
	}
	if !strings.Contains(captured, "username=alice") {
		t.Fatalf("urlencoded capture lost non-sensitive field: %q", captured)
	}
}
