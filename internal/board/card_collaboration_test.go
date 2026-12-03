package board

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

func TestCC06CardCursorScope(t *testing.T) {
	h := cardCollaboration{cursorKey: [32]byte{1}}
	scope := cardScope{Board: store.Board{ID: "commerce-cms", WorkspaceID: "commerce"}, CardID: "cms-248", Actor: domain.Subject{ID: "actor"}}
	page, err := h.getCardPage(httptest.NewRequest(http.MethodGet, "/?limit=1", nil), scope, "comments")
	if err != nil {
		t.Fatal(err)
	}
	last := cardCursor{At: time.Now().UTC().Truncate(time.Microsecond), ID: "comment"}
	cursor := page.cursor(last)
	for _, tc := range []struct {
		name, resource, query string
		editScope             func(*cardScope)
		wantCode              string
	}{
		{name: "continuation", resource: "comments", query: "limit=1&cursor=" + cursor},
		{name: "endpoint", resource: "conflicts", query: "limit=1&cursor=" + cursor, wantCode: "invalid_cursor"},
		{name: "page length", resource: "comments", query: "limit=2&cursor=" + cursor, wantCode: "invalid_cursor"},
		{name: "actor", resource: "comments", query: "limit=1&cursor=" + cursor, editScope: func(s *cardScope) { s.Actor.ID = "other" }, wantCode: "invalid_cursor"},
		{name: "card", resource: "comments", query: "limit=1&cursor=" + cursor, editScope: func(s *cardScope) { s.CardID = "staff-248" }, wantCode: "invalid_cursor"},
		{name: "tampered", resource: "comments", query: "limit=1&cursor=AA" + cursor, wantCode: "invalid_cursor"},
		{name: "page bounds", resource: "comments", query: "limit=101", wantCode: "invalid_limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requestScope := scope
			if tc.editScope != nil {
				tc.editScope(&requestScope)
			}
			page, err := h.getCardPage(httptest.NewRequest(http.MethodGet, "/?"+tc.query, nil), requestScope, tc.resource)
			if tc.wantCode != "" {
				var route cardRouteError
				if !errors.As(err, &route) || route.code != tc.wantCode {
					t.Fatalf("want %s, got %v", tc.wantCode, err)
				}
			} else if err != nil || page.after != last {
				t.Fatalf("cursor = %+v (%v)", page.after, err)
			}
		})
	}
}

func TestCC06MRSnapshots(t *testing.T) {
	cache := newMRSnapshots()
	now := time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }
	scope := mrScope{boardID: "board", connectionID: "connection", workspaceID: "workspace", cardID: "card", actorID: "operator", revision: 1}
	items := sortMergeRequests([]provider.MergeRequest{
		{ID: "2", UpdatedAt: now, Title: "second"},
		{ID: "10", UpdatedAt: now, Title: "first"},
		{ID: "10", UpdatedAt: now.Add(-time.Second), Title: "duplicate"},
	})
	stored, err := cache.save(scope, 0, items)
	if err != nil || len(items) != 2 || stored.items[0].Title != "first" {
		t.Fatalf("snapshot = %+v (%v)", stored, err)
	}
	now = now.Add(time.Minute)
	newer, err := cache.save(scope, 0, []provider.MergeRequest{{ID: "11", UpdatedAt: now}})
	if err != nil {
		t.Fatal(err)
	}
	if first, _ := cache.find(scope, ""); first.id != newer.id {
		t.Fatal("a first page did not find the latest snapshot")
	}
	old, generation := cache.find(scope, stored.id)
	last := old.items[0]
	cursor := cardCursor{At: last.UpdatedAt, ID: last.ID, Ordinal: 1, Snapshot: old.id}
	if !old.containsCursor(cursor) || old.page(cardPage{limit: 1, after: cursor}).Items[0].ID != "2" {
		t.Fatal("refresh changed the original sorted continuation")
	}
	stale, err := cache.confirm(old, generation, true)
	if err != nil || !stale.stale || stale.fetchedAt != stored.fetchedAt {
		t.Fatalf("stale snapshot = %+v (%v)", stale, err)
	}
	other := scope
	other.actorID = "another-actor"
	if found, _ := cache.find(other, stored.id); found.id != "" {
		t.Fatal("snapshot crossed actors")
	}
	now = stored.fetchedAt.Add(mrSnapshotTTL)
	if found, _ := cache.find(scope, stored.id); found.id != "" {
		t.Fatal("expired snapshot remained readable")
	}
	scope.revision++
	if found, _ := cache.find(scope, newer.id); found.id != "" {
		t.Fatal("a change in the GitLab settings kept the old snapshot")
	}
	cache.deny(scope.connectionID)
	if _, err := cache.save(scope, generation, items); !errors.Is(err, provider.ErrMergeRequestAccessDenied) {
		t.Fatalf("concurrent refresh repopulated a revoked connection: %v", err)
	}
}

