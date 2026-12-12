package server_test

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
	"github.com/go-ldap/ldap/v3"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/server"
)

const browserOrigin = "https://husky.example"
const sessionName = "__Secure-husky_session"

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

func testConfig() server.LDAPConfig {
	return server.LDAPConfig{PublicBaseURL: browserOrigin + "/husky", URL: "ldaps://directory.example", BaseDN: "dc=example", RequiredGroupDN: "cn=staff,dc=example", SessionTTL: time.Hour}
}

type memorySessions struct {
	token   string
	session domain.Session
	id      domain.ExternalIdentity
	count   int
}

func (m *memorySessions) CreateSession(_ context.Context, id domain.ExternalIdentity, ttl time.Duration) (string, domain.Session, error) {
	if m.token != "" {
		return "", domain.Session{}, fmt.Errorf("old session still active")
	}
	m.id = id
	m.count++
	m.token = fmt.Sprintf("token-%d", m.count)
	m.session = domain.Session{User: domain.NamedUser{ID: "abc", DisplayName: id.DisplayName, Email: id.Email}, CSRFToken: "csrf", ExpiresAt: time.Now().Add(ttl)}
	return m.token, m.session, nil
}
func (m *memorySessions) LookupSession(_ context.Context, token string) (domain.Session, error) {
	if token != m.token {
		return domain.Session{}, provider.ErrInvalidSession
	}
	return m.session, nil
}
func (m *memorySessions) RevokeSession(_ context.Context, token string) error {
	if token == m.token {
		m.token = ""
	}
	return nil
}

func loginRequest(user, password string) *http.Request {
	req := requestWithCookie("POST", "/auth/login", nil, "", fmt.Sprintf(`{"username":%q,"password":%q}`, user, password))
	req.Header.Set("Origin", browserOrigin)
	return req
}

func TestLDAPBrowserLogin(t *testing.T) {
	for _, startTLS := range []bool{false, true} {
		t.Run(fmt.Sprintf("StartTLS=%v", startTLS), func(t *testing.T) {
			cfg := mockDirectory(t, startTLS)
			sessions := &memorySessions{}
			auth, err := server.NewBrowserAuth(cfg, sessions)
			if err != nil {
				t.Fatal(err)
			}
			srv := newServer(t, nil, server.Options{BrowserAuth: auth})
			sendBrowserRequest(t, srv, httptest.NewRequest("GET", "/api/v1/session", nil), 401)
			w := sendBrowserRequest(t, srv, loginRequest("alice", "valid"), 200)
			cookie := requireCookie(t, w, sessionName, "/husky/")
			if sessions.id.Subject != "00112233-4455-6677-8899-aabbccddeeff" || sessions.id.DisplayName != "Alice" || sessions.id.Email != "a@example.test" || sessions.id.Issuer == "" {
				t.Fatalf("bad identity %+v", sessions.id)
			}
			restored := sendBrowserRequest(t, srv, requestWithCookie("GET", "/api/v1/session", cookie, "", ""), 200)
			if w.Body.String() != restored.Body.String() || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), `"csrfToken":"csrf"`) {
				t.Fatal("invalid session response")
			}
			bearer := requestWithCookie("GET", "/api/v1/workspaces", cookie, "", "")
			bearer.Header.Set("Authorization", "Bearer dev")
			sendBrowserRequest(t, srv, bearer, 401)
			req := loginRequest("alice", "valid")
			req.AddCookie(cookie)
			next := requireCookie(t, sendBrowserRequest(t, srv, req, 200), sessionName, "/husky/")
			sendBrowserRequest(t, srv, requestWithCookie("GET", "/api/v1/session", cookie, "", ""), 401)
			sendBrowserRequest(t, srv, requestWithCookie("POST", "/auth/logout", next, "wrong", ""), 403)
			w = sendBrowserRequest(t, srv, requestWithCookie("POST", "/auth/logout", next, "csrf", ""), 204)
			if requireCookie(t, w, sessionName, "/husky/").MaxAge != -1 || w.Body.Len() != 0 {
				t.Fatal("logout did not clear cookie")
			}
			sendBrowserRequest(t, srv, requestWithCookie("GET", "/api/v1/session", next, "", ""), 401)
		})
	}
}

