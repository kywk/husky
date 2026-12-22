package server_test

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"husky/internal/gitlab"
	"husky/internal/gitlabsync"
	"husky/internal/server"
	"husky/internal/store"
	"husky/internal/templates"
)

func TestWorkspaceGitLabDiscoveryAndBoardPostgres(t *testing.T) {
	ctx, db := postgresStore(t)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32)))
	const originalToken = "glpat-workspace-test"
	const rotatedToken = "glpat-rotated-test"
	t.Setenv("HUSKY_TEST_WORKSPACE_GITLAB_TOKEN", "environment-token")
	var expected atomic.Value
	expected.Store(originalToken)
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != expected.Load().(string) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.EscapedPath() {
		case "/gitlab/api/v4/groups/company%2Fplatform/projects":
			query := r.URL.Query()
			if query.Get("include_subgroups") != "true" || query.Get("with_shared") != "false" || query.Get("per_page") != "100" {
				t.Errorf("unexpected group query %s", r.URL)
			}
			if r.Header.Get("PRIVATE-TOKEN") == "" {
				io.WriteString(w, `[]`)
				return
			}
			if query.Get("page") == "1" {
				w.Header().Set("X-Next-Page", "2")
				io.WriteString(w, `[{"id":17,"path_with_namespace":"company/platform/apps/payments","name":"Payments","default_branch":"trunk","visibility":"private"}]`)
			} else {
				io.WriteString(w, `[]`)
			}
		case "/gitlab/api/v4/groups/company%2Fplatform":
			if r.URL.Query().Get("with_projects") != "false" {
				t.Errorf("unexpected group detail query %s", r.URL)
			}
			io.WriteString(w, `{"id":21,"full_path":"company/platform"}`)
		case "/gitlab/api/v4/projects/17":
			io.WriteString(w, `{"id":17,"path_with_namespace":"company/platform/apps/payments","default_branch":"trunk","visibility":"private"}`)
		case "/gitlab/api/v4/projects/18":
			io.WriteString(w, `{"id":18,"path_with_namespace":"company/platform-other/payments","default_branch":"main"}`)
		default:
			t.Errorf("unexpected GitLab URL %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(platform.Close)
	t.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", platform.Listener.Addr().String())
	srv := newServer(t, db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: adminToken,
		Identity: memberIdentity{}, ProjectCatalog: gitlab.New(platform.Client(), nil, nil)})
	templates.RegisterRoutes(srv, db)
	workspace := decode[store.Workspace](t, request(t, srv, "POST", "/api/v1/workspaces", adminToken, `{"name":"Platform"}`, 201))
	path := "/api/v1/workspaces/" + workspace.ID
	request(t, srv, "GET", path+"/gitlab", "member-a", "", 403)
	request(t, srv, "GET", path+"/gitlab/projects?revision=1", "", "", 401)
	configBody := func(revision int, token string) string {
		return fmt.Sprintf(`{"baseUrl":%q,"groupIdentifier":"company/platform","includeSubgroups":true,"authentication":"token","accessToken":%q,"expectedRevision":%d}`, platform.URL+"/gitlab/", token, revision)
	}
	config := request(t, srv, "PUT", path+"/gitlab", adminToken, configBody(0, originalToken), 200)
	if strings.Contains(config, originalToken) || strings.Contains(config, "accessToken") {
		t.Fatal("configuration response disclosed the access token")
	}
	before, err := db.WorkspaceGitLab(ctx, workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	denied := request(t, srv, "PUT", path+"/gitlab", "member-a", configBody(1, rotatedToken), 403)
	after, err := db.WorkspaceGitLab(ctx, workspace.ID)
	if err != nil || !reflect.DeepEqual(before, after) || strings.Contains(denied, rotatedToken) || strings.Contains(denied, originalToken) {
		t.Fatal("unauthorized save changed settings or disclosed a token")
	}
	page := request(t, srv, "GET", path+"/gitlab/projects?revision=1", adminToken, "", 200)
	if !strings.Contains(page, `"id":"17"`) || !strings.Contains(page, `"nextCursor":"2"`) {
		t.Fatalf("unexpected discovery page %s", page)
	}
	request(t, srv, "GET", path+"/gitlab/projects?revision=1&cursor=2", adminToken, "", 200)
	create := func(id string, revision int) string {
		return fmt.Sprintf(`{"name":"Payments","workspaceGitLab":{"projectId":%q,"revision":%d}}`, id, revision)
	}
	request(t, srv, "POST", path+"/boards", adminToken, create("18", 1), 400)
	board := decode[store.Board](t, request(t, srv, "POST", path+"/boards", adminToken, create("17", 1), 201))
	if board.Repository.ProjectID != "17" || board.Repository.Path != "company/platform/apps/payments" {
		t.Fatalf("board was bound to the wrong project: %+v", board)
	}
	binding, err := db.BindingByBoard(ctx, board.ID)
	if err != nil || binding.Settings.BaseBranch != "trunk" || !binding.Connection.WorkspaceManaged {
		t.Fatalf("unexpected board binding: %+v, %v", binding, err)
	}
	var ciphertext []byte
	if err := db.Pool().QueryRow(ctx, `SELECT access_token_ciphertext FROM connections WHERE id = $1`, binding.Connection.ID).
		Scan(&ciphertext); err != nil || len(ciphertext) == 0 || bytes.Contains(ciphertext, []byte(originalToken)) {
		t.Fatal("the access token was not stored as ciphertext")
	}
	request(t, srv, "POST", path+"/boards", adminToken, create("17", 1), 409)
	page = request(t, srv, "GET", path+"/gitlab/projects?revision=1", adminToken, "", 200)
	if !strings.Contains(page, `"registered":true`) || !strings.Contains(page, board.ID) {
		t.Fatalf("existing board missing from project list: %s", page)
	}
	request(t, srv, "PUT", path+"/gitlab", adminToken, configBody(1, ""), 200)
	request(t, srv, "GET", path+"/gitlab/projects?revision=2", adminToken, "", 200)
	request(t, srv, "PUT", path+"/gitlab", adminToken, configBody(2, rotatedToken), 200)
	request(t, srv, "POST", path+"/boards", adminToken, create("17", 2), 409)
	if access, err := db.ResolveGitLabAccess(ctx, binding.Connection); err != nil || access.Token != rotatedToken {
		t.Fatalf("existing board could not resolve rotated credential: %v", err)
	}
	expected.Store(rotatedToken)
	request(t, srv, "GET", path+"/gitlab/projects?revision=3", adminToken, "", 200)
	other := decode[store.Workspace](t, request(t, srv, "POST", "/api/v1/workspaces", adminToken, `{"name":"Other"}`, 201))
	otherPath := "/api/v1/workspaces/" + other.ID
	request(t, srv, "GET", otherPath+"/gitlab/projects?revision=3", adminToken, "", 404)
	environmentConfig := fmt.Sprintf(`{"baseUrl":%q,"groupIdentifier":"company/platform","includeSubgroups":true,"authentication":"environment","credentialRef":"env:HUSKY_TEST_WORKSPACE_GITLAB_TOKEN"}`, platform.URL+"/gitlab")
	request(t, srv, "PUT", otherPath+"/gitlab", adminToken, environmentConfig, 200)
	expected.Store("environment-token")
	page = request(t, srv, "GET", otherPath+"/gitlab/projects?revision=1", adminToken, "", 200)
	if !strings.Contains(page, `"registered":true`) || strings.Contains(page, board.ID) {
		t.Fatalf("other workspace got a link to the board: %s", page)
	}
	anonymousConfig := fmt.Sprintf(`{"baseUrl":%q,"groupIdentifier":"company/platform","includeSubgroups":true,"authentication":"none","expectedRevision":1}`, platform.URL+"/gitlab")
	request(t, srv, "PUT", otherPath+"/gitlab", adminToken, anonymousConfig, 200)
	expected.Store("")
	request(t, srv, "GET", otherPath+"/gitlab/projects?revision=2", adminToken, "", 200)

	// 每次儲存連線各記一筆，內容不含權杖或參照解析後的值。
	var events int
	var recorded string
	if err := db.Pool().QueryRow(ctx, `SELECT count(*), string_agg(actor_id || ' ' || detail::text, ' ')
		FROM governance_events WHERE action = 'gitlab.connection_saved' AND board_id IS NULL`).Scan(&events, &recorded); err != nil {
		t.Fatal(err)
	}
	if events != 5 || !strings.Contains(recorded, "development-admin") || !strings.Contains(recorded, "env:HUSKY_TEST_WORKSPACE_GITLAB_TOKEN") {
		t.Fatalf("connection events = %d %s", events, recorded)
	}
	for _, secret := range []string{originalToken, rotatedToken, "environment-token"} {
		if strings.Contains(recorded, secret) {
			t.Fatal("a governance event disclosed a credential")
		}
	}
}

func TestWorkspaceGitLabTLSVerificationPostgres(t *testing.T) {
	ctx, db := postgresStore(t)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUSKY_TEST_TLS_GITLAB_TOKEN", "tls-fixture-token")
	platform := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "tls-fixture-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v4/groups/team/projects":
			io.WriteString(w, `[{"id":17,"path_with_namespace":"team/library","name":"Library","default_branch":"main"}]`)
		case "/api/v4/groups/team":
			io.WriteString(w, `{"full_path":"team"}`)
		case "/api/v4/projects/17":
			io.WriteString(w, `{"id":17,"path_with_namespace":"team/library","default_branch":"main"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	platform.Config.ErrorLog = log.New(io.Discard, "", 0)
	platform.StartTLS()
	t.Cleanup(platform.Close)
	t.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", platform.Listener.Addr().String())

	srv := newServer(t, db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: adminToken,
		Identity: memberIdentity{}, ProjectCatalog: gitlab.New(nil, nil, nil)})
	templates.RegisterRoutes(srv, db)
	workspacePath := func(name string) string {
		t.Helper()
		workspace, err := db.CreateWorkspace(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return "/api/v1/workspaces/" + workspace.ID
	}
	httpsConfig := func(baseURL string, revision int, tlsField string) string {
		return fmt.Sprintf(`{"baseUrl":%q,"groupIdentifier":"team","authentication":"environment",
			"credentialRef":"env:HUSKY_TEST_TLS_GITLAB_TOKEN","expectedRevision":%d%s}`, baseURL, revision, tlsField)
	}
	checkConfig := func(path, baseURL string, revision int, tlsField string, want bool) {
		t.Helper()
		request(t, srv, "PUT", path+"/gitlab", adminToken, httpsConfig(baseURL, revision, tlsField), 200)
		if got := request(t, srv, "GET", path+"/gitlab", adminToken, "", 200); !strings.Contains(got, fmt.Sprintf(`"skipTlsVerify":%t`, want)) {
			t.Fatalf("unexpected TLS setting: %s", got)
		}
	}
	projectList := func(path string, revision, status int) string {
		t.Helper()
		return request(t, srv, "GET", fmt.Sprintf("%s/gitlab/projects?revision=%d", path, revision), adminToken, "", status)
	}

	strict := workspacePath("Verify TLS")
	optedIn := workspacePath("Skip TLS verification")
	checkConfig(strict, platform.URL, 0, "", false)
	checkConfig(optedIn, platform.URL, 0, `,"skipTlsVerify":true`, true)
	projectList(optedIn, 1, 200)
	if got := projectList(strict, 1, 502); !strings.Contains(got, "TLS 憑證驗證失敗") {
		t.Fatalf("expected a TLS verification error for the other workspace: %s", got)
	}

	board := decode[store.Board](t, request(t, srv, "POST", optedIn+"/boards", adminToken,
		`{"name":"Library","workspaceGitLab":{"projectId":"17","revision":1}}`, 201))
	worker := gitlabsync.NewClient(db, nil)
	checkConfig(optedIn, platform.URL, 1, "", true)
	projectList(optedIn, 2, 200)
	checkConfig(optedIn, platform.URL+"/different", 2, "", false)
	if _, err := worker.GetRepository(ctx, board.Repository.RepositoryID); err != nil {
		t.Fatalf("the linked board did not retain its connection policy: %v", err)
	}

	checkConfig(optedIn, platform.URL, 3, `,"skipTlsVerify":false`, false)
	projectList(optedIn, 4, 502)
	var certError *tls.CertificateVerificationError
	if _, err := worker.GetRepository(ctx, board.Repository.RepositoryID); !errors.As(err, &certError) {
		t.Fatalf("the linked board should verify TLS after opt-out: %v", err)
	}
	httpURL := strings.Replace(platform.URL, "https://", "http://", 1)
	request(t, srv, "PUT", optedIn+"/gitlab", adminToken, httpsConfig(httpURL, 4, `,"skipTlsVerify":true`), 400)
}
