package board

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"husky/internal/release"
	"husky/internal/store"
)

func TestArchiveReadsRequireIdentity(t *testing.T) {
	api := testAPI(t, &store.Store{}, testAuthorization{})
	for _, suffix := range []string{"", "/page?limit=0", "/00000000-0000-0000-0000-000000000001"} {
		requireJSON[map[string]string](t, request(api, http.MethodGet, "/api/v1/boards/board/archives"+suffix, "", nil), http.StatusUnauthorized)
	}
}

func TestPostgresArchiveReads(t *testing.T) {
	ctx, db := testStore(t)
	board := seedBoard(t, ctx, db, "", "101")
	unreadable := seedBoard(t, ctx, db, board.WorkspaceID, "102")
	outside := seedBoard(t, ctx, db, "", "103")
	empty := seedBoard(t, ctx, db, board.WorkspaceID, "104")
	api := testAPI(t, db, testAuthorization{workspaceID: board.WorkspaceID})
	get := func(path string) *httptest.ResponseRecorder {
		return request(api, http.MethodGet, path, "alice", nil)
	}
	archivePath := func(boardID string) string { return "/api/v1/boards/" + boardID + "/archives" }
	path := archivePath(board.ID)
	pagePath := path + "/page"
	publishedAt := time.Date(2026, 12, 5, 8, 0, 0, 123456000, time.UTC)
	unreadableID := seedArchive(t, ctx, db, unreadable, "PAY-123-web", "hidden", publishedAt)
	outsideID := seedArchive(t, ctx, db, outside, "PAY-123-bff", "outside", publishedAt)

	want := make([]archiveSummary, 0, 51)
	for i := range 51 {
		key := fmt.Sprintf("fr5-%02d", i)
		at := publishedAt.Add(-time.Duration(i/27) * time.Microsecond)
		id := seedArchive(t, ctx, db, board, "PAY-123-api", key, at)
		want = append(want, archiveSummary{ID: id, ReleaseKey: key, PublishedAt: at})
	}
	slices.SortFunc(want, func(a, b archiveSummary) int {
		if byTime := b.PublishedAt.Compare(a.PublishedAt); byTime != 0 {
			return byTime
		}
		return strings.Compare(a.ID, b.ID)
	})

	lastID := want[len(want)-1].ID
	execRunFixture(t, ctx, db, `UPDATE release_archives SET snapshot = snapshot || '{"oldPipelineField":"preserved"}'::jsonb WHERE id = $1`, lastID)
	legacyResponse := get(path)
	legacy := requireJSON[[]json.RawMessage](t, legacyResponse, http.StatusOK)
	if len(legacy) != len(want) {
		t.Fatalf("legacy archive count = %d, want %d", len(legacy), len(want))
	}
	for i, raw := range legacy {
		var summary archiveSummary
		if err := json.Unmarshal(raw, &summary); err != nil {
			t.Fatal(err)
		}
		want[i].RunID = summary.RunID
		if summary.RunID == "" || summary != want[i] {
			t.Fatalf("legacy archive %d = %+v, want %+v", i, summary, want[i])
		}
	}

	firstResponse := get(pagePath)
	first := requireJSON[archivePage](t, firstResponse, http.StatusOK)
	if len(first.Items) != 25 || first.NextCursor == "" {
		t.Fatalf("default archive page has %d items, cursor %q", len(first.Items), first.NextCursor)
	}
	wire := requireJSON[struct{ Items []map[string]json.RawMessage }](t, firstResponse, http.StatusOK)
	for _, item := range wire.Items {
		if len(item) != 4 || item["id"] == nil || item["releaseKey"] == nil || item["runId"] == nil || item["publishedAt"] == nil {
			t.Fatalf("unexpected summary fields: %s", firstResponse.Body)
		}
	}
	t.Logf("archive page (25 summaries): %d bytes, legacy list (51 snapshots): %d bytes", firstResponse.Body.Len(), legacyResponse.Body.Len())

	// Open a third-page archive directly, before asking for the later pages.
	detailResponse := get(path + "/" + lastID)
	detail := requireJSON[release.Archive](t, detailResponse, http.StatusOK)
	if !bytes.Equal(bytes.TrimSpace(detailResponse.Body.Bytes()), legacy[len(legacy)-1]) ||
		!bytes.Contains(detailResponse.Body.Bytes(), []byte(`"oldPipelineField":"preserved"`)) ||
		bytes.Contains(detailResponse.Body.Bytes(), []byte(`"productionDeployment"`)) {
		t.Fatalf("archive detail changed the stored legacy shape: %s", detailResponse.Body)
	}
	if len(detail.Cards) != 2 || detail.Cards[0].BranchRef != "refs/heads/ticket/PAY-132-api" ||
		detail.Cards[1].BranchRef != "refs/heads/ticket/PAY-123-api" || detail.Cards[1].SHA != testSHA || detail.CandidateSHA != testCandidateSHA {
		t.Fatalf("archive did not preserve card order and SHAs: %+v", detail)
	}

	// A publication newer than the cursor must not shift later pages.
	seedArchive(t, ctx, db, board, "PAY-123-api", "newer", publishedAt.Add(time.Microsecond))
	cursorQuery := "?cursor=" + url.QueryEscape(first.NextCursor)
	second := requireJSON[archivePage](t, get(pagePath+cursorQuery), http.StatusOK)
	if len(second.Items) != 25 || second.NextCursor == "" {
		t.Fatalf("second archive page has %d items, cursor %q", len(second.Items), second.NextCursor)
	}
	thirdResponse := get(pagePath + "?cursor=" + url.QueryEscape(second.NextCursor))
	third := requireJSON[archivePage](t, thirdResponse, http.StatusOK)
	if len(third.Items) != 1 || bytes.Contains(thirdResponse.Body.Bytes(), []byte(`"nextCursor"`)) {
		t.Fatalf("unexpected final archive page: %s", thirdResponse.Body)
	}
	got := slices.Concat(first.Items, second.Items, third.Items)
	if !slices.Equal(got, want) {
		t.Fatalf("paged archives differ from the ordered legacy list: got %+v, want %+v", got, want)
	}
	if page := requireJSON[archivePage](t, get(pagePath+"?limit=100"), http.StatusOK); len(page.Items) != 52 || page.NextCursor != "" {
		t.Fatalf("limit=100: got %d items, cursor %q", len(page.Items), page.NextCursor)
	}
	if page := requireJSON[archivePage](t, get(pagePath+"?limit=1"), http.StatusOK); len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("limit=1: got %d items, cursor %q", len(page.Items), page.NextCursor)
	}
	emptyPath := archivePath(empty.ID)
	if result := requireJSON[map[string]json.RawMessage](t, get(emptyPath+"/page"), http.StatusOK); len(result) != 1 || string(result["items"]) != "[]" {
		t.Fatalf("unexpected empty page: %v", result)
	}
	if oldEmpty := requireJSON[[]json.RawMessage](t, get(emptyPath), http.StatusOK); oldEmpty == nil || len(oldEmpty) != 0 {
		t.Fatalf("unexpected empty legacy list: %v", oldEmpty)
	}
	for _, check := range []struct{ path, code string }{
		{pagePath + "?limit=0", "invalid_limit"},
		{pagePath + "?limit=101", "invalid_limit"},
		{pagePath + "?limit=abc", "invalid_limit"},
		{pagePath + "?cursor=invalid", "invalid_cursor"},
		{pagePath + "?cursor=", "invalid_cursor"},
		{emptyPath + "/page" + cursorQuery, "invalid_cursor"},
	} {
		got := requireJSON[map[string]string](t, get(check.path), http.StatusBadRequest)
		if got["code"] != check.code {
			t.Fatalf("GET %s: code %q, want %q", check.path, got["code"], check.code)
		}
	}
	for _, denied := range []string{
		archivePath(unreadable.ID), archivePath(unreadable.ID) + "/page?limit=0", archivePath(unreadable.ID) + "/" + unreadableID,
		archivePath(outside.ID), archivePath(outside.ID) + "/page", archivePath(outside.ID) + "/" + outsideID,
		path + "/" + unreadableID, path + "/" + outsideID, emptyPath + "/" + lastID,
		path + "/00000000-0000-0000-0000-000000000001", path + "/invalid",
	} {
		requireJSON[map[string]string](t, get(denied), http.StatusNotFound)
	}
}
