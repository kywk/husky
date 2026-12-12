package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/store"
)

func TestSessionCommandArguments(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"revoke"},
		{"disable", "201c15a4-e7b8-4040-8e83-de1c31e7ad08", "extra"},
		{"delete", "201c15a4-e7b8-4040-8e83-de1c31e7ad08"},
	} {
		err := run(t.Context(), args, "", io.Discard)
		if !errors.Is(err, errUsage) {
			t.Fatalf("run(%q): expected usage error, got %v", args, err)
		}
	}
	for _, id := range []string{"ming@example.com", "201c15a4e7b840408e83de1c31e7ad08", "201c15a4/e7b8/4040/8e83/de1c31e7ad08"} {
		err := run(t.Context(), []string{"disable", id}, "", io.Discard)
		if err == nil || !strings.Contains(err.Error(), "user UUID") {
			t.Fatalf("run with noncanonical UUID %q: %v", id, err)
		}
	}
}

func TestPostgresSessionCommand(t *testing.T) {
	databaseURL := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL to test the session command with PostgreSQL")
	}
	ctx := t.Context()
	admin, err := store.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("husky_session_cli_test_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Pool().Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Pool().Exec(cleanup, "DROP SCHEMA "+quotedSchema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})

	dsn, err := url.Parse(databaseURL)
	if err != nil || dsn.Host == "" {
		t.Fatal("HUSKY_TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	db, err := store.Open(ctx, dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	identity := domain.ExternalIdentity{Issuer: "https://idp.example", Subject: "target"}
	token, session, err := db.CreateSession(ctx, identity, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	for _, action := range []string{"revoke", "disable"} {
		output.Reset()
		if err := run(ctx, []string{action, session.User.ID}, dsn.String(), &output); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), action+" "+session.User.ID) {
			t.Fatalf("command output does not identify the operation and user: %q", output.String())
		}
		if _, err := db.LookupSession(ctx, token); !errors.Is(err, provider.ErrInvalidSession) {
			t.Fatalf("session after %s: %v", action, err)
		}
		token, _, err = db.CreateSession(ctx, identity, time.Hour)
		if action == "revoke" && err != nil {
			t.Fatalf("sign-in after revoke: %v", err)
		}
		if action == "disable" && !errors.Is(err, provider.ErrUserDisabled) {
			t.Fatalf("sign-in after disable: %v", err)
		}
	}
}
