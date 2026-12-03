package gitlab

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"husky/internal/domain"
	"husky/internal/provider"
)

func TestCC06GitLabIncomingMergeRequests(t *testing.T) {
	target := domain.Repository{RepositoryID: repo, Path: "commerce/cms"}
	const ref = "refs/heads/ticket/COM-248-api"
	const matches = `[
		{"id":20,"iid":1,"title":"Same project","state":"opened","web_url":"https://gitlab.example/gitlab/commerce/cms/-/merge_requests/1","source_project_id":17,"target_project_id":17,"source_branch":"feat/api","target_branch":"ticket/COM-248-api","updated_at":"2026-12-03T02:00:00Z"},
		{"id":21,"source_project_id":17,"target_project_id":18,"target_branch":"ticket/COM-248-api"},
		{"id":22,"source_project_id":17,"target_project_id":17,"target_branch":"ticket/COM-248-ui"}]`
	const forks = `[
		{"id":23,"iid":2,"title":"Fork","state":"merged","web_url":"https://gitlab.example/gitlab/commerce/cms/-/merge_requests/2","source_project_id":30,"target_project_id":17,"source_branch":"feat/fixtures","target_branch":"ticket/COM-248-api","updated_at":"2026-12-03T02:05:00Z"},
		{"id":24,"iid":3,"source_project_id":31,"target_project_id":17,"source_branch":"feat/private","target_branch":"ticket/COM-248-api","updated_at":"2026-12-03T02:06:00Z"},
		{"id":25,"iid":4,"source_project_id":31,"target_project_id":17,"source_branch":"feat/more-private","target_branch":"ticket/COM-248-api","updated_at":"2026-12-03T02:07:00Z"}]`
	var pages, projects []string
	var listStatus, forkStatus int
	c := testClient(t, func(r *http.Request) (int, http.Header, string) {
		switch r.URL.Path {
		case "/gitlab/api/v4/projects/17/merge_requests":
			q := r.URL.Query()
			if q.Get("target_branch") != "ticket/COM-248-api" || q.Get("scope") != "all" || q.Get("state") != "all" {
				t.Fatalf("incorrect target MR query: %s", q.Encode())
			}
			if listStatus != 0 {
				return listStatus, nil, `{}`
			}
			pages = append(pages, q.Get("page"))
			switch {
			case q.Get("per_page") == "1":
				return 200, nil, `[]`
			case q.Get("page") == "1":
				return 200, http.Header{"Link": {`<https://example.invalid/ignored?page=2>; rel="next"`}}, matches
			default:
				return 200, nil, forks
			}
		case "/gitlab/api/v4/projects/30":
			projects = append(projects, "30")
			if forkStatus != 0 {
				return forkStatus, nil, `{}`
			}
			return 200, nil, `{"id":30,"path_with_namespace":"forks/cms"}`
		case "/gitlab/api/v4/projects/31":
			projects = append(projects, "31")
			return 404, nil, `{}`
		}
		t.Fatalf("unexpected GitLab request %s", r.URL)
		return 500, nil, ""
	})
	ctx := t.Context()
	items, err := c.ListIncomingMergeRequests(ctx, target, ref)
	if err != nil || len(items) != 2 || items[0].Source.Repository != target || items[0].State != "opened" ||
		items[1].ID != "23" || items[1].Source.Repository.Path != "forks/cms" || items[1].Source.BranchRef != "refs/heads/feat/fixtures" ||
		items[1].Target.BranchRef != ref || items[1].Target.Repository != target || items[1].State != "merged" || items[1].URL == "" {
		t.Fatalf("incoming list = %+v (%v)", items, err)
	}
	if !slices.Equal(pages, []string{"1", "2"}) || !slices.Equal(projects, []string{"30", "31"}) {
		t.Fatalf("pages %v, source lookups %v", pages, projects)
	}
	forkStatus = http.StatusForbidden
	if err := c.CheckIncomingMergeRequestAccess(ctx, target, ref, []domain.RepositoryID{items[1].Source.Repository.RepositoryID}); !errors.Is(err, provider.ErrMergeRequestAccessDenied) {
		t.Fatalf("denied fork continuation: %v", err)
	}
	for _, status := range []int{401, 403, 404, 429, 503} {
		listStatus = status
		if items, err := c.ListIncomingMergeRequests(ctx, target, ref); items != nil || err == nil ||
			errors.Is(err, provider.ErrMergeRequestAccessDenied) != (status < 429) {
			t.Fatalf("status %d: %+v (%v)", status, items, err)
		}
	}
}
