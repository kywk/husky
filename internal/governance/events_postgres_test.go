package governance_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/governance"
	"husky/internal/secrets"
	"husky/internal/store"
)

func TestPostgresEventVisibilityAndCursor(t *testing.T) {
	ctx := t.Context()
	t.Setenv(secrets.AllowedHostsEnv, "git.example")
	t.Setenv(secrets.AllowedRefsEnv, "RF_TEST_REF")
	t.Setenv(secrets.RunnerRefsEnv, "")
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, err := store.Open(ctx, dsn)
	check(err)
	defer root.Close()
	schema := fmt.Sprintf("rf_events_%d", time.Now().UnixNano())
	_, err = root.Pool().Exec(ctx, "CREATE SCHEMA "+schema)
	check(err)
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := root.Pool().Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	target, err := url.Parse(dsn)
	check(err)
	q := target.Query()
	q.Set("search_path", schema)
	target.RawQuery = q.Encode()
	db, err := store.Open(ctx, target.String())
	check(err)
	defer db.Close()
	check(db.Migrate(ctx))
	ws, err := db.CreateWorkspace(ctx, "Commerce")
	check(err)
	board, err := db.CreateBoard(ctx, ws.ID, "Orders", store.GitLabBinding{BaseURL: "https://git.example", ProjectID: "7", CredentialRef: "env:RF_TEST_REF"}, store.SettingsPatch{})
	check(err)
	other, err := db.CreateWorkspace(ctx, "Other")
	check(err)
	check(pgx.BeginFunc(ctx, db.Pool(), func(tx pgx.Tx) error {
		for _, event := range []governance.Event{
			{WorkspaceID: ws.ID, Action: governance.WorkspaceSettingsUpdated},
			{BoardID: board.ID, Action: governance.PolicyUpdated},
			{WorkspaceID: ws.ID, Action: governance.GitLabConnectionSaved},
			{WorkspaceID: other.ID, Action: governance.WorkspaceSettingsUpdated},
		} {
			event.ActorID = "tester"
			if err := governance.Record(ctx, tx, event); err != nil {
				return err
			}
		}
		return nil
	}))
	query := governance.Query{WorkspaceID: ws.ID, BoardID: board.ID, Limit: 1}
	page := func() governance.Entry {
		t.Helper()
		got, err := governance.List(ctx, db.Pool(), query)
		check(err)
		if len(got) != 1 || got[0].Detail == nil || got[0].At.Location() != time.UTC {
			t.Fatalf("entries %+v", got)
		}
		return got[0]
	}
	first := page()
	if first.Action != governance.PolicyUpdated || first.WorkspaceWide {
		t.Fatal(first)
	}
	query.After = &governance.Position{At: first.At, ID: first.ID}
	if next := page(); next.Action != governance.WorkspaceSettingsUpdated || !next.WorkspaceWide {
		t.Fatal(next)
	}
	query.After = nil
	query.IncludeConnections = true
	if visible := page(); visible.Action != governance.GitLabConnectionSaved {
		t.Fatal(visible)
	}
	holds, err := governance.ActiveRollbackHolds(ctx, db.Pool(), board.ID)
	check(err)
	if len(holds) != 0 {
		t.Fatal(holds)
	}
}
