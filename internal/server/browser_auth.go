package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
)

const (
	sessionCookie  = "__Secure-husky_session"
	csrfHeader     = "X-CSRF-Token"
	sessionPattern = "GET /api/v1/session"
)

type BrowserAuth struct {
	authenticate func(context.Context, string, string) (domain.ExternalIdentity, error)
	origin, path string
	sessions     provider.SessionStore
	sessionTTL   time.Duration
	limit        loginLimiter
}

func NewBrowserAuth(config LDAPConfig, sessions provider.SessionStore) (*BrowserAuth, error) {
	if sessions == nil {
		return nil, errors.New("LDAP requires a session store")
	}
	client, err := NewLDAPClient(config)
	if err != nil {
		return nil, err
	}
	base := client.base
	return &BrowserAuth{authenticate: client.Authenticate, origin: "https://" + base.Host, path: base.Path, sessions: sessions, sessionTTL: config.SessionTTL}, nil
}

func (s *Server) registerBrowserAuth(auth *BrowserAuth) {
	if auth == nil {
		s.HandlePublic(sessionPattern, browserAuthHandler(func(w http.ResponseWriter, _ *http.Request) {
			WriteJSON(w, http.StatusNotFound, errorResponse{Code: "auth_not_enabled"})
		}))
		return
	}
	s.HandlePublic("POST /auth/login", browserAuthHandler(auth.login))
	s.HandlePublic(sessionPattern, browserAuthHandler(auth.session))
	s.HandlePublic("POST /auth/logout", browserAuthHandler(auth.logout))
}

func browserAuthHandler(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next(w, r)
	}
}

func (b *BrowserAuth) login(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Values("Authorization")) != 0 {
		writeBrowserAuthError(w, ErrUnauthenticated)
		return
	}
	if !b.sameOrigin(r) {
		writeBrowserAuthError(w, ErrForbidden)
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		WriteJSON(w, http.StatusBadRequest, errorResponse{Code: "invalid_request"})
		return
	}
	data, err := ReadJSON[struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}](w, r)
	user := strings.TrimSpace(data.Username)
	if err != nil || user == "" || data.Password == "" {
		WriteJSON(w, http.StatusBadRequest, errorResponse{Code: "invalid_request"})
		return
	}
	if !b.limit.allow(r.RemoteAddr, user, time.Now()) {
		w.Header().Set("Retry-After", "60")
		WriteJSON(w, http.StatusTooManyRequests, errorResponse{Code: "rate_limited"})
		return
	}
	identity, err := b.authenticate(r.Context(), user, data.Password)
	if err != nil {
		writeBrowserAuthError(w, err)
		return
	}
	if previous := requestCookie(r, sessionCookie); previous != "" {
		if err := b.sessions.RevokeSession(r.Context(), previous); err != nil {
			writeBrowserAuthError(w, err)
			return
		}
	}
	token, session, err := b.sessions.CreateSession(r.Context(), identity, b.sessionTTL)
	if err != nil {
		writeBrowserAuthError(w, err)
		return
	}
	writeAuthCookie(w, sessionCookie, token, b.path, session.ExpiresAt, 0)
	WriteJSON(w, http.StatusOK, session)
}

func (b *BrowserAuth) session(w http.ResponseWriter, r *http.Request) {
	session, _, err := b.readSession(r)
	if err != nil {
		writeBrowserAuthError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, session)
}

func (b *BrowserAuth) logout(w http.ResponseWriter, r *http.Request) {
	_, token, err := b.readSession(r)
	if err != nil {
		writeBrowserAuthError(w, err)
		return
	}
	if err := b.sessions.RevokeSession(r.Context(), token); err != nil {
		writeBrowserAuthError(w, err)
		return
	}
	writeAuthCookie(w, sessionCookie, "", b.path, time.Unix(1, 0), -1)
	w.WriteHeader(http.StatusNoContent)
}

func (b *BrowserAuth) Authenticate(r *http.Request) (domain.Subject, error) {
	session, _, err := b.readSession(r)
	if err != nil {
		return domain.Subject{}, err
	}
	return session.Subject(), nil
}

func (b *BrowserAuth) readSession(r *http.Request) (domain.Session, string, error) {
	token := requestCookie(r, sessionCookie)
	if token == "" || len(r.Header.Values("Authorization")) != 0 {
		return domain.Session{}, "", ErrUnauthenticated
	}
	session, err := b.sessions.LookupSession(r.Context(), token)
	if err != nil {
		return domain.Session{}, "", err
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
	default:
		header := r.Header.Values(csrfHeader)

		if len(header) != 1 || session.CSRFToken == "" ||
			subtle.ConstantTimeCompare([]byte(session.CSRFToken), []byte(header[0])) != 1 ||
			!b.sameOrigin(r) {
			return domain.Session{}, "", ErrForbidden
		}
	}
	return session, token, nil
}

func requestCookie(r *http.Request, name string) string {
	cookies := r.CookiesNamed(name)
	if len(cookies) != 1 {
		return ""
	}
	return cookies[0].Value
}

func writeAuthCookie(w http.ResponseWriter, name, value, path string, expires time.Time, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: path, Expires: expires, MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
}

func (b *BrowserAuth) sameOrigin(r *http.Request) bool {
	origin := r.Header.Values("Origin")
	return len(origin) == 1 && origin[0] == b.origin
}

func writeBrowserAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrUnauthenticated), errors.Is(err, provider.ErrInvalidSession):
		WriteJSON(w, http.StatusUnauthorized, errorResponse{Code: "unauthenticated"})
	case errors.Is(err, errInvalidCredentials):
		WriteJSON(w, http.StatusUnauthorized, errorResponse{Code: "invalid_credentials"})
	case errors.Is(err, ErrForbidden), errors.Is(err, provider.ErrUserDisabled):
		WriteJSON(w, http.StatusForbidden, errorResponse{Code: "forbidden"})
	default:
		slog.Warn("browser authentication unavailable")
		WriteJSON(w, http.StatusServiceUnavailable, errorResponse{Code: "authentication_unavailable"})
	}
}

// 每個 API 程序分別計算來源 IP 及帳號最近一分鐘的嘗試次數。
// 僅採用 TCP 對端位址，避免直接信任可偽造的轉送標頭。
type loginLimiter struct {
	mu        sync.Mutex
	attempts  map[[32]byte][]time.Time
	nextSweep time.Time
}

func (l *loginLimiter) allow(remote, user string, now time.Time) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := sha256.Sum256([]byte("ip:" + host))
	account := sha256.Sum256([]byte("user:" + strings.ToLower(user)))
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.attempts == nil {
		l.attempts = make(map[[32]byte][]time.Time)
	}
	cutoff := now.Add(-time.Minute)
	if !now.Before(l.nextSweep) {
		for k, times := range l.attempts {
			if !times[len(times)-1].After(cutoff) {
				delete(l.attempts, k)
			}
		}
		l.nextSweep = now.Add(time.Minute)
	}
	if len(l.attempts) >= 65536 {
		return false
	}
	recent := func(k [32]byte) []time.Time {
		times := l.attempts[k]
		for len(times) > 0 && !times[0].After(cutoff) {
			times = times[1:]
		}
		return times
	}
	ips, users := recent(ip), recent(account)
	if len(ips) >= 30 || len(users) >= 5 {
		return false
	}
	l.attempts[ip] = append(ips, now)
	l.attempts[account] = append(users, now)
	return true
}
