package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"husky/internal/server"
	"husky/internal/store"
)

type fixture struct {
	t    *testing.T
	srv  *server.Server
	db   *store.Store
	w, b string
}

func setup(t *testing.T) fixture {
	t.Helper()
	t.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", "gitlab.example.com")
	t.Setenv("HUSKY_ALLOWED_SECRET_REFS", "PL_TEST")
	raw := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires PostgreSQL")
	}
	ctx := context.Background()
	root, err := store.Open(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("pl_%d", time.Now().UnixNano())
	if _, err = root.Pool().Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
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
	if err = db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	w, err := db.CreateWorkspace(ctx, "PL")
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.CreateBoard(ctx, w.ID, "CMS", store.GitLabBinding{BaseURL: "https://gitlab.example.com", ProjectID: "123", CredentialRef: "env:PL_TEST", ProjectPath: "team/cms"}, store.SettingsPatch{})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: "plugin-test-only"})
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(srv, db)
	t.Setenv("HUSKY_PLUGINS_CATALOG", "true")
	t.Setenv("HUSKY_PLUGINS_PLATFORM_SUBJECTS", "development-admin")
	return fixture{t, srv, db, "/api/v1/workspaces/" + w.ID + "/plugins/", "/api/v1/boards/" + b.ID + "/plugins/"}
}
func (f fixture) call(method, path string, in object, status int) object {
	f.t.Helper()
	data, _ := json.Marshal(in)
	r := httptest.NewRequest(method, path, strings.NewReader(string(data)))
	r.Header.Set("Authorization", "Bearer plugin-test-only")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", fmt.Sprint(time.Now().UnixNano()))
	w := httptest.NewRecorder()
	f.srv.ServeHTTP(w, r)
	if w.Code != status {
		f.t.Fatalf("%s %s got %d: %s", method, path, w.Code, w.Body.String())
	}
	var out object
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		f.t.Fatal(err)
	}
	return out
}
func TestPermissions(t *testing.T) {
	f := setup(t)
	t.Setenv("HUSKY_PLUGINS_PLATFORM_SUBJECTS", "")
	if f.call("GET", f.w+"capabilities", nil, 200)["read"] != false {
		t.Fatal("implicit grant")
	}
	f.call("GET", f.w+"grants", nil, 403)
	t.Setenv("HUSKY_PLUGINS_PLATFORM_SUBJECTS", "development-admin")
	f.call("PUT", f.w+"grants", object{"role": "operator", "subject": "development-admin", "boardId": strings.Split(f.b, "/")[4]}, 200)
	t.Setenv("HUSKY_PLUGINS_PLATFORM_SUBJECTS", "")
	if f.call("GET", f.b+"capabilities", nil, 200)["edit"] != true {
		t.Fatal("missing grant")
	}
	f.call("GET", f.w+"grants", nil, 403)
}