func TestLDAPBrowserRejected(t *testing.T) {
	dev := newServer(t, nil, server.Options{})
	if !strings.Contains(sendBrowserRequest(t, dev, httptest.NewRequest("GET", "/api/v1/session", nil), 404).Body.String(), "auth_not_enabled") {
		t.Fatal("development session")
	}
	sessions := &memorySessions{}
	auth, err := server.NewBrowserAuth(mockDirectory(t, false), sessions)
	if err != nil {
		t.Fatal(err)
	}
	srv := newServer(t, nil, server.Options{BrowserAuth: auth})
	for _, origin := range []string{"", "https://elsewhere.example"} {
		req := loginRequest("alice", "valid")
		req.Header.Set("Origin", origin)
		sendBrowserRequest(t, srv, req, 403)
	}
	sendBrowserRequest(t, srv, loginRequest("alice", ""), 400)
	sendBrowserRequest(t, srv, loginRequest("*)(uid=*))(|(uid=*", "valid"), 401)
	sendBrowserRequest(t, srv, loginRequest("outsider", "valid"), 403)
	for _, user := range []string{"unknown", "duplicate", "missingid"} {
		w := sendBrowserRequest(t, srv, loginRequest(user, "valid"), 401)
		if !strings.Contains(w.Body.String(), "invalid_credentials") {
			t.Fatal(w.Body.String())
		}
	}
	for _, user := range []string{"alice", "alice", "alice", "alice", "ALICE"} {
		req := loginRequest(user, "bad")
		if user == "ALICE" {
			req.RemoteAddr = "192.0.2.2:123"
		}
		w := sendBrowserRequest(t, srv, req, 401)
		if !strings.Contains(w.Body.String(), "invalid_credentials") {
			t.Fatal(w.Body.String())
		}
	}
	req := loginRequest("Alice", "valid")
	req.RemoteAddr = "192.0.2.3:987"
	w := sendBrowserRequest(t, srv, req, 429)
	if w.Header().Get("Retry-After") == "" || sessions.count != 0 {
		t.Fatal("limiting or rejection failed")
	}
}

func TestLDAPBrowserSessionPostgres(t *testing.T) {
	ctx, db := postgresStore(t)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	auth, err := server.NewBrowserAuth(mockDirectory(t, false), db)
	if err != nil {
		t.Fatal(err)
	}
	srv := newServer(t, db, server.Options{BrowserAuth: auth, NamedUsersAreGlobalAdmins: true})
	w := sendBrowserRequest(t, srv, loginRequest("alice", "valid"), 200)
	cookie := requireCookie(t, w, sessionName, "/husky/")
	session := decode[domain.Session](t, w.Body.String())
	sendBrowserRequest(t, srv, requestWithCookie("POST", "/api/v1/workspaces", cookie, session.CSRFToken, `{"name":"Named workspace"}`), 201)
	if err := db.DisableUser(ctx, session.User.ID); err != nil {
		t.Fatal(err)
	}
	sendBrowserRequest(t, srv, requestWithCookie("GET", "/api/v1/session", cookie, "", ""), 401)
	sendBrowserRequest(t, srv, loginRequest("alice", "valid"), 403)
}

// 以實際 BER 訊息驗證 TLS 升級、服務 Bind、使用者查詢與驗密順序。
func mockDirectory(t *testing.T, startTLS bool) server.LDAPConfig {
	t.Helper()
	cert := httptest.NewTLSServer(nil)
	defer cert.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() { listener.Close(); <-done })
	cfg := testConfig()
	cfg.URL = "ldaps://" + listener.Addr().String()
	cfg.StartTLS = startTLS
	if startTLS {
		cfg.URL = "ldap://" + listener.Addr().String()
		cfg.UserIDAttr = "objectGUID"
		cfg.GroupBaseDN = "ou=groups,dc=example"
		cfg.GroupFilter = "(member=%s)"
	}
	cfg.BindDN = "cn=reader,dc=example"
	cfg.BindPasswordFile = filepath.Join(t.TempDir(), "secret")
	cfg.CAFile = filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(cfg.BindPasswordFile, []byte("reader-pass\n"), 0400); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.CAFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(done)
		for {
			raw, err := listener.Accept()
			if err != nil {
				return
			}
			raw.SetDeadline(time.Now().Add(4 * time.Second))
			serveDirectory(t, raw, cert.TLS, cfg)
			raw.Close()
		}
	}()
	return cfg
}

