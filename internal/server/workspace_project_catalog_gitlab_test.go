package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"husky/internal/gitlab"
	"husky/internal/server"
	"husky/internal/store"
	"husky/internal/templates"
)

func TestWorkspaceProjectCatalogGitLabQA(t *testing.T) {
	lab := os.Getenv("HUSKY_TEST_GITLAB_CATALOG_QA_STATE")
	if lab == "" {
		t.Skip("set HUSKY_TEST_GITLAB_CATALOG_QA_STATE to the shared QA lab state directory")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	qa := decode[struct {
		GitLabURL string `json:"gitlab_url"`
		TokenFile string `json:"provision_token_file"`
		Namespace string `json:"project_namespace"`
		Postgres  struct {
			Host         string `json:"host"`
			Port         int    `json:"port"`
			Database     string `json:"database"`
			User         string `json:"user"`
			PasswordFile string `json:"password_file"`
		} `json:"postgres"`
	}](t, readQAFile(t, filepath.Join(lab, "qa.json")))
	base, err := url.Parse(qa.GitLabURL)
	if err != nil || base.Scheme != "http" || base.Hostname() != "127.0.0.1" || base.Port() == "" ||
		base.User != nil || base.Path != "" || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || qa.Namespace != "husky-qa" {
		t.Fatal("qa.json does not identify the shared loopback GitLab QA instance")
	}
	pg := qa.Postgres
	if pg.Host != "127.0.0.1" || pg.Port < 1 || pg.Port > 65535 || pg.Database != "husky" || pg.User != "husky" {
		t.Fatal("qa.json does not identify the shared loopback PostgreSQL QA instance")
	}
	dsn := url.URL{Scheme: "postgres", Host: net.JoinHostPort(pg.Host, strconv.Itoa(pg.Port)), Path: "/" + pg.Database,
		User: url.UserPassword(pg.User, readQAFile(t, pg.PasswordFile)), RawQuery: "sslmode=disable"}
	t.Setenv("HUSKY_TEST_DATABASE_URL", dsn.String())
	_, db := postgresStore(t)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	token := readQAFile(t, qa.TokenFile)
	t.Setenv("HUSKY_TEST_GITLAB_CATALOG_QA_TOKEN", token)
	if address, err := url.Parse(qa.GitLabURL); err == nil {
		t.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", address.Host)
	}
	qaClient := &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	gitlabCall := func(ctx context.Context, method, path string, body any, status int) string {
		t.Helper()
		var data []byte
		if body != nil {
			data = qaJSON(t, body)
		}
		req, err := http.NewRequestWithContext(ctx, method, qa.GitLabURL+"/api/v4"+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("PRIVATE-TOKEN", token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := qaClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != status {
			t.Fatalf("GitLab %s %s returned %d, want %d", method, path, resp.StatusCode, status)
		}
		response, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			t.Fatal(err)
		}
		return string(response)
	}
	if user := decode[struct{ Username string }](t, gitlabCall(ctx, "GET", "/user", nil, 200)); user.Username != qa.Namespace {
		t.Fatal("qa.json token does not belong to the QA provisioning account")
	}
	type group struct {
		ID   int    `json:"id"`
		Path string `json:"full_path"`
	}
	type project struct {
		ID   int    `json:"id"`
		Path string `json:"path_with_namespace"`
	}
	slug := fmt.Sprintf("husky-fr8-%d", time.Now().UnixNano())
	createGroup := func(name string) group {
		return decode[group](t, gitlabCall(ctx, "POST", "/groups", map[string]string{"name": name, "path": name, "visibility": "private"}, 201))
	}
	inside, outside := createGroup(slug), createGroup(slug+"-outside")
	createProject := func(name string) project {
		return decode[project](t, gitlabCall(ctx, "POST", "/projects", map[string]any{
			"name": name, "namespace_id": inside.ID, "visibility": "private", "initialize_with_readme": true,
			"default_branch": "trunk", "auto_devops_enabled": false, "shared_runners_enabled": false,
		}, 201))
	}
	moved, kept := createProject("catalog-moved"), createProject("catalog-kept")
	t.Logf("GitLab QA groups %s, %s; projects %d, %d", inside.Path, outside.Path, moved.ID, kept.ID)

	adapter := gitlab.New(&http.Client{Transport: qaCatalogPageTransport{}}, nil, nil)
	srv := newServer(t, db, server.Options{Identity: memberIdentity{}, DevelopmentAdminEnabled: true,
		DevelopmentAdminToken: adminToken, ProjectCatalog: adapter})
	templates.RegisterRoutes(srv, db)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.ServeHTTP(w, r.WithContext(ctx))
	})
	workspace := decode[store.Workspace](t, request(t, handler, "POST", "/api/v1/workspaces", adminToken, `{"name":"GitLab QA"}`, 201))
	path := "/api/v1/workspaces/" + workspace.ID
	list, boards := path+"/gitlab/projects", path+"/boards"
	configure := func(revision int) {
		body := qaJSON(t, map[string]any{"baseUrl": qa.GitLabURL, "groupIdentifier": inside.Path, "authentication": "environment",
			"credentialRef": "env:HUSKY_TEST_GITLAB_CATALOG_QA_TOKEN", "expectedRevision": revision})
		request(t, handler, "PUT", path+"/gitlab", adminToken, string(body), 200)
	}
	selection := func(id, revision int) string {
		return fmt.Sprintf(`{"name":"FR8 GitLab QA","workspaceGitLab":{"projectId":%q,"revision":%d}}`, strconv.Itoa(id), revision)
	}
	configure(0)
	request(t, handler, "GET", list+"?revision=1", "", "", 401)
	request(t, handler, "GET", list+"?revision=1", "member-a", "", 403)
	request(t, handler, "POST", boards, "member-a", selection(moved.ID, 1), 403)
	type page struct {
		Items []struct {
			ID, Path, DefaultBranch, BoardID string
			Registered                       bool
		} `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	readPage := func(query string) page {
		t.Helper()
		return decode[page](t, request(t, handler, "GET", list+query, adminToken, "", 200))
	}
	first := readPage("?revision=1&search=catalog")
	if len(first.Items) != 1 || first.Items[0].ID != strconv.Itoa(moved.ID) || first.Items[0].Path != moved.Path || first.NextCursor != "2" {
		t.Fatalf("unexpected first page: %+v", first)
	}
	second := readPage("?revision=1&search=catalog&cursor=" + first.NextCursor)
	if len(second.Items) != 1 || second.Items[0].ID != strconv.Itoa(kept.ID) || second.Items[0].Path != kept.Path || second.NextCursor != "" {
		t.Fatalf("unexpected second page: %+v", second)
	}
	if empty := readPage("?revision=1&search=not-present"); empty.Items == nil || len(empty.Items) != 0 || empty.NextCursor != "" {
		t.Fatalf("unexpected empty search: %+v", empty)
	}

	projectPath := fmt.Sprintf("/projects/%d", moved.ID)
	transferCtx, cancelTransfer := context.WithTimeout(ctx, 90*time.Second)
	defer cancelTransfer()
	gitlabCall(transferCtx, "PUT", projectPath+"/transfer?namespace="+strconv.Itoa(outside.ID), nil, 200)
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	for {
		current := decode[project](t, gitlabCall(transferCtx, "GET", projectPath, nil, 200))
		if strings.HasPrefix(current.Path, outside.Path+"/") {
			break
		}
		select {
		case <-transferCtx.Done():
			t.Fatal("GitLab did not finish transferring the QA project")
		case <-ticker.C:
		}
	}
	cancelTransfer()
	if body := request(t, handler, "POST", boards, adminToken, selection(moved.ID, 1), 400); !strings.Contains(body, "已不在設定的群組範圍內") {
		t.Fatalf("unexpected error for moved project: %s", body)
	}
	configure(1)
	if body := request(t, handler, "POST", boards, adminToken, selection(kept.ID, 1), 409); !strings.Contains(body, "workspace_gitlab_changed") {
		t.Fatalf("unexpected error for stale selection: %s", body)
	}
	if current := decode[[]store.Board](t, request(t, handler, "GET", boards, adminToken, "", 200)); len(current) != 0 {
		t.Fatalf("rejected selections created boards: %+v", current)
	}
	board := decode[store.Board](t, request(t, handler, "POST", boards, adminToken, selection(kept.ID, 2), 201))
	if board.Repository.ProjectID != strconv.Itoa(kept.ID) || board.Repository.Path != kept.Path {
		t.Fatalf("wrong repository in created board: %+v", board.Repository)
	}
	selected := readPage("?revision=2&search=catalog-kept")
	if len(selected.Items) != 1 || !selected.Items[0].Registered || selected.Items[0].BoardID != board.ID || selected.Items[0].DefaultBranch != "trunk" {
		t.Fatalf("unexpected registered project page: %+v", selected)
	}
	if body := request(t, handler, "POST", boards, adminToken, selection(kept.ID, 2), 409); !strings.Contains(body, "repository_already_registered") {
		t.Fatalf("unexpected error for duplicate selection: %s", body)
	}
}

func readQAFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(content))
}

func qaJSON(t *testing.T, body any) []byte {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

type qaCatalogPageTransport struct{}

func (qaCatalogPageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasPrefix(req.URL.Path, "/api/v4/groups/") && strings.HasSuffix(req.URL.Path, "/projects") {
		// Ask GitLab itself for two pages without provisioning 101 projects.
		req = req.Clone(req.Context())
		query := req.URL.Query()
		query.Set("per_page", "1")
		req.URL.RawQuery = query.Encode()
	}
	return http.DefaultTransport.RoundTrip(req)
}
