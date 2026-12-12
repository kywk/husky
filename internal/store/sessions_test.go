package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
)

func TestPostgresNamedIdentityBinding(t *testing.T) {
	db := openPostgresSchema(t)
	ctx := t.Context()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var sessions provider.SessionStore = db
	identity := domain.ExternalIdentity{
		Issuer: "https://idp.example/realms/husky", Subject: "test-user",
		DisplayName: "王小明", Email: "ming@example.com",
	}

	const callbacks = 12
	type login struct {
		token   string
		session domain.Session
		err     error
	}
	start := make(chan struct{})
	results := make(chan login, callbacks)
	for range callbacks {
		go func() {
			<-start
			token, session, err := sessions.CreateSession(ctx, identity, time.Hour)
			results <- login{token, session, err}
		}()
	}
	close(start)

	first := <-results
	tokens := make(map[string]bool, callbacks)
	csrfTokens := make(map[string]bool, callbacks)
	checkLogin := func(result login) {
		t.Helper()
		if result.err != nil {
			t.Fatal(result.err)
		}
		want := domain.Subject{ID: first.session.User.ID, NamedUser: true}
		if got := result.session.Subject(); got.ID == "" || got != want {
			t.Fatalf("session subject = %+v, want %+v", got, want)
		}
		if result.token == "" || tokens[result.token] || result.session.CSRFToken == "" ||
			csrfTokens[result.session.CSRFToken] || result.session.CSRFToken == result.token {
			t.Fatal("each sign-in must issue a fresh session token and a separate CSRF token")
		}
		tokens[result.token] = true
		csrfTokens[result.session.CSRFToken] = true
	}
	checkLogin(first)
	for range callbacks - 1 {
		checkLogin(<-results)
	}
	var users int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil || users != 1 {
		t.Fatalf("concurrent first sign-ins stored %d users, error = %v", users, err)
	}

	identity.DisplayName = "王明"
	identity.Email = "wang@example.com"
	_, renamed, err := sessions.CreateSession(ctx, identity, time.Hour)
	wantUser := domain.NamedUser{ID: first.session.User.ID, DisplayName: "王明", Email: "wang@example.com"}
	if err != nil || renamed.User != wantUser {
		t.Fatalf("sign-in after profile update: user = %+v, error = %v", renamed.User, err)
	}
	restored, err := sessions.LookupSession(ctx, first.token)
	if err != nil || restored.User != wantUser || !restored.ExpiresAt.Equal(first.session.ExpiresAt) ||
		restored.CSRFToken != first.session.CSRFToken {
		t.Fatalf("lookup after profile update: user = %+v, expiry = %v, error = %v", restored.User, restored.ExpiresAt, err)
	}

	seenIDs := map[string]bool{wantUser.ID: true}
	for _, key := range [][2]string{
		{"https://idp.example/realms/Husky", "test-user"},
		{"https://idp.example/realms/husky", "Test-user"},
	} {
		other := identity
		other.Issuer, other.Subject = key[0], key[1]
		_, session, err := sessions.CreateSession(ctx, other, time.Hour)
		if err != nil || session.User.ID == "" || seenIDs[session.User.ID] {
			t.Fatalf("same profile with distinct identity: user = %+v, error = %v", session.User, err)
		}
		seenIDs[session.User.ID] = true
	}
}

