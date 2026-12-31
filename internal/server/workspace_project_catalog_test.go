package server_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"husky/internal/gitlab"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

const (
	catalogURL   = "https://gitlab.example.test/gitlab"
	catalogGroup = "company/platform"
	catalogToken = "catalog-test-token"
)

func TestWorkspaceProjectCatalogContract(t *testing.T) {
	for _, backend := range []string{"gitlab_adapter", "substitute"} {
		t.Run(backend, func(t *testing.T) {
			ctx, db := postgresStore(t)
			if err := db.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HUSKY_TEST_CATALOG_TOKEN", catalogToken)
			fixture := &catalogFixture{t: t}
			var catalog server.WorkspaceProjectCatalog = fixture
			if backend == "gitlab_adapter" {
				catalog = gitlab.New(&http.Client{Transport: fixture}, nil, nil)
			}
			srv := newServer(t, db, server.Options{
				DevelopmentAdminEnabled: true, DevelopmentAdminToken: adminToken,
				Identity: memberIdentity{}, ProjectCatalog: catalog,
			})
			workspace, err := db.CreateWorkspace(ctx, "Catalog contract")
			if err != nil {
				t.Fatal(err)
			}
			path := "/api/v1/workspaces/" + workspace.ID
			list := path + "/gitlab/projects"
			boards := path + "/boards"
			configure := func(revision int) {
				t.Helper()
				body := fmt.Sprintf(`{"baseUrl":%q,"groupIdentifier":%q,"includeSubgroups":true,"authentication":"environment","credentialRef":"env:HUSKY_TEST_CATALOG_TOKEN","expectedRevision":%d}`, catalogURL, catalogGroup, revision)
				request(t, srv, "PUT", path+"/gitlab", adminToken, body, 200)
			}
			selection := func(revision int) string {
				return fmt.Sprintf(`{"name":"Payments","workspaceGitLab":{"projectId":"17","revision":%d}}`, revision)
			}
			expect := func(method, path, token, body string, status int, want string) {
				t.Helper()
				if got := strings.TrimSpace(request(t, srv, method, path, token, body, status)); got != want {
					t.Fatalf("%s %s returned %s, want %s", method, path, got, want)
				}
			}
			configure(0)
			expect("GET", list+"?revision=1", "", "", 401, `{"code":"unauthenticated"}`)
			expect("GET", list+"?revision=1", "member-a", "", 403, `{"code":"forbidden"}`)
			expect("POST", boards, "member-a", selection(1), 403, `{"code":"forbidden"}`)
			if fixture.calls != 0 {
				t.Fatal("unauthorized requests reached the project catalog")
			}

			const firstPage = `{"items":[{"id":"17","name":"Payments API","path":"company/platform/apps/payments","defaultBranch":"trunk","visibility":"private","archived":false,"registered":false}],"nextCursor":"2"}`
			const secondPage = `{"items":[{"id":"18","name":"Payments Web","path":"company/platform/payments-web","defaultBranch":"main","visibility":"private","archived":false,"registered":false}]}`
			search := list + "?revision=1&search=%20Payments%20"
			expect("GET", search, adminToken, "", 200, firstPage)
			expect("GET", search+"&cursor=2", adminToken, "", 200, secondPage)
			expect("GET", list+"?revision=1&search=absent", adminToken, "", 200, `{"items":[]}`)
			expect("GET", search+"&cursor=invalid", adminToken, "", 400, `{"code":"invalid_request","message":"GitLab 專案分頁參數無效","reason":"gitlab_cursor_invalid"}`)

			for _, failure := range []catalogFailure{
				{401, provider.ErrProjectAccessDenied, 502, "GitLab 拒絕存取，請確認權杖是否有效並具備 API 讀取權限。", "gitlab_access_denied"},
				{403, provider.ErrProjectAccessDenied, 502, "GitLab 拒絕存取，請確認權杖是否有效並具備 API 讀取權限。", "gitlab_access_denied"},
				{404, provider.ErrProjectNotFound, 502, "GitLab 找不到群組或專案，請確認路徑及權杖的可見範圍。", "gitlab_not_found"},
				{429, provider.ErrProjectRateLimited, 503, "GitLab 暫時限制查詢頻率，請稍後重試。", "gitlab_rate_limited"},
				{500, errors.New("upstream failure"), 502, "無法讀取 GitLab，請確認實例網址與連線狀態後重試。", "gitlab_unavailable"},
			} {
				fixture.failure = failure
				body := fmt.Sprintf(`{"code":"gitlab_projects_unavailable","message":%q,"reason":%q}`, failure.message, failure.reason)
				expect("GET", search, adminToken, "", failure.status, body)
				expect("POST", boards, adminToken, selection(1), failure.status, body)
			}
			fixture.failure = catalogFailure{}
			fixture.moved = true
			expect("POST", boards, adminToken, selection(1), 400, `{"code":"invalid_request","message":"此 GitLab 專案已不在設定的群組範圍內","reason":"gitlab_project_outside_group"}`)
			expect("GET", boards, adminToken, "", 200, `[]`)

			fixture.moved = false
			configure(1)
			calls := fixture.calls
			const stale = `{"code":"workspace_gitlab_changed","message":"工作區 GitLab 設定已更新，請重新載入後再試。"}`
			expect("GET", search, adminToken, "", 409, stale)
			expect("POST", boards, adminToken, selection(1), 409, stale)
			if fixture.calls != calls {
				t.Fatal("stale requests reached the project catalog")
			}
			expect("GET", boards, adminToken, "", 200, `[]`)
			board := decode[store.Board](t, request(t, srv, "POST", boards, adminToken, selection(2), 201))
			if board.Repository.ProjectID != "17" || board.Repository.Path != "company/platform/apps/payments" {
				t.Fatalf("wrong repository in created board: %+v", board.Repository)
			}
			expect("POST", boards, adminToken, selection(2), 409, `{"code":"repository_already_registered"}`)
		})
	}
}