type cc06NamedIdentity map[string]domain.Subject

func (i cc06NamedIdentity) Authenticate(r *http.Request) (domain.Subject, error) {
	subject, ok := i[r.Header.Get("X-Test-Actor")]
	if !ok {
		return domain.Subject{}, server.ErrUnauthenticated
	}
	return subject, nil
}

type cc06MRSource struct {
	items []provider.MergeRequest
	err   error
}

func (s *cc06MRSource) ListIncomingMergeRequests(context.Context, domain.Repository, string) ([]provider.MergeRequest, error) {
	return s.items, s.err
}

func (s *cc06MRSource) CheckIncomingMergeRequestAccess(context.Context, domain.Repository, string, []domain.RepositoryID) error {
	return s.err
}

func TestPostgresCC06CardCollaboration(t *testing.T) {
	ctx, db := testStore(t)
	fixture := loadCC01Fixture(t)
	commerce := fixture.board(t, "commerce", "commerce-staff")
	identity := fixture.board(t, "identity", "identity-cms")
	staff := seedBoard(t, ctx, db, "", commerce.Repository.ProjectID)
	other := seedBoard(t, ctx, db, "", identity.Repository.ProjectID)
	restricted := seedBoard(t, ctx, db, staff.WorkspaceID, "1020")
	cardFor := func(board testBoard, fixture cc01Card, list string, position int) string {
		return seedString(t, db.Pool().QueryRow(ctx, `INSERT INTO cards (board_id, list_id, branch_ref, ticket_key, sha, position)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, board.ID, list, fixture.BranchRef, fixture.TicketKey, testSHA, position))
	}
	primary := cardFor(staff, commerce.card(t, "staff-248-api"), staff.Dev, 0)
	sibling := cardFor(staff, commerce.card(t, "staff-248-ui"), staff.Dev, 1)
	foreign := cardFor(other, identity.card(t, "identity-cms-248"), other.Dev, 0)
	warning := fixture.Expected.Overview.Warning
	conflictCard := cardFor(staff, commerce.card(t, warning.CardID), staff.Dev, 2)
	older := seedBlockedRun(t, ctx, db, staff.ID, staff.Dev, domain.EnvDEV, conflictCard)
	newer := seedBlockedRun(t, ctx, db, staff.ID, staff.Dev, domain.EnvDEV, primary, conflictCard)
	files := commerce.target(t, warning.TargetID).LatestRun.Steps[0].ConflictFiles
	ticketFixtureExec(t, ctx, db, `UPDATE orchestration_merge_steps SET conflict_files=$2 WHERE run_id=$1 AND status='conflict'`, newer, files)
	// Moving the planned card away from DEV leaves the saved deployment unchanged.
	ticketFixtureExec(t, ctx, db, `UPDATE cards SET list_id=$2 WHERE id=$1`, primary, staff.Sit)
	deployed := seedBlockedRun(t, ctx, db, staff.ID, staff.Dev, domain.EnvDEV, primary)
	ticketFixtureExec(t, ctx, db, `UPDATE orchestration_runs SET status='succeeded', candidate_sha=$2 WHERE id=$1`, deployed, testCandidateSHA)
	ticketFixtureExec(t, ctx, db, `UPDATE orchestration_merge_steps SET status='merged', result_sha=$2 WHERE run_id=$1`, deployed, testCandidateSHA)
	seedSummaryDeployment(t, ctx, db, deployed, "DEV", time.Now().UTC())
	ticketFixtureExec(t, ctx, db, `INSERT INTO orchestration_environments (board_id,environment,state,current_operation_id,last_success_operation_id,observed_target,observation_at)
		VALUES ($1,'DEV','confirmed',$2,$2,'DEV',NULL)`, staff.ID, deployed)

	actorID := seedString(t, db.Pool().QueryRow(ctx, `INSERT INTO users (display_name,email) VALUES ('驗收成員甲','') RETURNING id`))
	secondID := seedString(t, db.Pool().QueryRow(ctx, `INSERT INTO users (display_name,email) VALUES ('驗收成員乙','') RETURNING id`))
	actors := cc06NamedIdentity{"alice": {ID: actorID, NamedUser: true}, "alice-return": {ID: actorID, NamedUser: true},
		"bob": {ID: secondID, NamedUser: true}, "observer": {ID: "observer"}}
	source := &cc06MRSource{}
	// Both ordinary repo visibility and the card's board parent are checked with each request.
	srv, err := server.New(db, server.Options{Identity: actors, Authorization: cc06ReadPolicy{staff.WorkspaceID, restricted.Repository.RepositoryID}})
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterCardCollaboration(srv, db, map[string]provider.IncomingMergeRequests{"gitlab": source}); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/boards/" + staff.ID + "/cards/"
	get := func(path string) *httptest.ResponseRecorder { return request(srv, http.MethodGet, path, "alice", nil) }
	checkCode := func(response *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		if got := requireJSON[map[string]string](t, response, status)["code"]; got != code {
			t.Fatalf("code %q, want %q", got, code)
		}
	}
	checkCode(get(base+foreign+"/comments?limit=0"), 404, "not_found")
	checkCode(get("/api/v1/boards/"+other.ID+"/cards/"+foreign), 404, "not_found")
	checkCode(request(srv, http.MethodGet, base+primary, "", nil), 401, "unauthenticated")

	detail := requireJSON[cardDetail](t, get(base+primary), 200)
	if detail.CardID != primary || detail.BranchRef != commerce.card(t, "staff-248-api").BranchRef ||
		len(detail.Assignments) != 1 || detail.Assignments[0].StageID != "sit" ||
		len(detail.Positions) != 1 || detail.Positions[0].Version.RunID != deployed ||
		detail.Positions[0].Version.Pipeline.ID != deployed || len(detail.Conflicts.Items) != 0 {
		t.Fatalf("card detail = %+v", detail)
	}
	if positions := requireJSON[cardDetail](t, get(base+sibling), 200).Positions; positions == nil || len(positions) != 0 {
		t.Fatalf("another branch of same ticket inherited the deployment: %+v", positions)
	}
	conflicts := requireJSON[cardDetail](t, get(base+conflictCard+"?limit=1"), 200).Conflicts
	if len(conflicts.Items) != 1 || conflicts.Items[0].RunID != newer || conflicts.Items[0].StepOrdinal != 1 ||
		!slices.Equal(conflicts.Items[0].ConflictFiles, files) || conflicts.NextCursor == "" {
		t.Fatalf("first conflict page: %+v", conflicts)
	}
	more := requireJSON[cardDetail](t, get(base+conflictCard+"?limit=1&cursor="+url.QueryEscape(conflicts.NextCursor)), 200)
	if len(more.Conflicts.Items) != 1 || more.Conflicts.Items[0].RunID != older || more.Conflicts.NextCursor != "" {
		t.Fatalf("more conflicts = %+v", more.Conflicts)
	}

	comments := base + primary + "/comments"
	checkCode(request(srv, http.MethodPost, comments, "observer", nil), 403, "forbidden")
	input := cardCommentInput{Body: " \n請一起核對會員折扣。<b>純文字</b>\t", ClientRequestID: "10000000-0000-4000-8000-000000007001"}
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { responses <- request(srv, http.MethodPost, comments, "alice", input) }()
	}
	first, retry := <-responses, <-responses
	if first.Code != 201 {
		first, retry = retry, first
	}
	posted := requireJSON[cardComment](t, first, 201)
	if got := requireJSON[cardComment](t, retry, 200); got != posted || posted.Author.DisplayName != "驗收成員甲" ||
		posted.Author.ID != actorID || posted.Author.Email != "" || posted.Body != strings.TrimSpace(input.Body) {
		t.Fatalf("posted = %+v, retried = %+v", posted, got)
	}
	checkCode(request(srv, http.MethodPost, comments, "alice", cardCommentInput{Body: "changed", ClientRequestID: input.ClientRequestID}), 409, "comment_request_conflict")
	for _, invalid := range []cardCommentInput{{Body: "　", ClientRequestID: input.ClientRequestID},
		{Body: strings.Repeat("字", 4001), ClientRequestID: input.ClientRequestID}, {Body: "text", ClientRequestID: "bad-uuid"}} {
		checkCode(request(srv, http.MethodPost, comments, "alice", invalid), 400, "invalid_request")
	}
	for _, siblingID := range []string{sibling, conflictCard} {
		if got := requireJSON[cardCommentPage](t, get(base+siblingID+"/comments"), 200); got.Items == nil || len(got.Items) != 0 {
			t.Fatalf("comments crossed cards: %+v", got)
		}
	}
	ticketFixtureExec(t, ctx, db, `UPDATE users SET display_name='甲改名' WHERE id=$1`, actorID)
	ticketFixtureExec(t, ctx, db, `UPDATE cards SET archived_at=now() WHERE id=$1`, primary)
	second := requireJSON[cardComment](t, request(srv, http.MethodPost, comments, "bob", input), 201)
	if second.ID == posted.ID || second.Author.ID != secondID {
		t.Fatalf("cross-author idempotency: %+v", second)
	}
	tied := time.Date(2026, 12, 3, 0, 55, 0, 0, time.UTC)
	ticketFixtureExec(t, ctx, db, `UPDATE card_comments SET created_at=$3 WHERE (board_id,card_id)=($1,$2)`, staff.ID, primary, tied)
	posted.CreatedAt, second.CreatedAt = tied, tied
	wantComments := []cardComment{posted, second}
	slices.SortFunc(wantComments, func(a, b cardComment) int { return strings.Compare(a.ID, b.ID) })
	list := requireJSON[cardCommentPage](t, request(srv, http.MethodGet, comments+"?limit=1", "alice-return", nil), 200)
	if len(list.Items) != 1 || list.Items[0] != wantComments[0] || list.NextCursor == "" || !requireJSON[cardDetail](t, get(base+primary), 200).Archived {
		t.Fatalf("archived card and original authorship: %+v", list)
	}
	next := comments + "?limit=1&cursor=" + url.QueryEscape(list.NextCursor)
	checkCode(request(srv, http.MethodGet, next, "bob", nil), 400, "invalid_cursor")
	if result := requireJSON[cardCommentPage](t, get(next), 200); len(result.Items) != 1 || result.Items[0] != wantComments[1] || result.NextCursor != "" {
		t.Fatalf("comment continuation: %+v", result)
	}

	ref := detail.BranchRef
	stamp := time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC)
	mr := func(id string, from domain.Repository, targetRef string) provider.MergeRequest {
		return provider.MergeRequest{ID: id, Provider: "gitlab", UpdatedAt: stamp,
			Source: provider.MergeRequestBranch{Repository: from, BranchRef: "refs/heads/feat/review"},
			Target: provider.MergeRequestBranch{Repository: staff.Repository, BranchRef: targetRef}}
	}
	unmanaged := staff.Repository
	unmanaged.ProjectID = "701"
	unmanaged.Path = "forks/staff"
	source.items = []provider.MergeRequest{mr("9", staff.Repository, ref), mr("10", unmanaged, ref),
		mr("11", other.Repository, ref), mr("12", restricted.Repository, ref), mr("13", staff.Repository, "refs/heads/other")}
	mrs := base + primary + "/incoming-merge-requests?limit=1"
	mrPage := requireJSON[cardMergeRequestPage](t, get(mrs), 200)
	if len(mrPage.Items) != 1 || mrPage.Items[0].ID != "10" || mrPage.NextCursor == "" || mrPage.State != "ready" {
		t.Fatalf("first MR page = %+v", mrPage)
	}
	source.err = errors.New("GitLab temporarily unavailable")
	mrNext := mrs + "&cursor=" + url.QueryEscape(mrPage.NextCursor)
	mrPage2 := requireJSON[cardMergeRequestPage](t, get(mrNext), 200)
	if len(mrPage2.Items) != 1 || mrPage2.Items[0].ID != "9" || mrPage2.NextCursor != "" ||
		mrPage2.State != "stale" || mrPage2.FetchedAt != mrPage.FetchedAt {
		t.Fatalf("snapshot continuation = %+v", mrPage2)
	}
	checkCode(get(base+sibling+"/incoming-merge-requests"), 502, "mr_unavailable")
	source.err = provider.ErrMergeRequestAccessDenied
	checkCode(get(mrs), 403, "mr_access_denied")
	checkCode(get(mrNext), 410, "snapshot_expired")
	source.err, source.items = nil, nil
	zero := requireJSON[cardMergeRequestPage](t, get(base+sibling+"/incoming-merge-requests"), 200)
	if zero.State != "ready" || zero.Items == nil || len(zero.Items) != 0 {
		t.Fatalf("ready zero MR = %+v", zero)
	}
	if err := db.DisableUser(ctx, actorID); err != nil {
		t.Fatal(err)
	}
	checkCode(request(srv, http.MethodPost, comments, "alice", input), 403, "forbidden")
	retained := requireJSON[cardCommentPage](t, request(srv, http.MethodGet, comments, "bob", nil), 200)
	if !slices.Equal(retained.Items, wantComments) {
		t.Fatalf("disabled author's original signature was lost: %+v", retained)
	}
}

type cc06ReadPolicy struct {
	workspaceID string
	restricted  domain.RepositoryID
}

func (p cc06ReadPolicy) IsWorkspaceMember(_ context.Context, _ domain.Subject, workspace string) (bool, error) {
	return workspace == p.workspaceID, nil
}

func (p cc06ReadPolicy) CanReadRepository(_ context.Context, _ domain.Subject, _ string, repo domain.RepositoryID) (bool, error) {
	return repo != p.restricted, nil
}

func (cc06ReadPolicy) CanMoveCard(context.Context, domain.Subject, provider.CardMoveScope) (bool, error) {
	return false, nil
}
