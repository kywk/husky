package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"husky/internal/server"
)

func TestSecurityHeaders(t *testing.T) {
	check := func(srv http.Handler, path string, status int, referrer string, hsts bool) {
		t.Helper()
		w := sendBrowserRequest(t, srv, httptest.NewRequest(http.MethodGet, path, nil), status)
		policy := w.Header().Get("Content-Security-Policy")
		if !strings.Contains(policy, "default-src 'self'") || !strings.Contains(policy, "frame-ancestors 'none'") ||
			w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Referrer-Policy") != referrer ||
			(w.Header().Get("Strict-Transport-Security") != "") != hsts {
			t.Fatalf("%s returned unexpected security headers: %v", path, w.Header())
		}
	}
	legacy := newServer(t, nil, server.Options{})
	check(legacy, "/api/v1/session", http.StatusNotFound, "no-referrer", false)
	check(legacy, "/api/v1/workspaces", http.StatusUnauthorized, "same-origin", false)
	static := legacy.SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	check(static, "/boards", http.StatusOK, "same-origin", false)

	auth, err := server.NewBrowserAuth(testConfig(), &memorySessions{})
	if err != nil {
		t.Fatal(err)
	}
	named := newServer(t, nil, server.Options{BrowserAuth: auth})
	check(named, "/api/v1/workspaces", http.StatusUnauthorized, "same-origin", true)
	check(named, "/not-found", http.StatusNotFound, "same-origin", true)
}