type catalogFailure struct {
	upstreamStatus int
	err            error
	status         int
	message        string
	reason         string
}

type catalogFixture struct {
	t       *testing.T
	calls   int
	moved   bool
	failure catalogFailure
}

func (f *catalogFixture) checkScope(scope provider.ProjectScope) {
	f.t.Helper()
	f.calls++
	if scope != (provider.ProjectScope{BaseURL: catalogURL, AccessToken: catalogToken, GroupIdentifier: catalogGroup, IncludeSubgroups: true}) {
		f.t.Fatal("unexpected project catalog scope")
	}
}

func (f *catalogFixture) ListProjects(_ context.Context, scope provider.ProjectScope, search, cursor string) ([]provider.Project, string, error) {
	f.checkScope(scope)
	if f.failure.err != nil {
		return nil, "", f.failure.err
	}
	switch {
	case search == "Payments" && cursor == "":
		return []provider.Project{{ID: "17", Name: "Payments API", Path: "company/platform/apps/payments", DefaultBranch: "trunk", Visibility: "private"}}, "2", nil
	case search == "Payments" && cursor == "2":
		return []provider.Project{{ID: "18", Name: "Payments Web", Path: "company/platform/payments-web", DefaultBranch: "main", Visibility: "private"}}, "", nil
	case search == "absent" && cursor == "":
		return nil, "", nil
	case search == "Payments" && cursor == "invalid":
		return nil, "", provider.ErrProjectCursor
	default:
		f.t.Fatalf("unexpected search %q and cursor %q", search, cursor)
		return nil, "", nil
	}
}

func (f *catalogFixture) ProjectInScope(_ context.Context, scope provider.ProjectScope, id string) (provider.Project, error) {
	f.checkScope(scope)
	if id != "17" {
		f.t.Fatalf("unexpected project ID %s", id)
	}
	if f.failure.err != nil {
		return provider.Project{}, f.failure.err
	}
	if f.moved {
		return provider.Project{}, provider.ErrProjectOutsideGroup
	}
	return provider.Project{ID: id, Path: "company/platform/apps/payments", DefaultBranch: "trunk", Visibility: "private"}, nil
}

func (f *catalogFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls++
	if r.Method != http.MethodGet || r.URL.Scheme != "https" || r.URL.Host != "gitlab.example.test" || r.Header.Get("PRIVATE-TOKEN") != catalogToken {
		f.t.Fatal("unexpected GitLab catalog request")
	}
	status, header, body := http.StatusOK, make(http.Header), ""
	if f.failure.upstreamStatus != 0 {
		status, body = f.failure.upstreamStatus, `{"message":"upstream details"}`
	} else {
		query := r.URL.Query()
		switch r.URL.EscapedPath() {
		case "/gitlab/api/v4/groups/company%2Fplatform/projects":
			if query.Get("include_subgroups") != "true" || query.Get("with_shared") != "false" || query.Get("per_page") != "100" {
				f.t.Fatalf("unexpected GitLab group project query %s", query)
			}
			switch {
			case query.Get("search") == "Payments" && query.Get("page") == "1":
				header.Set("X-Next-Page", "2")
				body = `[{"id":17,"name":"Payments API","path_with_namespace":"company/platform/apps/payments","default_branch":"trunk","visibility":"private"}]`
			case query.Get("search") == "Payments" && query.Get("page") == "2":
				body = `[{"id":18,"name":"Payments Web","path_with_namespace":"company/platform/payments-web","default_branch":"main","visibility":"private"}]`
			case query.Get("search") == "absent" && query.Get("page") == "1":
				body = `[]`
			default:
				f.t.Fatalf("unexpected GitLab search or page %s", query)
			}
		case "/gitlab/api/v4/projects/17":
			path := "company/platform/apps/payments"
			if f.moved {
				path = "company/platform-other/apps/payments"
			}
			body = fmt.Sprintf(`{"id":17,"path_with_namespace":%q,"default_branch":"trunk","visibility":"private"}`, path)
		case "/gitlab/api/v4/groups/company%2Fplatform":
			body = `{"full_path":"company/platform"}`
		default:
			f.t.Fatalf("unexpected GitLab catalog path %s", r.URL.EscapedPath())
		}
	}
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
}
