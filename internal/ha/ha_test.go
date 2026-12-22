package ha

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"husky/internal/store"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestFromEnv(t *testing.T) {
	c, err := FromEnv(env(nil))
	if err != nil || c.Enabled || !c.MigrationOwner || c.DrainDelay != 0 {
		t.Fatalf("default changed single-node behaviour: %+v %v", c, err)
	}
	c, err = FromEnv(env(map[string]string{"HUSKY_HA_ENABLED": "true", "HUSKY_REPLICA_ID": "api-a"}))
	if err != nil || !c.Enabled || c.MigrationOwner || c.DrainDelay != 5*time.Second || c.Replica != "api-a" {
		t.Fatalf("HA defaults: %+v %v", c, err)
	}
	for _, bad := range []map[string]string{
		{"HUSKY_HA_ENABLED": "yes please"},
		{"HUSKY_HA_ENABLED": "true", "HUSKY_HA_MIGRATION_OWNER": "maybe"},
		{"HUSKY_HA_ENABLED": "true", "HUSKY_HA_DRAIN_DELAY": "1h"},
	} {
		if _, err := FromEnv(env(bad)); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}

func scratch(t *testing.T) *store.Store {
	t.Helper()
	raw := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := context.Background()
	root, err := store.Open(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("ha_ready_%d", time.Now().UnixNano())
	if _, err := root.Pool().Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Pool().Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); root.Close() })
	u, _ := url.Parse(raw)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := store.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

// HA-AC09/10: a non-owner replica never migrates and stays unready until the
// owner has applied the schema; draining turns readiness off immediately.
func TestReadinessFollowsSchemaOwnerAndDrain(t *testing.T) {
	db := scratch(t)
	ctx := context.Background()
	follower := Config{Enabled: true, Replica: "b"}
	if err := follower.PrepareSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	r := &Readiness{Role: "api", Config: follower, DB: db}
	code := func() (int, string) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
		return w.Code, w.Body.String()
	}
	if c, body := code(); c != http.StatusServiceUnavailable || !strings.Contains(body, "schema_pending") {
		t.Fatalf("follower before owner: %d %s", c, body)
	}
	if err := (Config{Enabled: true, MigrationOwner: true}).PrepareSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	if c, body := code(); c != http.StatusOK || !strings.Contains(body, `"replica":"b"`) {
		t.Fatalf("after owner: %d %s", c, body)
	}
	stopped := r.Stop(canceled())
	<-stopped.Done()
	if c, body := code(); c != http.StatusServiceUnavailable || !strings.Contains(body, "draining") {
		t.Fatalf("draining: %d %s", c, body)
	}
}

func canceled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}