func TestPostgresSessionLifecycle(t *testing.T) {
	db := openPostgresSchema(t)
	ctx := t.Context()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	identity := domain.ExternalIdentity{Issuer: "https://idp.example", Subject: "user", DisplayName: "測試人員"}
	other := domain.ExternalIdentity{Issuer: identity.Issuer, Subject: "coworker"}
	create := func(identity domain.ExternalIdentity, lifetime time.Duration) (string, domain.Session) {
		t.Helper()
		token, session, err := db.CreateSession(ctx, identity, lifetime)
		if err != nil {
			t.Fatal(err)
		}
		return token, session
	}
	expectInvalid := func(token string) {
		t.Helper()
		session, err := db.LookupSession(ctx, token)
		if !errors.Is(err, provider.ErrInvalidSession) || session != (domain.Session{}) {
			t.Fatalf("lookup of invalid session: error = %v", err)
		}
	}

	unknown := strings.Repeat("A", 43)
	first, session := create(identity, time.Hour)
	key, err := base64.RawURLEncoding.DecodeString(first)
	if err != nil || len(key) != 32 {
		t.Fatal("cookie token must encode 32 bytes as base64url")
	}
	wantDigest := sha256.Sum256(key)
	var storedDigest []byte
	if err := db.Pool().QueryRow(ctx, `SELECT token_digest FROM user_sessions WHERE user_id = $1`, session.User.ID).
		Scan(&storedDigest); err != nil || !bytes.Equal(storedDigest, wantDigest[:]) {
		t.Fatalf("session must persist a SHA-256 digest, error = %v", err)
	}
	second, _ := create(identity, time.Hour)
	coworker, _ := create(other, time.Hour)
	expired, _ := create(identity, time.Microsecond)
	for _, token := range []string{"", "malformed", unknown, expired, session.CSRFToken} {
		expectInvalid(token)
	}
	if token, session, err := db.CreateSession(ctx, identity, 0); !errors.Is(err, ErrInvalid) || token != "" || session.User.ID != "" {
		t.Fatalf("sign-in with invalid lifetime: error = %v", err)
	}
	if _, _, err := db.CreateSession(ctx, domain.ExternalIdentity{Issuer: identity.Issuer}, time.Hour); !errors.Is(err, ErrInvalid) {
		t.Fatalf("sign-in without subject: error = %v", err)
	}

	for _, token := range []string{first, first, "", unknown} {
		if err := db.RevokeSession(ctx, token); err != nil {
			t.Fatal(err)
		}
	}
	expectInvalid(first)
	if _, err := db.LookupSession(ctx, second); err != nil {
		t.Fatalf("revoking one session affected the sibling session: %v", err)
	}
	if err := db.RevokeUserSessions(ctx, session.User.ID); err != nil {
		t.Fatal(err)
	}
	expectInvalid(second)
	relogged, relogin := create(identity, time.Hour)
	if relogin.Subject() != session.Subject() {
		t.Fatal("revoking sessions changed the user's subject")
	}

	for range 2 {
		if err := db.DisableUser(ctx, session.User.ID); err != nil {
			t.Fatal(err)
		}
	}
	expectInvalid(relogged)
	if _, err := db.LookupSession(ctx, coworker); err != nil {
		t.Fatalf("revoking or disabling one user affected a different user: %v", err)
	}
	identity.DisplayName = "停用期間的改名"
	if token, session, err := db.CreateSession(ctx, identity, time.Hour); !errors.Is(err, provider.ErrUserDisabled) ||
		token != "" || session.User.ID != "" {
		t.Fatalf("new sign-in for disabled user: error = %v", err)
	}
	if user, err := db.NamedUserByID(ctx, session.User.ID); err != nil || user != session.User {
		t.Fatalf("historical actor after disable: user = %+v, error = %v", user, err)
	}
	for _, operation := range []func() error{
		func() error { return db.RevokeUserSessions(ctx, "00000000-0000-0000-0000-000000000001") },
		func() error { return db.DisableUser(ctx, "development-admin") },
	} {
		if err := operation(); !errors.Is(err, ErrNotFound) {
			t.Fatalf("operation on a missing named user: error = %v", err)
		}
	}
}

func TestPostgresDisableUserDuringSignIn(t *testing.T) {
	db := openPostgresSchema(t)
	ctx := t.Context()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	identity := domain.ExternalIdentity{Issuer: "https://idp.example", Subject: "user"}
	_, first, err := db.CreateSession(ctx, identity, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	const callbacks = 12
	type signIn struct {
		token string
		err   error
	}
	start := make(chan struct{})
	results := make(chan signIn, callbacks)
	for range callbacks {
		go func() {
			<-start
			token, _, err := db.CreateSession(ctx, identity, time.Hour)
			results <- signIn{token, err}
		}()
	}
	close(start)
	if err := db.DisableUser(ctx, first.User.ID); err != nil {
		t.Fatal(err)
	}
	for range callbacks {
		result := <-results
		switch {
		case result.err == nil:
			if _, err := db.LookupSession(ctx, result.token); !errors.Is(err, provider.ErrInvalidSession) {
				t.Fatalf("session issued during disable is still usable: %v", err)
			}
		case !errors.Is(result.err, provider.ErrUserDisabled):
			t.Fatal(result.err)
		}
	}
	var unrevoked int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM user_sessions WHERE user_id = $1 AND revoked_at IS NULL`,
		first.User.ID).Scan(&unrevoked); err != nil || unrevoked != 0 {
		t.Fatalf("disabled user has %d unrevoked sessions, error = %v", unrevoked, err)
	}
}
