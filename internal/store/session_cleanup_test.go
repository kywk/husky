package store

import (
	"testing"
	"time"

	"husky/internal/domain"
)

func TestPostgresDeleteStaleSessions(t *testing.T) {
	db := openPostgresSchema(t)
	ctx := t.Context()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	identity := domain.ExternalIdentity{Issuer: "https://idp.example/realms/husky", Subject: "cleanup-user"}
	create := func(age, revoked string) string {
		t.Helper()
		token, _, err := db.CreateSession(ctx, identity, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool().Exec(ctx, `UPDATE user_sessions SET
			created_at = created_at - $1::interval, expires_at = expires_at - $1::interval,
			revoked_at = statement_timestamp() - NULLIF($2, '')::interval
			WHERE token_digest = sha256($3)`, age, revoked, decodeSessionToken(token)); err != nil {
			t.Fatal(err)
		}
		return token
	}
	active := create("0", "")
	create("2 days", "")       // 到期但仍在保留期
	create("0", "1 day")       // 撤銷但仍在保留期
	create("8 days", "")       // 到期超過保留期
	create("0", "8 days")      // 撤銷超過保留期
	create("9 days", "8 days") // 兩者皆是

	const retention = 7 * 24 * time.Hour
	for _, want := range []int64{2, 1, 0} {
		deleted, err := db.DeleteStaleSessions(ctx, retention, 2)
		if err != nil || deleted != want {
			t.Fatalf("deleted %d sessions, error = %v, want %d", deleted, err, want)
		}
	}
	var sessions, users int
	if err := db.Pool().QueryRow(ctx, `SELECT (SELECT count(*) FROM user_sessions), (SELECT count(*) FROM users)`).
		Scan(&sessions, &users); err != nil || sessions != 3 || users != 1 {
		t.Fatalf("kept %d sessions and %d users, error = %v", sessions, users, err)
	}
	if _, err := db.LookupSession(ctx, active); err != nil {
		t.Fatal(err)
	}
}
