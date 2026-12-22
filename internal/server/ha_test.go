package server_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"husky/internal/domain"
	"husky/internal/hatest"
	"husky/internal/server"
)

// HA-AC07: two API replicas share PostgreSQL. A session created on A is
// visible on B, logout on B revokes it on A, and the login limit counts the
// same account and source across both replicas.
func TestHABrowserSessionAcrossReplicas(t *testing.T) {
	ctx, db := postgresStore(t)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	directory := mockDirectory(t, false)
	replica := func() http.Handler {
		auth, err := server.NewBrowserAuth(directory, db)
		if err != nil {
			t.Fatal(err)
		}
		return newServer(t, db, server.Options{BrowserAuth: auth, NamedUsersAreGlobalAdmins: true})
	}
	a, b := replica(), replica()
	w := sendBrowserRequest(t, a, loginRequest("alice", "valid"), 200)
	cookie := requireCookie(t, w, sessionName, "/husky/")
	session := decode[domain.Session](t, w.Body.String())
	sendBrowserRequest(t, b, requestWithCookie("GET", "/api/v1/session", cookie, "", ""), 200)
	sendBrowserRequest(t, b, requestWithCookie("POST", "/auth/logout", cookie, session.CSRFToken, ""), 204)
	sendBrowserRequest(t, a, requestWithCookie("GET", "/api/v1/session", cookie, "", ""), 401)

	// Alternate failed logins for one account; a forged forwarding header must
	// not create a fresh source either.
	var codes []int
	for i := range 6 {
		req := loginRequest("bob", "wrong")
		req.Header.Set("X-Forwarded-For", "198.51.100."+strings.Repeat("1", i+1))
		target := a
		if i%2 == 1 {
			target = b
		}
		codes = append(codes, httptestRecorder(target, req))
	}
	for i, code := range codes {
		want := http.StatusUnauthorized
		if i == 5 {
			want = http.StatusTooManyRequests
		}
		if code != want {
			t.Fatalf("alternating attempts %v, want five 401 then 429", codes)
		}
	}

	// Concurrent attempts for a fresh account through both replicas spend the
	// budget exactly once.
	var wg sync.WaitGroup
	var mu sync.Mutex
	passed := 0
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			target := a
			if i%2 == 1 {
				target = b
			}
			if httptestRecorder(target, loginRequest("carol", "wrong")) != http.StatusTooManyRequests {
				mu.Lock()
				passed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if passed != 5 {
		t.Fatalf("%d concurrent attempts passed the shared limit, want 5", passed)
	}

	// No silent fallback to a per-process counter when the database is gone.
	db.Close()
	if code := httptestRecorder(a, loginRequest("dave", "wrong")); code != http.StatusServiceUnavailable {
		t.Fatalf("limiter without database answered %d", code)
	}
	_ = hatest.Strict
}

func httptestRecorder(h http.Handler, req *http.Request) int {
	w := &statusWriter{header: http.Header{}}
	h.ServeHTTP(w, req)
	return w.code
}

type statusWriter struct {
	header http.Header
	code   int
}

func (w *statusWriter) Header() http.Header { return w.header }
func (w *statusWriter) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.code = 200
	}
	return len(b), nil
}
func (w *statusWriter) WriteHeader(code int) { w.code = code }
