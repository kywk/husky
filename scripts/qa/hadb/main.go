// Command hadb prepares and inspects the disposable schema used by
// scripts/qa/ha.py. It never prints connection strings or secrets.
//
//	hadb create <schema>        create an empty schema and migrate it
//	hadb create-empty <schema>  create an empty schema for a binary to migrate
//	hadb drop <schema>          drop the schema
//	hadb seed <schema>          add a workspace and GitLab board, print JSON
//	hadb count <schema> <table> print the row count of an allowed table
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/store"
)

var schemaName = regexp.MustCompile(`^ha_[a-z0-9_]{1,40}$`)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "hadb:", err)
		os.Exit(1)
	}
}

func scoped(raw, schema string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return "", errors.New("HUSKY_TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func run(args []string) error {
	if len(args) < 2 || !schemaName.MatchString(args[1]) {
		return errors.New("usage: hadb create|create-empty|drop|seed|count ha_<name> [table]")
	}
	raw := os.Getenv("HUSKY_TEST_DATABASE_URL")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	schema := pgx.Identifier{args[1]}.Sanitize()
	root, err := store.Open(ctx, raw)
	if err != nil {
		return err
	}
	defer root.Close()
	dsn, err := scoped(raw, args[1])
	if err != nil {
		return err
	}
	switch args[0] {
	case "create-empty":
		_, err := root.Pool().Exec(ctx, "CREATE SCHEMA "+schema)
		return err
	case "create":
		if _, err := root.Pool().Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
			return err
		}
		db, err := store.Open(ctx, dsn)
		if err != nil {
			return err
		}
		defer db.Close()
		return db.Migrate(ctx)
	case "drop":
		_, err := root.Pool().Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		return err
	case "seed":
		db, err := store.Open(ctx, dsn)
		if err != nil {
			return err
		}
		defer db.Close()
		w, err := db.CreateWorkspace(ctx, "HA workspace")
		if err != nil {
			return err
		}
		b, err := db.CreateBoard(ctx, w.ID, "HA board", store.GitLabBinding{BaseURL: "https://gitlab.example", ProjectID: "1", CredentialRef: "env:HUSKY_HA_GITLAB_TOKEN", WebhookSecretRef: "env:HUSKY_HA_WEBHOOK_SECRET"}, store.SettingsPatch{})
		if err != nil {
			return err
		}
		binding, err := db.BindingByBoard(ctx, b.ID)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]string{"workspace": w.ID, "board": b.ID, "connection": binding.Connection.ID, "project": "1"})
	case "count":
		allowed := []string{"gitlab_event_inbox", "plugin_events", "plugin_jobs", "browser_sessions", "deployment_artifacts"}
		if len(args) != 3 || !slices.Contains(allowed, args[2]) {
			return errors.New("count needs an allowed table")
		}
		db, err := store.Open(ctx, dsn)
		if err != nil {
			return err
		}
		defer db.Close()
		var n int
		if err := db.Pool().QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{args[2]}.Sanitize()).Scan(&n); err != nil {
			return err
		}
		fmt.Println(n)
		return nil
	}
	return errors.New("unknown command")
}
