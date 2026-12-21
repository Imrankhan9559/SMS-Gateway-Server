package handlers

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/android-sms-gateway/server/internal/sms-gateway/modules/web"
	"github.com/gofiber/fiber/v2"
	"go.uber.org/zap"
)

func TestWebRoutes(t *testing.T) {
	t.Setenv("PUBLIC_BASE_URL", "https://gateway.example")
	app := fiber.New()
	newWebPagesHandler(Config{}, zap.NewNop()).Register(app)
	newWebHandler(Config{}, nil, nil, nil, nil, zap.NewNop()).Register(app.Group("/api"))
	for _, tc := range []struct {
		method, path string
		status       int
		contains     string
	}{
		{"GET", "/login", 200, "login.js"},
		{"GET", "/dashboard", 200, "dashboard.js"},
		{"GET", "/assets/dashboard.js", 200, "/messages"},
		{"GET", "/guide", 200, "https://gateway.example/api/mobile/v1"},
		{"GET", "/api/web/v1/guide", 200, "https://gateway.example/api/mobile/v1"},
		{"GET", "/api/web/v1/auth/session", 401, ""},
		{"POST", "/api/web/v1/auth/login", 400, ""},
		{"POST", "/api/web/v1/auth/logout", 401, ""},
		{"GET", "/api/web/v1/messages/sent", 401, ""},
		{"GET", "/api/web/v1/messages/received", 401, ""},
		{"POST", "/api/web/v1/messages", 401, ""},
		{"POST", "/api/webhooks/v1/incoming", 401, ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			res, err := app.Test(httptest.NewRequest(tc.method, tc.path, nil))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != tc.status || !strings.Contains(string(body), tc.contains) {
				t.Fatalf("status %d, expected %d containing %q, read error %v", res.StatusCode, tc.status, tc.contains, err)
			}
		})
	}
}

func TestWebIdentityAndCSRF(t *testing.T) {
	if !phoneMatches("15551234", "1234") || phoneMatches("1234", "15551234") || phoneMatches("123", "123") || phoneMatches("15551234", "5678") {
		t.Fatal("incorrect SIM matching")
	}
	svc := new(web.Service)
	token := svc.CSRFToken("first")
	if !svc.ValidateCSRF("first", token) || svc.ValidateCSRF("second", token) || svc.ValidateCSRF("first", "") {
		t.Fatal("CSRF token must be bound to session")
	}
}
