package gitlabsync

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"husky/internal/hatest"
	"husky/internal/server"
	"husky/internal/store"
)

// HA-AC01: A commits the inbox row and loses the connection before replying.
// GitLab resends to B, which answers 204 without a second row. A replica whose
// database is gone answers 503 and the resend through a healthy one succeeds.
func TestHAWebhookResendAcrossReplicas(t *testing.T) {
	ctx, db := syncDatabase(t)
	binding := addBoard(t, ctx, db, "1", store.SettingsPatch{})
	replica := func(db *store.Store) (*hatest.Faults, *httptest.Server) {
		srv, err := server.New(db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: "sync-test-admin"})
		if err != nil {
			t.Fatal(err)
		}
		RegisterRoutes(srv, db, NewClient(db, nil))
		faults := hatest.NewFaults()
		ts := httptest.NewServer(faults.Wrap(srv))
		t.Cleanup(ts.Close)
		return faults, ts
	}
	other, err := store.Open(ctx, dsnOf(t, db))
	if err != nil {
		t.Fatal(err)
	}
	faultsA, a := replica(db)
	_, b := replica(other)
	connection := binding.Connection.ID
	send := func(ts *httptest.Server, delivery, body string) (int, error) {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/hooks/gitlab/"+connection, strings.NewReader(body))
		req.Header.Set("X-Gitlab-Event", "Push Hook")
		req.Header.Set("X-Gitlab-Token", "sync-hook-secret")
		req.Header.Set("Idempotency-Key", delivery)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, err
		}
		res.Body.Close()
		return res.StatusCode, nil
	}
	push := fmt.Sprintf(`{"object_kind":"push","project_id":1,"ref":"refs/heads/ticket/PAY-1-api","after":%q}`, strings.Repeat("a", 40))
	faultsA.Inject(connection, hatest.DropAfter, 1)
	if _, err := send(a, "delivery-1", push); err == nil {
		t.Fatal("expected the connection to drop after commit")
	}
	if code, err := send(b, "delivery-1", push); err != nil || code != http.StatusNoContent {
		t.Fatalf("resend through B: %d %v", code, err)
	}
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM gitlab_event_inbox`)

	other.Close()
	if code, _ := send(b, "delivery-2", push); code != http.StatusServiceUnavailable {
		t.Fatalf("unwritable replica answered %d", code)
	}
	if code, err := send(a, "delivery-2", push); err != nil || code != http.StatusNoContent {
		t.Fatalf("retry through A: %d %v", code, err)
	}
	if code, _ := send(a, "delivery-3", strings.Repeat(" ", 2<<20+1)); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized webhook answered %d", code)
	}
	checkCount(t, ctx, db, 2, `SELECT count(*) FROM gitlab_event_inbox`)
}

func dsnOf(t *testing.T, db *store.Store) string {
	t.Helper()
	cfg := db.Pool().Config().ConnConfig
	return cfg.ConnString()
}