func serveDirectory(t *testing.T, conn net.Conn, config *tls.Config, cfg server.LDAPConfig) {
	var id *ber.Packet
	send := func(tag ber.Tag, fields ...*ber.Packet) {
		msg := ber.NewSequence("")
		msg.AppendChild(id)
		op := ber.Encode(ber.ClassApplication, ber.TypeConstructed, tag, nil, "")
		for _, field := range fields {
			op.AppendChild(field)
		}
		msg.AppendChild(op)
		conn.Write(msg.Bytes())
	}
	str := func(value string) *ber.Packet {
		return ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, value, "")
	}
	result := func(tag ber.Tag, code int) {
		send(tag, ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, code, ""), str(""), str(""))
	}
	read := func() *ber.Packet {
		msg, err := ber.ReadPacket(conn)
		if err != nil {
			return nil
		}
		id = msg.Children[0]
		return msg.Children[1]
	}
	if cfg.StartTLS {
		op := read()
		if op == nil || op.Tag != ldap.ApplicationExtendedRequest {
			t.Error("missing TLS upgrade")
			return
		}
		result(ldap.ApplicationExtendedResponse, 0)
	}
	conn = tls.Server(conn, config)
	const userDN = "cn=Alice (QA),dc=example"
	bound := ""
	for {
		op := read()
		if op == nil {
			return
		}
		switch op.Tag {
		case ldap.ApplicationBindRequest:
			dn, pass := op.Children[1].Data.String(), op.Children[2].Data.String()
			if (dn == cfg.BindDN && pass == "reader-pass") || (dn == userDN && pass == "valid") {
				bound = dn
				result(ldap.ApplicationBindResponse, 0)
			} else {
				result(ldap.ApplicationBindResponse, 49)
			}
		case ldap.ApplicationSearchRequest:
			if bound != cfg.BindDN {
				t.Error("search without service bind")
				return
			}
			filter, err := ldap.DecompileFilter(op.Children[6])
			if err != nil {
				t.Error(err)
				return
			}
			if op.Children[0].Data.String() == cfg.GroupBaseDN {
				if filter != "(member="+ldap.EscapeFilter(userDN)+")" {
					t.Errorf("group filter %s", filter)
					return
				}
				send(ldap.ApplicationSearchResultEntry, str("CN=Staff,DC=example"), ber.NewSequence(""))
			} else if !strings.Contains(filter, "uid=unknown") {
				attrs := ber.NewSequence("")
				add := func(key, value string) {
					attr := ber.NewSequence("")
					attr.AppendChild(str(key))
					values := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "")
					values.AppendChild(str(value))
					attr.AppendChild(values)
					attrs.AppendChild(attr)
				}
				add("cn", "Alice")
				add("mail", "a@example.test")
				if cfg.StartTLS {
					add("objectGUID", "\x33\x22\x11\x00\x55\x44\x77\x66\x88\x99\xaa\xbb\xcc\xdd\xee\xff")
				} else {
					if !strings.Contains(filter, "uid=missingid") {
						add("entryUUID", "00112233-4455-6677-8899-aabbccddeeff")
					}
					if !strings.Contains(filter, "uid=outsider") {
						add("memberOf", "CN=Staff,DC=example")
					}
				}
				send(ldap.ApplicationSearchResultEntry, str(userDN), attrs)
				if strings.Contains(filter, "uid=duplicate") {
					send(ldap.ApplicationSearchResultEntry, str(userDN), attrs)
				}
			}
			result(ldap.ApplicationSearchResultDone, 0)
		default:
			return
		}
	}
}
