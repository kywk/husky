package gitlab

import (
	"context"
	"net/http"
	"testing"

	"husky/internal/provider"
)

func TestListInstanceProjectsUsesKeysetWithoutSendingTokenToPaginationHost(t *testing.T) {
	ctx := context.Background()
	const response = `[{"id":9007199254740993,"name":"Service","path_with_namespace":"group/service","default_branch":"main"}]`
	calls := 0
	client := New(&http.Client{Transport: responder(func(r *http.Request) (int, http.Header, string) {
		calls++
		query := r.URL.Query()
		if r.URL.Host != "gitlab.example" || r.URL.Path != "/gitlab/api/v4/projects" ||
			query.Get("pagination") != "keyset" || query.Get("order_by") != "id" || query.Get("sort") != "asc" ||
			query.Get("search") != "service name" || r.Header.Get("PRIVATE-TOKEN") != "test-token" {
			t.Fatalf("unexpected request %s", r.URL)
		}
		if query.Get("id_after") == "" {
			return 200, http.Header{"Link": {`<https://different.example/api/v4/projects?id_after=9007199254740993>; rel="next"`}}, response
		}
		if query.Get("id_after") != "9007199254740993" {
			t.Fatalf("unexpected keyset cursor %s", query.Get("id_after"))
		}
		return 200, nil, `[]`
	})}, nil, nil)
	scope := provider.ProjectScope{BaseURL: "https://gitlab.example/gitlab", AccessToken: "test-token"}
	items, next, err := client.ListProjects(ctx, scope, "service name", "")
	if err != nil || len(items) != 1 || items[0].ID != "9007199254740993" || next != items[0].ID {
		t.Fatalf("first page: %+v, next=%q, error=%v", items, next, err)
	}
	items, next, err = client.ListProjects(ctx, scope, "service name", next)
	if err != nil || len(items) != 0 || next != "" || calls != 2 {
		t.Fatalf("last page: %+v, next=%q, calls=%d, error=%v", items, next, calls, err)
	}
}
