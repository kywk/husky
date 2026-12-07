package server_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

const (
	browserOrigin = "https://husky.example"
	publicBase    = browserOrigin + "/husky/"
	oidcClientID  = "test-husky"
	oidcSecret    = "fixture-client-secret"
	sessionName   = "__Secure-husky_session"
	attemptName   = "__Secure-husky_oidc"
)

type issuerAttempt struct {
	nonce, challenge, scenario string
}

type testOIDCIssuer struct {
	url      string
	config   server.OIDCConfig
	attempts sync.Map
}

func newTestOIDCIssuer(t *testing.T, withLogout bool) *testOIDCIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	fixture := &testOIDCIssuer{}
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuer := "https://" + r.Host + "/realm"
		switch r.URL.Path {
		case "/realm/.well-known/openid-configuration":
			metadata := map[string]any{
				"issuer": issuer, "authorization_endpoint": issuer + "/authorize",
				"token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks",
				"authorization_response_iss_parameter_supported": true,
				"code_challenge_methods_supported":               []string{"S256"},
				"token_endpoint_auth_methods_supported":          []string{"client_secret_basic"},
			}
			if withLogout {
				metadata["end_session_endpoint"] = issuer + "/logout"
			}
			server.WriteJSON(w, http.StatusOK, metadata)
		case "/realm/jwks":
			server.WriteJSON(w, http.StatusOK, map[string]any{"keys": []map[string]string{{
				"kty": "RSA", "kid": "fixture", "alg": "RS256", "use": "sig",
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
			}}})
		case "/realm/token":
			redeemTestCode(t, fixture, key, issuer, w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	dir := t.TempDir()
	caFile := filepath.Join(dir, "oidc-ca.pem")
	secretFile := filepath.Join(dir, "secret")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: upstream.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretFile, []byte(oidcSecret+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fixture.url = upstream.URL + "/realm"
	fixture.config = server.OIDCConfig{
		PublicBaseURL: publicBase, Issuer: fixture.url, ClientID: oidcClientID, ClientSecretFile: secretFile,
		CAFile: caFile, RequiredRole: "login", SessionTTL: 15 * time.Minute,
	}
	return fixture
}

func redeemTestCode(t *testing.T, fixture *testOIDCIssuer, key *rsa.PrivateKey, issuer string, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	clientID, secret, basic := r.BasicAuth()
	attemptValue, exists := fixture.attempts.LoadAndDelete(r.FormValue("code"))
	attempt, _ := attemptValue.(issuerAttempt)
	verifier := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
	if !exists {
		// 授權碼只能用一次，重放的回呼由此遭拒。
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	if r.Method != http.MethodPost || !basic || clientID != oidcClientID || secret != oidcSecret ||
		r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("redirect_uri") != publicBase+"auth/callback" ||
		r.Form.Has("client_secret") || base64.RawURLEncoding.EncodeToString(verifier[:]) != attempt.challenge {
		t.Errorf("token exchange did not use the expected PKCE verifier, callback, and Basic client authentication")
		server.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	now := time.Now()
	claims := map[string]any{
		"iss": issuer, "sub": "issuer-stable-subject", "aud": oidcClientID,
		"exp": now.Add(time.Minute).Unix(), "iat": now.Unix(), "nonce": attempt.nonce,
		"name": "王小明", "email": "ming@example.com", "husky_roles": []string{"login", "other"},
	}
	switch attempt.scenario {
	case "outage":
		server.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "server_error"})
		return
	case "nonce":
		claims["nonce"] = "other-nonce"
	case "issuer":
		claims["iss"] = "https://other.example"
	case "audience":
		claims["aud"] = "other-client"
	case "authorized party":
		claims["aud"] = []string{oidcClientID, "other-client"}
		claims["azp"] = "other-client"
	case "expired":
		claims["exp"] = now.Add(-time.Hour).Unix()
	case "role":
		claims["husky_roles"] = []string{"read"}
	case "role type":
		claims["husky_roles"] = "login"
	case "missing subject":
		delete(claims, "sub")
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"fixture","typ":"JWT"}`))
	body, _ := json.Marshal(claims)
	message := header + "." + base64.RawURLEncoding.EncodeToString(body)
	digest := sha256.Sum256([]byte(message))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Errorf("could not sign fixture ID token: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if attempt.scenario == "signature" {
		signature[0] ^= 1
	}
	server.WriteJSON(w, http.StatusOK, map[string]string{
		"access_token": "fixture-access-token", "token_type": "Bearer",
		"id_token": message + "." + base64.RawURLEncoding.EncodeToString(signature),
	})
}

func (f *testOIDCIssuer) newServer(t *testing.T, db *store.Store, sessions provider.SessionStore, ttl time.Duration) *server.Server {
	t.Helper()
	config := f.config
	config.SessionTTL = ttl
	auth, err := server.NewBrowserAuth(t.Context(), config, sessions)
	if err != nil {
		t.Fatal(err)
	}
	return newServer(t, db, server.Options{BrowserAuth: auth, NamedUsersAreGlobalAdmins: true})
}

func (f *testOIDCIssuer) begin(t *testing.T, srv http.Handler, returnTo, scenario string) (*http.Cookie, url.Values) {
	t.Helper()
	query := url.Values{"returnTo": {returnTo}}
	req := httptest.NewRequest(http.MethodGet, "/auth/login?"+query.Encode(), nil)
	req.Header.Set("X-Forwarded-Host", "ignored.example")
	w := sendBrowserRequest(t, srv, req, http.StatusSeeOther)
	binding := requireCookie(t, w, attemptName, "/husky/auth/")
	location, err := url.Parse(w.Header().Get("Location"))
	if err != nil || location == nil || location.Scheme+"://"+location.Host+location.Path != f.url+"/authorize" {
		t.Fatalf("unexpected authorization URL: %s", w.Header().Get("Location"))
	}
	params := location.Query()
	if params.Get("client_id") != oidcClientID || params.Get("response_type") != "code" ||
		params.Get("redirect_uri") != publicBase+"auth/callback" || params.Get("code_challenge_method") != "S256" ||
		params.Get("state") == "" || params.Get("nonce") == "" || params.Get("code_challenge") == "" ||
		params.Get("state") == binding.Value || params.Has("client_secret") || params.Has("prompt") {
		t.Fatal("authorization request lacks expected redirect binding and PKCE parameters")
	}
	code := params.Get("nonce")
	f.attempts.Store(code, issuerAttempt{params.Get("nonce"), params.Get("code_challenge"), scenario})
	return binding, url.Values{"state": {params.Get("state")}, "code": {code}, "iss": {f.url}}
}

func sendBrowserRequest(t *testing.T, srv http.Handler, req *http.Request, status int) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("%s %s returned %d, want %d: %s", req.Method, req.URL.Path, w.Code, status, w.Body.String())
	}
	return w
}

func requestWithCookie(method, path string, cookie *http.Cookie, csrf, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
		req.Header.Set("Origin", browserOrigin)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func requireCookie(t *testing.T, w *httptest.ResponseRecorder, name, path string) *http.Cookie {
	t.Helper()
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == name {
			if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode ||
				cookie.Path != path || cookie.Domain != "" {
				t.Fatalf("%s cookie attributes are invalid", name)
			}
			return cookie
		}
	}
	t.Fatalf("missing %s cookie", name)
	return nil
}

func TestOIDCBrowserRejectsInvalidCallbacks(t *testing.T) {
	issuer := newTestOIDCIssuer(t, true)
	srv := issuer.newServer(t, nil, rejectingSessionStore{}, issuer.config.SessionTTL)
	for _, target := range []string{
		"https://outside.example/husky/", "//outside.example", "/husky/../outside",
		"/husky/%2e%2e/outside", "/husky/%252e%252e/outside", "/husky/%5c/outside",
		"/husky%2foutside", "/husky-else/boards", "/husky/auth/login", "/husky/api/v1/session",
	} {
		req := httptest.NewRequest(http.MethodGet, "/auth/login?returnTo="+url.QueryEscape(target), nil)
		sendBrowserRequest(t, srv, req, http.StatusBadRequest)
	}
	sendBrowserRequest(t, srv, httptest.NewRequest(http.MethodHead, "/auth/login", nil), http.StatusMethodNotAllowed)
	for _, test := range []struct {
		name   string
		status int
	}{
		{"nonce", 401}, {"issuer", 401}, {"audience", 401}, {"authorized party", 401},
		{"expired", 401}, {"signature", 401}, {"missing subject", 401},
		{"role", 403}, {"role type", 401}, {"outage", 503},
		{"missing cookie", 400}, {"wrong state", 400}, {"duplicate state", 400},
		{"wrong callback issuer", 400}, {"missing callback issuer", 400}, {"duplicate code", 400},
		{"tampered cookie", 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding, query := issuer.begin(t, srv, "/husky/", test.name)
			switch test.name {
			case "missing cookie":
				binding = nil
			case "tampered cookie":
				flipped := []byte(binding.Value)
				flipped[len(flipped)/2] ^= 1
				binding.Value = string(flipped)
			case "wrong state":
				query.Set("state", "invalid")
			case "duplicate state":
				query.Add("state", "duplicate")
			case "wrong callback issuer":
				query.Set("iss", "https://outside.example")
			case "missing callback issuer":
				query.Del("iss")
			case "duplicate code":
				query.Add("code", "duplicate")
			}
			path := "/auth/callback?" + query.Encode()
			req := requestWithCookie(http.MethodGet, path, binding, "", "")
			w := sendBrowserRequest(t, srv, req, test.status)
			if w.Header().Get("Location") != "" {
				t.Fatal("invalid callback redirected")
			}
			for _, cookie := range w.Result().Cookies() {
				if cookie.Name == sessionName {
					t.Fatal("invalid callback created a session cookie")
				}
			}
			// 通過回呼檢查的請求，重放時授權碼已用過；其餘維持拒絕原因。
			replay := test.status
			if test.status != http.StatusBadRequest {
				replay = http.StatusUnauthorized
			}
			sendBrowserRequest(t, srv, req, replay)
		})
	}
}

type rejectingSessionStore struct{}

func (rejectingSessionStore) CreateSession(context.Context, domain.OIDCIdentity, time.Duration) (string, domain.Session, error) {
	return "", domain.Session{}, errors.New("fixture must never issue a session")
}

func (rejectingSessionStore) LookupSession(context.Context, string) (domain.Session, error) {
	return domain.Session{}, errors.New("fixture unavailable")
}

func (rejectingSessionStore) RevokeSession(context.Context, string) error {
	return errors.New("fixture unavailable")
}

func TestOIDCBrowserLoginIsStateless(t *testing.T) {
	issuer := newTestOIDCIssuer(t, false)
	first := issuer.newServer(t, nil, rejectingSessionStore{}, issuer.config.SessionTTL)
	second := issuer.newServer(t, nil, rejectingSessionStore{}, issuer.config.SessionTTL)
	binding, query := issuer.begin(t, first, "/husky/", "role")
	for range 5001 {
		sendBrowserRequest(t, first, httptest.NewRequest(http.MethodGet, "/auth/login", nil), http.StatusSeeOther)
	}
	// 另一個行程可完成回呼；403 表示已通過 cookie 檢查並換到 token。
	req := requestWithCookie(http.MethodGet, "/auth/callback?"+query.Encode(), binding, "", "")
	sendBrowserRequest(t, second, req, http.StatusForbidden)
}

func TestOIDCBrowserSessionPostgres(t *testing.T) {
	ctx, db := postgresStore(t)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	issuer := newTestOIDCIssuer(t, true)
	srv := issuer.newServer(t, db, db, issuer.config.SessionTTL)
	const deepLink = "/husky/workspaces/ops/boards/service?tab=uat#candidate"
	login := func(status int, previous *http.Cookie) (*httptest.ResponseRecorder, *http.Request) {
		t.Helper()
		binding, query := issuer.begin(t, srv, deepLink, "")
		req := requestWithCookie(http.MethodGet, "/auth/callback?"+query.Encode(), binding, "", "")
		if previous != nil {
			req.AddCookie(previous)
		}
		return sendBrowserRequest(t, srv, req, status), req
	}
	workspaces := "/api/v1/workspaces"
	bearer := httptest.NewRequest(http.MethodGet, workspaces, nil)
	bearer.Header.Set("Authorization", "Bearer "+adminToken)
	sendBrowserRequest(t, srv, bearer, http.StatusUnauthorized)

	w, callback := login(http.StatusSeeOther, nil)
	if w.Header().Get("Location") != deepLink || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("callback did not restore the path with query and fragment")
	}
	sendBrowserRequest(t, srv, callback, http.StatusUnauthorized)
	cookie := requireCookie(t, w, sessionName, "/husky/")
	w = sendBrowserRequest(t, srv, requestWithCookie(http.MethodGet, "/api/v1/session", cookie, "", ""), http.StatusOK)
	session := decode[domain.Session](t, w.Body.String())
	if session.User.ID == "" || session.User.DisplayName != "王小明" || session.User.Email != "ming@example.com" ||
		session.CSRFToken == "" || session.CSRFToken == cookie.Value || !session.ExpiresAt.After(time.Now()) ||
		w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "fixture-access-token") {
		t.Fatal("unexpected browser session response")
	}
	bearer.AddCookie(cookie)
	sendBrowserRequest(t, srv, bearer, http.StatusUnauthorized)
	sendBrowserRequest(t, srv, requestWithCookie(http.MethodPost, workspaces, cookie, "", `{"name":"denied"}`), http.StatusForbidden)
	req := requestWithCookie(http.MethodPost, workspaces, cookie, session.CSRFToken, `{"name":"denied"}`)
	req.Header.Set("Origin", "https://other.example")
	sendBrowserRequest(t, srv, req, http.StatusForbidden)
	req = requestWithCookie(http.MethodPost, workspaces, cookie, session.CSRFToken, `{"name":"Named workspace"}`)
	sendBrowserRequest(t, srv, req, http.StatusCreated)

	rotated, _ := login(http.StatusSeeOther, cookie)
	oldCookie := cookie
	cookie = requireCookie(t, rotated, sessionName, "/husky/")
	if cookie.Value == oldCookie.Value {
		t.Fatal("relogin reused a session token")
	}
	sendBrowserRequest(t, srv, requestWithCookie(http.MethodGet, workspaces, oldCookie, "", ""), http.StatusUnauthorized)
	sendBrowserRequest(t, srv, requestWithCookie(http.MethodPost, "/auth/logout", cookie, session.CSRFToken, ""), http.StatusForbidden)
	w = sendBrowserRequest(t, srv, requestWithCookie(http.MethodGet, "/api/v1/session", cookie, "", ""), http.StatusOK)
	session = decode[domain.Session](t, w.Body.String())
	w = sendBrowserRequest(t, srv, requestWithCookie(http.MethodPost, "/auth/logout", cookie, session.CSRFToken, ""), http.StatusOK)
	redirect := decode[struct{ RedirectTo string }](t, w.Body.String()).RedirectTo
	logout, err := url.Parse(redirect)
	if err != nil || logout.Query().Get("post_logout_redirect_uri") != publicBase ||
		logout.Query().Get("client_id") != oidcClientID || logout.Query().Has("id_token_hint") ||
		requireCookie(t, w, sessionName, "/husky/").MaxAge != -1 {
		t.Fatal("logout did not expire the cookie and return the configured IdP logout URL")
	}
	sendBrowserRequest(t, srv, requestWithCookie(http.MethodGet, workspaces, cookie, "", ""), http.StatusUnauthorized)

	expiredSrv := issuer.newServer(t, db, db, time.Microsecond)
	binding, query := issuer.begin(t, expiredSrv, deepLink, "")
	req = requestWithCookie(http.MethodGet, "/auth/callback?"+query.Encode(), binding, "", "")
	w = sendBrowserRequest(t, expiredSrv, req, http.StatusSeeOther)
	expired := requireCookie(t, w, sessionName, "/husky/")
	sendBrowserRequest(t, expiredSrv, requestWithCookie(http.MethodGet, workspaces, expired, "", ""), http.StatusUnauthorized)

	w, _ = login(http.StatusSeeOther, nil)
	cookie = requireCookie(t, w, sessionName, "/husky/")
	if err := db.DisableUser(ctx, session.User.ID); err != nil {
		t.Fatal(err)
	}
	sendBrowserRequest(t, srv, requestWithCookie(http.MethodGet, workspaces, cookie, "", ""), http.StatusUnauthorized)
	login(http.StatusForbidden, nil)
}

func TestOIDCBrowserConfigurationFailsClosed(t *testing.T) {
	issuer := newTestOIDCIssuer(t, false)
	for _, test := range []struct {
		name   string
		change func(*server.OIDCConfig)
	}{
		{"insecure public URL", func(c *server.OIDCConfig) { c.PublicBaseURL = "http://example.com/husky/" }},
		{"unsafe public URL", func(c *server.OIDCConfig) { c.PublicBaseURL = "https://example.com/husky/../" }},
		{"missing secret", func(c *server.OIDCConfig) { c.ClientSecretFile = "" }},
		{"untrusted issuer", func(c *server.OIDCConfig) { c.CAFile = "" }},
		{"discovery unavailable", func(c *server.OIDCConfig) { c.Issuer += "/missing" }},
		{"session TTL over limit", func(c *server.OIDCConfig) { c.SessionTTL = 2 * time.Hour }},
		{"invalid session TTL", func(c *server.OIDCConfig) { c.SessionTTL = 0 }},
		{"undeclared admission", func(c *server.OIDCConfig) { c.RequiredRole = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := issuer.config
			test.change(&config)
			if _, err := server.NewBrowserAuth(t.Context(), config, rejectingSessionStore{}); err == nil {
				t.Fatal("OIDC startup accepted invalid configuration")
			}
		})
	}
	open := issuer.config
	open.RequiredRole, open.AllowAnyUser = "", true
	if _, err := server.NewBrowserAuth(t.Context(), open, rejectingSessionStore{}); err != nil {
		t.Fatal(err)
	}
	auth, err := server.NewBrowserAuth(t.Context(), issuer.config, rejectingSessionStore{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.New(nil, server.Options{BrowserAuth: auth, DevelopmentAdminToken: adminToken}); err == nil {
		t.Fatal("OIDC server accepted legacy bearer credentials")
	}
	srv := newServer(t, nil, server.Options{})
	w := sendBrowserRequest(t, srv, httptest.NewRequest(http.MethodGet, "/api/v1/session", nil), http.StatusNotFound)
	if !strings.Contains(w.Body.String(), "oidc_not_enabled") {
		t.Fatal("legacy server did not advertise its authentication mode")
	}
}
