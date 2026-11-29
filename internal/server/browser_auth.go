package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"husky/internal/domain"
	"husky/internal/provider"
)

const (
	sessionCookie  = "__Secure-husky_session"
	attemptCookie  = "__Secure-husky_oidc"
	csrfHeader     = "X-CSRF-Token"
	attemptTTL     = 10 * time.Minute
	maxAttempts    = 4096
	sessionPattern = "GET /api/v1/session"
)

type BrowserAuth struct {
	oidc       *oidcClient
	sessions   provider.SessionStore
	sessionTTL time.Duration

	pendingMu sync.Mutex
	pending   map[string]loginAttempt
}

func NewBrowserAuth(ctx context.Context, config OIDCConfig, sessions provider.SessionStore) (*BrowserAuth, error) {
	if sessions == nil {
		return nil, errors.New("OIDC requires a session store")
	}
	if config.SessionTTL < time.Microsecond || config.SessionTTL > maxSessionTTL {
		return nil, fmt.Errorf("HUSKY_SESSION_TTL must be between %s and %s", time.Microsecond, maxSessionTTL)
	}
	client, err := newOIDCClient(ctx, config)
	if err != nil {
		return nil, err
	}
	return &BrowserAuth{
		oidc: client, sessions: sessions, sessionTTL: config.SessionTTL,
		pending: make(map[string]loginAttempt),
	}, nil
}

func (s *Server) registerBrowserAuth(auth *BrowserAuth) {
	if auth == nil {
		s.HandlePublic(sessionPattern, browserAuthHandler(func(w http.ResponseWriter, _ *http.Request) {
			WriteJSON(w, http.StatusNotFound, errorResponse{Code: "oidc_not_enabled"})
		}))
		return
	}
	s.HandlePublic("GET /auth/login", browserAuthHandler(auth.login))
	s.HandlePublic("GET /auth/callback", browserAuthHandler(auth.callback))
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
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["returnTo"]) > 1 {
		WriteJSON(w, http.StatusBadRequest, errorResponse{Code: "invalid_return_path"})
		return
	}
	returnTo, ok := b.oidc.returnPath(query.Get("returnTo"))
	if !ok {
		WriteJSON(w, http.StatusBadRequest, errorResponse{Code: "invalid_return_path"})
		return
	}
	now := time.Now()
	attempt := loginAttempt{
		state: oauth2.GenerateVerifier(), nonce: oauth2.GenerateVerifier(), verifier: oauth2.GenerateVerifier(),
		returnTo: returnTo, expiresAt: now.Add(attemptTTL),
	}
	binding := oauth2.GenerateVerifier()
	if !b.saveAttempt(now, requestCookie(r, attemptCookie), binding, attempt) {
		WriteJSON(w, http.StatusServiceUnavailable, errorResponse{Code: "authentication_unavailable"})
		return
	}
	writeAuthCookie(w, attemptCookie, binding, b.oidc.base.Path+"auth/", attempt.expiresAt, int(attemptTTL/time.Second))
	http.Redirect(w, r, b.oidc.authorizationURL(attempt), http.StatusSeeOther)
}

func (b *BrowserAuth) saveAttempt(now time.Time, previous, binding string, attempt loginAttempt) bool {
	b.pendingMu.Lock()
	defer b.pendingMu.Unlock()
	delete(b.pending, previous)
	for key, candidate := range b.pending {
		if !candidate.expiresAt.After(now) {
			delete(b.pending, key)
		}
	}
	if len(b.pending) >= maxAttempts {
		return false
	}
	b.pending[binding] = attempt
	return true
}

func (b *BrowserAuth) consumeAttempt(binding, state string) (loginAttempt, bool) {
	b.pendingMu.Lock()
	defer b.pendingMu.Unlock()
	attempt, ok := b.pending[binding]
	if !ok || subtle.ConstantTimeCompare([]byte(attempt.state), []byte(state)) != 1 {
		return loginAttempt{}, false
	}
	delete(b.pending, binding)
	return attempt, attempt.expiresAt.After(time.Now())
}

func (b *BrowserAuth) callback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["state"]) != 1 {
		writeInvalidCallback(w)
		return
	}
	attempt, ok := b.consumeAttempt(requestCookie(r, attemptCookie), query.Get("state"))
	if !ok {
		writeInvalidCallback(w)
		return
	}
	writeAuthCookie(w, attemptCookie, "", b.oidc.base.Path+"auth/", time.Unix(1, 0), -1)
	if (b.oidc.requireIssuer || query.Has("iss")) &&
		(len(query["iss"]) != 1 || query.Get("iss") != b.oidc.issuer) {
		writeInvalidCallback(w)
		return
	}
	if len(query["code"]) != 1 || query.Get("code") == "" || query.Has("error") {
		writeInvalidCallback(w)
		return
	}
	identity, err := b.oidc.exchange(r.Context(), query.Get("code"), attempt)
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
	writeAuthCookie(w, sessionCookie, token, b.oidc.base.Path, session.ExpiresAt, 0)
	http.Redirect(w, r, attempt.returnTo, http.StatusSeeOther)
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
	writeAuthCookie(w, sessionCookie, "", b.oidc.base.Path, time.Unix(1, 0), -1)
	if redirectTo := b.oidc.logoutURL(); redirectTo != "" {
		WriteJSON(w, http.StatusOK, struct {
			RedirectTo string `json:"redirectTo"`
		}{RedirectTo: redirectTo})
		return
	}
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
		origin := r.Header.Values("Origin")
		if len(header) != 1 || session.CSRFToken == "" ||
			subtle.ConstantTimeCompare([]byte(session.CSRFToken), []byte(header[0])) != 1 ||
			(len(origin) > 0 && (len(origin) != 1 || origin[0] != b.oidc.base.Scheme+"://"+b.oidc.base.Host)) {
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

func writeInvalidCallback(w http.ResponseWriter) {
	WriteJSON(w, http.StatusBadRequest, errorResponse{Code: "invalid_oidc_callback"})
}

func writeBrowserAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrUnauthenticated), errors.Is(err, provider.ErrInvalidSession):
		WriteJSON(w, http.StatusUnauthorized, errorResponse{Code: "unauthenticated"})
	case errors.Is(err, errOIDCInvalid):
		WriteJSON(w, http.StatusUnauthorized, errorResponse{Code: "invalid_oidc_token"})
	case errors.Is(err, ErrForbidden), errors.Is(err, provider.ErrUserDisabled):
		WriteJSON(w, http.StatusForbidden, errorResponse{Code: "forbidden"})
	default:
		slog.Warn("browser authentication unavailable")
		WriteJSON(w, http.StatusServiceUnavailable, errorResponse{Code: "authentication_unavailable"})
	}
}
