package board

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/release"
	"husky/internal/server"
	"husky/internal/store"
)

func TestPostgresBoardMoves(t *testing.T) {
	ctx, db := testStore(t)
	board := seedBoard(t, ctx, db, "", "101")
	card := seedCard(t, ctx, db, board.ID, board.Dev, "PAY-101-api", 4)
	first := seedCard(t, ctx, db, board.ID, board.Sit, "PAY-102-api", 3)
	second := seedCard(t, ctx, db, board.ID, board.Sit, "PAY-103-api", 8)
	local := seedCard(t, ctx, db, board.ID, board.Local, "PAY-104-api", 0)
	lastLocal := seedCard(t, ctx, db, board.ID, board.Local, "PAY-105-api", 1)
	if _, err := db.Pool().Exec(ctx, `
		INSERT INTO orchestration_environments (board_id, environment, state, observed_target, observation_at)
		SELECT $1, environment, 'empty', environment, NULL FROM (VALUES ('DEV'), ('SIT'), ('UAT')) AS observed(environment)
	`, board.ID); err != nil {
		t.Fatal(err)
	}
	policy := testAuthorization{workspaceID: board.WorkspaceID}
	api := testAPI(t, db, policy)
	path := "/api/v1/boards/" + board.ID
	initial := requireJSON[domain.Board](t, request(api, "GET", path, "alice", nil), 200)
	if len(initial.Lists) != 3 || initial.Lists[0].Kind != domain.ListLocal || initial.Lists[1].Kind != domain.ListDEV || initial.Lists[2].Kind != domain.ListSIT {
		t.Fatalf("initial list order: %+v", initial.Lists)
	}

	release := map[string]string{"releaseKey": "20261219"}
	withRelease := requireJSON[domain.Board](t, request(api, "POST", path+"/releases", "alice", release), 201)
	if withRelease.Revision != initial.Revision+1 || len(withRelease.Lists) != 4 || withRelease.Lists[3].ReleaseKey != release["releaseKey"] {
		t.Fatalf("new release: %+v", withRelease)
	}
	if withRelease.Lists[3].Cards == nil || len(withRelease.Environments[domain.EnvUAT].Queue) != 0 {
		t.Fatalf("new release should be empty with no rebuild: %+v", withRelease)
	}
	requireJSON[map[string]string](t, request(api, "POST", path+"/releases", "alice", map[string]string{"releaseKey": "nested/release"}), 400)
	duplicate := requireJSON[map[string]string](t, request(api, "POST", path+"/releases", "alice", release), 409)
	if duplicate["code"] != "release_exists" {
		t.Fatalf("duplicate release response: %v", duplicate)
	}

	// Both clients reach the policy check with the same revision before either can take the board lock.
	arrived := make(chan provider.CardMoveScope, 2)
	proceed := make(chan struct{})
	policy.checkMove = func(ctx context.Context, scope provider.CardMoveScope) (bool, error) {
		arrived <- scope
		select {
		case <-proceed:
			return true, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	concurrent := testAPI(t, db, policy)
	movePath := path + "/cards/" + card
	type result struct {
		actor    string
		response *httptest.ResponseRecorder
	}
	results := make(chan result, 2)
	for i, actor := range []string{"alice", "bob"} {
		move := domain.MoveCard{ExpectedRevision: withRelease.Revision, DestinationListID: board.Sit, BeforeCardID: []string{first, second}[i]}
		go func() { results <- result{actor: actor, response: request(concurrent, "PATCH", movePath, actor, move)} }()
	}
	for range 2 {
		select {
		case scope := <-arrived:
			if scope.BoardID != board.ID || scope.WorkspaceID != board.WorkspaceID || scope.CardID != card || scope.FromListID != board.Dev || scope.ToListID != board.Sit {
				t.Errorf("card move policy scope: %+v", scope)
			}
		case <-ctx.Done():
			close(proceed)
			t.Fatal("both moves did not reach the policy check")
		}
	}
	close(proceed)
	accepted, rejected := <-results, <-results
	if accepted.response.Code != 200 {
		accepted, rejected = rejected, accepted
	}
	moved := requireJSON[domain.Board](t, accepted.response, 200)
	conflict := requireJSON[struct {
		Code            string          `json:"code"`
		CurrentRevision domain.Revision `json:"currentRevision"`
	}](t, rejected.response, 409)
	if conflict.Code != "revision_conflict" || conflict.CurrentRevision != moved.Revision || moved.Revision != withRelease.Revision+1 {
		t.Fatalf("move revision=%d, conflict=%+v", moved.Revision, conflict)
	}
	assertCardOrder(t, moved, board.Dev)
	if accepted.actor == "alice" {
		assertCardOrder(t, moved, board.Sit, card, first, second)
	} else {
		assertCardOrder(t, moved, board.Sit, first, card, second)
	}
	assertQueue(t, moved, domain.EnvDEV, board.Dev, initial.Lists[1].Revision+1)
	assertQueue(t, moved, domain.EnvSIT, board.Sit, initial.Lists[2].Revision+1)
	if reason := moved.Environments[domain.EnvDEV].WaitingReason; !strings.Contains(reason, "SIT") {
		t.Fatalf("DEV should wait for the destination SIT rebuild: %q", reason)
	}
	var actor, from, to string
	var revision domain.Revision
	if err := db.Pool().QueryRow(ctx, `SELECT actor_id, from_list_id::text, to_list_id::text, board_revision
		FROM card_moves WHERE board_id = $1 AND card_id = $2`, board.ID, card).Scan(&actor, &from, &to, &revision); err != nil {
		t.Fatal(err)
	}
	if actor != accepted.actor || from != board.Dev || to != board.Sit || revision != moved.Revision {
		t.Fatalf("stored audit actor=%s from=%s to=%s revision=%d", actor, from, to, revision)
	}

	reordered := requireJSON[domain.Board](t, request(api, "PATCH", movePath, "alice", domain.MoveCard{
		ExpectedRevision: moved.Revision, DestinationListID: board.Sit,
	}), 200)
	assertCardOrder(t, reordered, board.Sit, first, second, card)
	assertQueue(t, reordered, domain.EnvDEV, board.Dev, initial.Lists[1].Revision+1)
	assertQueue(t, reordered, domain.EnvSIT, board.Sit, initial.Lists[2].Revision+2)
	noOp := requireJSON[domain.Board](t, request(api, "PATCH", movePath, "alice", domain.MoveCard{
		ExpectedRevision: reordered.Revision, DestinationListID: board.Sit,
	}), 200)
	if noOp.Revision != reordered.Revision {
		t.Fatalf("unchanged order advanced revision to %d", noOp.Revision)
	}
	requireJSON[map[string]string](t, request(api, "PATCH", movePath, "alice", domain.MoveCard{
		ExpectedRevision: reordered.Revision, DestinationListID: board.Sit, BeforeCardID: local,
	}), 400)
	movedLocal := requireJSON[domain.Board](t, request(api, "PATCH", path+"/cards/"+lastLocal, "alice", domain.MoveCard{
		ExpectedRevision: reordered.Revision, DestinationListID: board.Local, BeforeCardID: local,
	}), 200)
	assertCardOrder(t, movedLocal, board.Local, lastLocal, local)
	var intentCount int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM rebuild_intents WHERE board_id = $1`, board.ID).Scan(&intentCount); err != nil || intentCount != 2 {
		t.Fatalf("reorder intent count=%d, err=%v", intentCount, err)
	}

	// An audit failure late in the command must roll back card order, revisions and both intents.
	if _, err := db.Pool().Exec(ctx, `
		CREATE FUNCTION reject_move_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'test audit write failed'; END; $$;
		CREATE TRIGGER reject_move_audit BEFORE INSERT ON card_moves FOR EACH ROW EXECUTE FUNCTION reject_move_audit();
	`); err != nil {
		t.Fatal(err)
	}
	requireJSON[map[string]string](t, request(api, "PATCH", movePath, "alice", domain.MoveCard{
		ExpectedRevision: movedLocal.Revision, DestinationListID: board.Dev,
	}), 500)
	after := requireJSON[domain.Board](t, request(api, "GET", path, "alice", nil), 200)
	if after.Revision != movedLocal.Revision || !reflect.DeepEqual(after.Lists, movedLocal.Lists) {
		t.Fatalf("failed command changed board: %+v", after)
	}
	for _, env := range []domain.Environment{domain.EnvDEV, domain.EnvSIT} {
		if !reflect.DeepEqual(after.Environments[env].Queue, movedLocal.Environments[env].Queue) {
			t.Fatalf("failed command changed %s queue: %+v", env, after.Environments[env].Queue)
		}
	}
}

func TestPostgresBoardReadIsolation(t *testing.T) {
	ctx, db := testStore(t)
	visible := seedBoard(t, ctx, db, "", "101")
	unreadable := seedBoard(t, ctx, db, visible.WorkspaceID, "102")
	outside := seedBoard(t, ctx, db, "", "103")
	archived := seedBoard(t, ctx, db, visible.WorkspaceID, "104")
	empty := seedBoard(t, ctx, db, visible.WorkspaceID, "105")
	first := seedCard(t, ctx, db, visible.ID, visible.Sit, "PAY-124-api", 0)
	blocked := seedCard(t, ctx, db, visible.ID, visible.Sit, "PAY-123-api", 1)
	pending := seedCard(t, ctx, db, visible.ID, visible.Sit, "PAY-123-worker", 2)
	privateCard := seedCard(t, ctx, db, unreadable.ID, unreadable.Dev, "PAY-123-private", 0)
	seedCard(t, ctx, db, unreadable.ID, unreadable.Dev, "PAY-177-private", 1)
	foreignCard := seedCard(t, ctx, db, outside.ID, outside.Dev, "PAY-123-other", 0)
	publicRun := seedBlockedRun(t, ctx, db, visible.ID, visible.Sit, domain.EnvSIT, first, blocked, pending)
	hiddenRun := seedBlockedRun(t, ctx, db, unreadable.ID, unreadable.Dev, domain.EnvDEV, privateCard)
	foreignRun := seedBlockedRun(t, ctx, db, outside.ID, outside.Dev, domain.EnvDEV, foreignCard)
	at := time.Now().UTC()
	archiveID := seedArchive(t, ctx, db, archived, "PAY-123-api", "20261205", at)
	olderArchive := seedArchive(t, ctx, db, visible, "PAY-123-api", "20261205", at.Add(-time.Hour))
	newerArchive := seedArchive(t, ctx, db, visible, "PAY-123-api", "20261206", at)
	seedArchive(t, ctx, db, unreadable, "PAY-123-private", "20261205", at)
	seedCard(t, ctx, db, empty.ID, empty.Local, "PAY-131-api", 0)

	api := testAPI(t, db, testAuthorization{workspaceID: visible.WorkspaceID})
	boardPath := "/api/v1/boards/"
	runPath := "/api/v1/runs/"
	workspacePath := "/api/v1/workspaces/"
	list := requireJSON[[]store.Board](t, request(api, "GET", workspacePath+visible.WorkspaceID+"/boards", "alice", nil), 200)
	if len(list) != 3 || list[0].ID != visible.ID || list[1].ID != archived.ID || list[2].ID != empty.ID {
		t.Fatalf("visible board list: %+v", list)
	}
	snapshot := requireJSON[domain.Board](t, request(api, "GET", boardPath+visible.ID, "alice", nil), 200)
	if snapshot.WorkspaceID != visible.WorkspaceID || snapshot.Repository.ProjectID != "101" {
		t.Fatalf("board scope: %+v", snapshot)
	}
	assertCardOrder(t, snapshot, visible.Sit, first, blocked, pending)
	runs := requireJSON[[]domain.Run](t, request(api, "GET", boardPath+visible.ID+"/runs", "alice", nil), 200)
	if len(runs) != 1 || runs[0].ID != publicRun {
		t.Fatalf("board runs: %+v", runs)
	}
	run := requireJSON[domain.Run](t, request(api, "GET", runPath+publicRun, "alice", nil), 200)
	if run.BoardID != visible.ID || run.Status != domain.RunBlocked || len(run.Snapshot.Cards) != 3 || len(run.Steps) != 3 || run.Deployments == nil ||
		run.Steps[0].Status != domain.StepMerged || run.Steps[1].Status != domain.StepConflict || run.Steps[2].Status != domain.StepPending ||
		!slices.Equal(run.Steps[1].ConflictFiles, []string{"service.go"}) {
		t.Fatalf("run detail: %+v", run)
	}

	archivePath := boardPath + archived.ID + "/archives"
	archives := requireJSON[[]release.Archive](t, request(api, "GET", archivePath, "alice", nil), 200)
	if len(archives) != 1 || archives[0].ID != archiveID || len(archives[0].Cards) != 2 || archives[0].Cards[1].BranchRef != "refs/heads/ticket/PAY-123-api" ||
		archives[0].Cards[1].SHA != testSHA || archives[0].MainSHA != testCandidateSHA || archives[0].Approval.ActorID != "tester" || archives[0].Pipeline.ID != "1" {
		t.Fatalf("archive should keep published order and branch refs: %+v", archives)
	}
	seedPublishedRun(t, ctx, db, archived.ID, archives[0])
	archivedBoard := requireJSON[domain.Board](t, request(api, "GET", boardPath+archived.ID, "alice", nil), 200)
	if len(archivedBoard.Lists) != 3 {
		t.Fatalf("archived release appeared in active board: %+v", archivedBoard.Lists)
	}
	uat := archivedBoard.Environments[domain.EnvUAT]
	if uat.State != domain.EnvironmentConfirmed || uat.Current == nil || uat.Current.RunID != archives[0].RunID ||
		uat.Current.ArtifactID != archives[0].ArtifactID || uat.Current.Pipeline.ID != "1" {
		t.Fatalf("UAT current version for archived release: %+v", uat)
	}
	deployed := requireJSON[domain.Run](t, request(api, "GET", runPath+archives[0].RunID, "alice", nil), 200)
	if deployed.Status != domain.RunSucceeded || len(deployed.Deployments) != 1 || deployed.Deployments[0].Evidence == nil ||
		deployed.Deployments[0].Evidence.SHA != testCandidateSHA || deployed.Deployments[0].Evidence.Pipeline.ID != "1" {
		t.Fatalf("run deployment evidence: %+v", deployed)
	}
	if _, err := db.Pool().Exec(ctx, `UPDATE orchestration_environments SET state = 'unknown' WHERE board_id = $1 AND environment = 'UAT'`, archived.ID); err != nil {
		t.Fatal(err)
	}
	uncertain := requireJSON[domain.Board](t, request(api, "GET", boardPath+archived.ID, "alice", nil), 200).Environments[domain.EnvUAT]
	if uncertain.State != domain.EnvironmentUnknown || uncertain.Current != nil || uncertain.LastSuccessful == nil || uncertain.LastSuccessful.RunID != archives[0].RunID {
		t.Fatalf("unconfirmed UAT should keep the last successful record: %+v", uncertain)
	}

	ticketPath := workspacePath + visible.WorkspaceID + "/tickets/"
	entries := requireJSON[[]ticketEntry](t, request(api, "GET", ticketPath+"PAY-123", "alice", nil), 200)
	if len(entries) != 3 {
		t.Fatalf("expected only the three visible ticket branches, got %+v", entries)
	}
	conflict, waiting, published := entries[0], entries[1], entries[2]
	if conflict.BoardID != visible.ID || conflict.CardID != blocked || conflict.ListKind != domain.ListSIT ||
		conflict.RunID != publicRun || conflict.StepStatus != domain.StepConflict || conflict.FailedStep == nil || conflict.FailedStep.CardID != blocked ||
		!slices.Equal(conflict.Archives, []archiveReference{{ID: newerArchive, ReleaseKey: "20261206"}, {ID: olderArchive, ReleaseKey: "20261205"}}) ||
		waiting.CardID != pending || waiting.StepStatus != domain.StepPending || waiting.Archives == nil || len(waiting.Archives) != 0 ||
		published.BoardID != archived.ID || published.BranchRef != conflict.BranchRef || published.CardID != "" ||
		published.Assignments == nil || len(published.Assignments) != 0 ||
		!slices.Equal(published.Archives, []archiveReference{{ID: archiveID, ReleaseKey: "20261205"}}) {
		t.Fatalf("ticket entries: %+v", entries)
	}
	privateOnly := request(api, "GET", ticketPath+"PAY-177", "alice", nil)
	notFound := request(api, "GET", ticketPath+"PAY-999", "alice", nil)
	if entries := requireJSON[[]ticketEntry](t, privateOnly, 200); entries == nil || len(entries) != 0 || privateOnly.Body.String() != notFound.Body.String() {
		t.Fatalf("private ticket and missing ticket differed: %s vs %s", privateOnly.Body, notFound.Body)
	}

	for _, denied := range []string{
		boardPath + unreadable.ID,
		boardPath + unreadable.ID + "/runs",
		boardPath + unreadable.ID + "/archives",
		boardPath + outside.ID,
		boardPath + outside.ID + "/archives",
		runPath + hiddenRun,
		runPath + foreignRun,
		workspacePath + outside.WorkspaceID + "/tickets/PAY-123",
	} {
		requireJSON[map[string]string](t, request(api, "GET", denied, "alice", nil), 404)
	}
	requireJSON[map[string]string](t, request(api, "GET", boardPath+visible.ID, "", nil), 401)
	missingRun := request(api, "GET", runPath+"missing", "alice", nil)
	requireJSON[map[string]string](t, missingRun, 404)
	if deniedRun := request(api, "GET", runPath+foreignRun, "alice", nil); missingRun.Body.String() != deniedRun.Body.String() {
		t.Fatalf("missing run and unauthorized run differed: %s vs %s", missingRun.Body, deniedRun.Body)
	}
	requireJSON[map[string]string](t, request(api, "POST", boardPath+unreadable.ID+"/releases", "alice", map[string]string{"releaseKey": "denied"}), 404)
	requireJSON[map[string]string](t, request(api, "PATCH", boardPath+visible.ID+"/cards/"+blocked, "observer", domain.MoveCard{
		ExpectedRevision: snapshot.Revision, DestinationListID: visible.Dev,
	}), 403)
	requireJSON[map[string]string](t, request(api, "PATCH", boardPath+visible.ID+"/cards/"+blocked, "alice", domain.MoveCard{
		ExpectedRevision: snapshot.Revision, DestinationListID: outside.Dev,
	}), 404)
	requireJSON[map[string]string](t, request(api, "PATCH", boardPath+visible.ID+"/cards/"+foreignCard, "alice", domain.MoveCard{
		ExpectedRevision: snapshot.Revision, DestinationListID: visible.Dev,
	}), 404)
}

type testIdentity struct{}

func (testIdentity) Authenticate(r *http.Request) (domain.Subject, error) {
	actor := r.Header.Get("X-Test-Actor")
	if actor == "" {
		return domain.Subject{}, errors.New("missing test identity")
	}
	return domain.Subject{ID: actor}, nil
}

type testAuthorization struct {
	workspaceID string
	checkMove   func(context.Context, provider.CardMoveScope) (bool, error)
}

func (a testAuthorization) IsWorkspaceMember(_ context.Context, _ domain.Subject, workspaceID string) (bool, error) {
	return workspaceID == a.workspaceID, nil
}

func (testAuthorization) CanReadRepository(_ context.Context, _ domain.Subject, _ string, repo domain.RepositoryID) (bool, error) {
	return repo.ProjectID != "102", nil
}

func (a testAuthorization) CanMoveCard(ctx context.Context, subject domain.Subject, scope provider.CardMoveScope) (bool, error) {
	if a.checkMove != nil {
		return a.checkMove(ctx, scope)
	}
	return subject.ID != "observer", nil
}

func testAPI(t *testing.T, db *store.Store, policy testAuthorization) http.Handler {
	t.Helper()
	srv, err := server.New(db, server.Options{Identity: testIdentity{}, Authorization: policy})
	if err != nil {
		t.Fatal(err)
	}
	Register(srv, db)
	return srv
}

func request(api http.Handler, method, path, actor string, value any) *httptest.ResponseRecorder {
	var body io.Reader
	if value != nil {
		data, err := json.Marshal(value)
		if err != nil {
			panic(err)
		}
		body = bytes.NewReader(data)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, method, path, body)
	r.Header.Set("X-Test-Actor", actor)
	response := httptest.NewRecorder()
	api.ServeHTTP(response, r)
	return response
}

func requireJSON[T any](t *testing.T, response *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if response.Code != status {
		t.Fatalf("HTTP %d, expected %d: %s", response.Code, status, response.Body)
	}
	var value T
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatalf("invalid response: %s (%v)", response.Body, err)
	}
	return value
}

func assertCardOrder(t *testing.T, board domain.Board, listID string, want ...string) {
	t.Helper()
	for _, list := range board.Lists {
		if list.ID == listID {
			ids := make([]string, 0, len(list.Cards))
			for _, card := range list.Cards {
				ids = append(ids, card.ID)
			}
			if list.Cards == nil || !slices.Equal(ids, want) {
				t.Fatalf("card order in %s: %v, expected %v", listID, ids, want)
			}
			return
		}
	}
	t.Fatalf("missing board list %s", listID)
}

func assertQueue(t *testing.T, board domain.Board, env domain.Environment, listID string, revision domain.Revision) {
	t.Helper()
	queue := board.Environments[env].Queue
	if len(queue) != 1 || queue[0].ListID != listID || queue[0].ListRevision != revision || queue[0].ReadyAt.IsZero() {
		t.Fatalf("%s queue: %+v, expected %s at revision %d", env, queue, listID, revision)
	}
}

func testStore(t *testing.T) (context.Context, *store.Store) {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(context.Background()) })
	schema := fmt.Sprintf("board_test_%d", time.Now().UnixNano())
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema+",public")
	parsed.RawQuery = query.Encode()
	db, err := store.Open(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx, db
}

const (
	testSHA          = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testCandidateSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

type testBoard struct {
	store.Board
	Local string
	Dev   string
	Sit   string
}

func seedBoard(t *testing.T, ctx context.Context, db *store.Store, workspaceID, projectID string) testBoard {
	t.Helper()
	if workspaceID == "" {
		workspace, err := db.CreateWorkspace(ctx, "workspace-"+projectID)
		if err != nil {
			t.Fatal(err)
		}
		workspaceID = workspace.ID
	}
	repo := "group/project-" + projectID
	board, err := db.CreateBoard(ctx, workspaceID, repo, store.GitLabBinding{
		BaseURL: "https://gitlab.example.test", ProjectID: projectID, ProjectPath: repo, CredentialRef: "env:HUSKY_TEST_GITLAB_TOKEN",
	}, store.SettingsPatch{})
	if err != nil {
		t.Fatal(err)
	}
	return testBoard{
		Board: board,
		Local: seedString(t, db.Pool().QueryRow(ctx, `SELECT id FROM board_lists WHERE board_id = $1 AND kind = 'local'`, board.ID)),
		Dev:   seedString(t, db.Pool().QueryRow(ctx, `SELECT id FROM board_lists WHERE board_id = $1 AND kind = 'dev'`, board.ID)),
		Sit:   seedString(t, db.Pool().QueryRow(ctx, `SELECT id FROM board_lists WHERE board_id = $1 AND kind = 'sit'`, board.ID)),
	}
}

func seedCard(t *testing.T, ctx context.Context, db *store.Store, boardID, listID, branch string, position int) string {
	t.Helper()
	key := branch[:strings.LastIndexByte(branch, '-')]
	return seedString(t, db.Pool().QueryRow(ctx, `
		INSERT INTO cards (board_id, list_id, branch_ref, ticket_key, sha, position)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id
	`, boardID, listID, "refs/heads/ticket/"+branch, key, testSHA, position))
}

func seedBlockedRun(t *testing.T, ctx context.Context, db *store.Store, boardID, listID string, env domain.Environment, cards ...string) string {
	t.Helper()
	snapshot := domain.RunSnapshot{ListRevision: 1, BaseSHA: testSHA}
	for _, id := range cards {
		card := domain.CardSnapshot{CardID: id}
		if err := db.Pool().QueryRow(ctx, `SELECT branch_ref, ticket_key, sha, branch_present FROM cards WHERE id = $1`, id).
			Scan(&card.BranchRef, &card.TicketKey, &card.SHA, &card.BranchPresent); err != nil {
			t.Fatal(err)
		}
		snapshot.Cards = append(snapshot.Cards, card)
	}
	runID := seedString(t, db.Pool().QueryRow(ctx, `SELECT gen_random_uuid()`))
	if _, err := db.Pool().Exec(ctx, `
		INSERT INTO orchestration_runs (id, board_id, list_id, environment, created_at, snapshot, base_ref, preview_ref, status)
		VALUES ($1, $2, $3, $4, now(), $5, 'refs/heads/main', $6, 'blocked')
	`, runID, boardID, listID, env, snapshot, "refs/heads/preview/"+strings.ToLower(string(env))+"/"+runID); err != nil {
		t.Fatal(err)
	}
	blockedAt := min(1, len(cards)-1)
	for i, id := range cards {
		status := domain.StepPending
		result := ""
		files := []string{}
		switch {
		case i < blockedAt:
			status, result = domain.StepMerged, testCandidateSHA
		case i == blockedAt:
			status, files = domain.StepConflict, []string{"service.go"}
		}
		if _, err := db.Pool().Exec(ctx, `
			INSERT INTO orchestration_merge_steps (run_id, ordinal, kind, card_id, input_sha, status, result_sha, conflict_files)
			VALUES ($1, $2, 'card', $3, $4, $5, $6, $7)
		`, runID, i, id, testSHA, status, result, files); err != nil {
			t.Fatal(err)
		}
	}
	return runID
}

func seedArchive(t *testing.T, ctx context.Context, db *store.Store, board testBoard, branch, key string, at time.Time) string {
	t.Helper()
	const artifact = "build-1"
	listID := seedString(t, db.Pool().QueryRow(ctx, `
		INSERT INTO board_lists (board_id, kind, position, release_key, archived_at)
		SELECT $1, 'release', max(position) + 1, $2, $3 FROM board_lists WHERE board_id = $1
		RETURNING id
	`, board.ID, key, at))
	runID := seedString(t, db.Pool().QueryRow(ctx, `SELECT gen_random_uuid()`))
	evidence := domain.DeploymentEvidence{
		Environment: domain.EnvUAT, SHA: testCandidateSHA, ArtifactID: artifact, DeploymentID: "2", DeployedAt: at,
		Pipeline: domain.Pipeline{ID: "1", URL: "https://gitlab.example.test/pipelines/1"},
	}
	approval := release.Approval{
		BoardID: board.ID, ReleaseListID: listID, ReleaseKey: key, RunID: runID, SHA: testCandidateSHA, ArtifactID: artifact,
		ActorID: "tester", ApprovedAt: at,
	}
	approval.ID = seedString(t, db.Pool().QueryRow(ctx, `
		INSERT INTO release_approvals (board_id, list_id, release_key, run_id, candidate_sha, artifact_id, actor_id, approved_at, uat_deployment)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id
	`, board.ID, listID, key, runID, approval.SHA, artifact, approval.ActorID, at, evidence))
	id := seedString(t, db.Pool().QueryRow(ctx, `
		INSERT INTO release_publish_jobs (board_id, list_id, approval_id, run_id, artifact_id, requested_by, candidate, phase, main_sha)
		VALUES ($1, $2, $3, $4, $5, 'publisher', '{}', 'complete', $6) RETURNING id
	`, board.ID, listID, approval.ID, runID, artifact, testCandidateSHA))
	archive := release.Archive{
		ID: id, ListID: listID, RunID: runID, ReleaseKey: key, BaseSHA: testSHA, CandidateSHA: testCandidateSHA,
		MainSHA: testCandidateSHA, ArtifactID: artifact, Approval: approval, PublishedBy: "publisher", PublishedAt: at,
		UATDeployment: evidence, Pipeline: evidence.Pipeline, DeploymentID: evidence.DeploymentID,
		Cards: []domain.CardSnapshot{
			{CardID: seedString(t, db.Pool().QueryRow(ctx, `SELECT gen_random_uuid()`)), BranchRef: "refs/heads/ticket/PAY-132-api", TicketKey: "PAY-132", SHA: testSHA, BranchPresent: true},
			{CardID: seedString(t, db.Pool().QueryRow(ctx, `SELECT gen_random_uuid()`)), BranchRef: "refs/heads/ticket/" + branch, TicketKey: "PAY-123", SHA: testSHA, BranchPresent: true},
		},
	}
	if _, err := db.Pool().Exec(ctx, `
		INSERT INTO release_archives (id, board_id, list_id, published_at, snapshot) VALUES ($1, $2, $3, $4, $5)
	`, id, board.ID, listID, at, archive); err != nil {
		t.Fatal(err)
	}
	return id
}

func seedPublishedRun(t *testing.T, ctx context.Context, db *store.Store, boardID string, archive release.Archive) {
	t.Helper()
	err := pgx.BeginFunc(ctx, db.Pool(), func(tx pgx.Tx) error {
		snapshot := domain.RunSnapshot{ListRevision: 1, BaseSHA: archive.BaseSHA, Cards: archive.Cards}
		previewRef := "refs/heads/preview/release/" + archive.ReleaseKey + "/" + archive.RunID
		if _, err := tx.Exec(ctx, `
			INSERT INTO orchestration_runs (id, board_id, list_id, release_key, environment, created_at, snapshot, base_ref, preview_ref, candidate_sha, status)
			VALUES ($1, $2, $3, $4, 'UAT', $5, $6, 'refs/heads/main', $7, $8, 'succeeded')
		`, archive.RunID, boardID, archive.ListID, archive.ReleaseKey, archive.PublishedAt, snapshot, previewRef, archive.CandidateSHA); err != nil {
			return err
		}
		operation := "test-operation-" + archive.RunID
		if _, err := tx.Exec(ctx, `
			INSERT INTO orchestration_dispatches (operation_id, board_id, run_id, candidate_ref, candidate_sha, environment, target_environment)
			VALUES ($1, $2, $3, $4, $5, 'UAT', 'UAT')
		`, operation, boardID, archive.RunID, previewRef, archive.CandidateSHA); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO orchestration_deployments (operation_id, status, started_at, finished_at, pipeline_id, pipeline_url, deployment_id, evidence)
			VALUES ($1, 'succeeded', $2, $2, $3, $4, $5, $6)
		`, operation, archive.PublishedAt, archive.Pipeline.ID, archive.Pipeline.URL, archive.DeploymentID, archive.UATDeployment); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO orchestration_environments (board_id, environment, state, current_operation_id, last_success_operation_id, observed_target, observation_at)
			VALUES ($1, 'UAT', 'confirmed', $2, $2, 'UAT', NULL)
		`, boardID, operation)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func seedString(t *testing.T, row pgx.Row) string {
	t.Helper()
	var result string
	if err := row.Scan(&result); err != nil {
		t.Fatal(err)
	}
	return result
}
