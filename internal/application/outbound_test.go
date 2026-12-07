package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/gitlab"
	"husky/internal/gitlabsync"
	"husky/internal/provider"
	"husky/internal/secrets"
	"husky/internal/server"
	"husky/internal/store"
)

const (
	adminToken = "development-admin-token-for-outbound-test"
	sha        = "0123456789012345678901234567890123456789"
)

func testStore(t *testing.T) (context.Context, *store.Store) {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("HUSKY_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	root, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(root.Close)
	schema := pgx.Identifier{fmt.Sprintf("outbound_%d", time.Now().UnixNano())}.Sanitize()
	if _, err := root.Pool().Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = root.Pool().Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`) })
	target, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := target.Query()
	query.Set("search_path", strings.Trim(schema, `"`))
	target.RawQuery = query.Encode()
	db, err := store.Open(ctx, target.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx, db
}

// HD-AC01、HD-AC02：寫入遭拒且不儲存，既有資料在使用時拒絕，兩者都不發出外部請求。
func TestDisallowedReferencesAndHostsSendNoRequests(t *testing.T) {
	ctx, db := testStore(t)
	var requests atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.NotFound(w, r)
	}))
	t.Cleanup(platform.Close)
	host := platform.Listener.Addr().String()
	t.Setenv("HD01_TOKEN", "token-value")
	t.Setenv("HD01_HOOK", "hook-value")
	t.Setenv("HUSKY_RUNNER_TOKEN_REFS", "")
	allow := func(refs, hosts string) {
		t.Setenv(secrets.AllowedRefsEnv, refs)
		t.Setenv(secrets.AllowedHostsEnv, hosts)
	}

	srv, err := server.New(db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: adminToken,
		ProjectCatalog: gitlab.New(nil, nil, nil)})
	if err != nil {
		t.Fatal(err)
	}
	client := gitlabsync.NewClient(db, nil)
	gitlabsync.RegisterRoutes(srv, db, client)
	call := func(method, path, body string, status int, code string) {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+adminToken)
		response := httptest.NewRecorder()
		srv.ServeHTTP(response, request)
		if response.Code != status || !strings.Contains(response.Body.String(), code) {
			t.Fatalf("%s %s = %d %s, want %d %s", method, path, response.Code, response.Body, status, code)
		}
	}

	workspace, err := db.CreateWorkspace(ctx, "Outbound")
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/workspaces/" + workspace.ID
	settings := func(credential, hook string) string {
		return fmt.Sprintf(`{"baseUrl":%q,"authentication":"environment","credentialRef":%q,"webhookSecretRef":%q,"expectedRevision":0}`,
			platform.URL, credential, hook)
	}
	boardBody := func(credential, hook string) string {
		return fmt.Sprintf(`{"name":"Service","gitlab":{"baseUrl":%q,"projectId":"7","credentialRef":%q,"webhookSecretRef":%q}}`,
			platform.URL, credential, hook)
	}
	for _, attempt := range []struct{ refs, hosts, credential, hook, code string }{
		{"", host, "env:HD01_TOKEN", "", "secret_ref_not_allowed"},
		{"HD01_TOKEN", host, "env:HD01_TOKEN", "env:HD01_HOOK", "secret_ref_not_allowed"},
		{"HUSKY_DATABASE_URL", host, "env:HUSKY_DATABASE_URL", "", "secret_ref_not_allowed"},
		{"HD01_TOKEN", "", "env:HD01_TOKEN", "", "gitlab_host_not_allowed"},
	} {
		allow(attempt.refs, attempt.hosts)
		call("PUT", base+"/gitlab", settings(attempt.credential, attempt.hook), 400, attempt.code)
		call("POST", base+"/boards", boardBody(attempt.credential, attempt.hook), 400, attempt.code)
	}
	var stored int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM connections`).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("rejected settings were stored: %d %v", stored, err)
	}

	// 升級前已存在的資料。
	allow("HD01_TOKEN,HD01_HOOK", host)
	call("PUT", base+"/gitlab", settings("env:HD01_TOKEN", ""), 200, "")
	legacy, err := db.CreateWorkspace(ctx, "Legacy")
	if err != nil {
		t.Fatal(err)
	}
	board, err := db.CreateBoard(ctx, legacy.ID, "Service", store.GitLabBinding{
		BaseURL: platform.URL, ProjectID: "7", CredentialRef: "env:HD01_TOKEN", WebhookSecretRef: "env:HD01_HOOK",
	}, store.SettingsPatch{})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := db.BindingByBoard(ctx, board.ID)
	if err != nil {
		t.Fatal(err)
	}
	// husky-config check 讀取工作區與看板兩種使用中連線。
	if references, err := db.ConnectionReferences(ctx); err != nil || len(references) != 2 {
		t.Fatalf("connection references = %+v, %v", references, err)
	}
	git := newGitExecutor(db, client)
	repository := binding.Board.Repository.RepositoryID

	for _, denied := range []struct {
		refs, hosts string
		want        error
		code        string
	}{
		{"", host, secrets.ErrRefNotAllowed, "secret_ref_not_allowed"},
		{"HD01_TOKEN,HD01_HOOK", "", secrets.ErrHostNotAllowed, "gitlab_host_not_allowed"},
	} {
		allow(denied.refs, denied.hosts)
		if _, err := client.GetRepository(ctx, repository); !errors.Is(err, denied.want) {
			t.Fatalf("API client: %v", err)
		}
		if _, err := git.IsAncestor(ctx, repository, sha, sha); !errors.Is(err, denied.want) {
			t.Fatalf("Git executor: %v", err)
		}
		call("GET", base+"/gitlab/projects?revision=1", "", 400, denied.code)

		if _, err := db.Pool().Exec(ctx, `UPDATE gitlab_sync_state SET next_scan_at = now(), lease_until = NULL`); err != nil {
			t.Fatal(err)
		}
		if err := gitlabsync.NewWorker(db, client, nil).RunOnce(ctx); !errors.Is(err, denied.want) {
			t.Fatalf("branch scan: %v", err)
		}
		status, err := db.GitLabSyncStatus(ctx, board.ID)
		if err != nil || !strings.Contains(status.ScanError, denied.want.Error()) {
			t.Fatalf("sync status = %+v, %v", status, err)
		}
	}

	allow("", host)
	hook := httptest.NewRequest(http.MethodPost, "/api/v1/hooks/gitlab/"+binding.Connection.ID,
		strings.NewReader(`{"object_kind":"push","ref":"refs/heads/ticket/A-1","project":{"id":7}}`))
	hook.Header.Set("X-Gitlab-Event", "Push Hook")
	hook.Header.Set("X-Gitlab-Token", "hook-value")
	response := httptest.NewRecorder()
	srv.ServeHTTP(response, hook)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("webhook with a disallowed secret reference = %d", response.Code)
	}

	allow("HD01_TOKEN", "")
	runner := gitlab.NewArtifactRunner(client)
	if _, err := runner.Authenticate(ctx, "https://"+host, "husky", "token"); !errors.Is(err, secrets.ErrHostNotAllowed) {
		t.Fatalf("CI identity: %v", err)
	}
	if _, _, err := gitlab.New(nil, nil, nil).ListProjects(ctx, provider.ProjectScope{BaseURL: platform.URL}, "", ""); !errors.Is(err, secrets.ErrHostNotAllowed) {
		t.Fatalf("project catalog: %v", err)
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("GitLab received %d requests", got)
	}
}
