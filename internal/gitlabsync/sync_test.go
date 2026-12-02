package gitlabsync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

type branchProvider struct {
	provider.Repository
	refs   map[domain.RepositoryID]map[string]string
	list   func(context.Context, domain.RepositoryID, string) (provider.BranchPage, error)
	lookup func(context.Context, domain.RepositoryID, string) (string, bool, error)
}

func (p *branchProvider) ListBranches(ctx context.Context, repo domain.RepositoryID, cursor string) (provider.BranchPage, error) {
	if p.list != nil {
		return p.list(ctx, repo, cursor)
	}
	result := provider.BranchPage{}
	for ref, sha := range p.refs[repo] {
		result.Branches = append(result.Branches, provider.Branch{Ref: ref, SHA: sha})
	}
	return result, nil
}

func (p *branchProvider) LookupRef(ctx context.Context, repo domain.RepositoryID, ref string) (string, bool, error) {
	if p.lookup != nil {
		return p.lookup(ctx, repo, ref)
	}
	sha, found := p.refs[repo][ref]
	return sha, found, nil
}

func TestGitLabSyncPostgreSQL(t *testing.T) {
	ctx, db := syncDatabase(t)
	board := addBoard(t, ctx, db, "1", store.SettingsPatch{})
	key := `KEY_([0-9]+)`
	custom := addBoard(t, ctx, db, "2", store.SettingsPatch{TicketBranchPatterns: []string{"task/*", "fix/*"}, TicketKeyPattern: &key})
	repo, customRepo := board.Board.Repository.RepositoryID, custom.Board.Repository.RepositoryID
	const tracked = "refs/heads/ticket/PAY-42-api"
	const archived = "refs/heads/ticket/PAY-43-api"
	const customRef = "refs/heads/task/KEY_123"
	const customFix = "refs/heads/fix/KEY_456"
	const discovered = "refs/heads/ticket/no-key"
	sha, newer := strings.Repeat("a", 40), strings.Repeat("b", 40)
	remote := &branchProvider{refs: map[domain.RepositoryID]map[string]string{
		repo:       {tracked: sha, archived: sha, "refs/heads/husky/dev": newer},
		customRepo: {customRef: sha, customFix: sha, tracked: newer},
	}}
	worker := NewWorker(db, remote, nil)
	srv, err := server.New(db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: "sync-test-admin"})
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(srv, db, NewClient(db, nil))
	push := func(binding store.Binding, projectID, delivery, ref, token string, want int) {
		t.Helper()
		body := fmt.Sprintf(`{"object_kind":"push","project_id":%s,"ref":%q,"after":%q}`, projectID, ref, sha)
		postHook(t, srv, binding.Connection.ID, "Push Hook", delivery, token, body, want)
	}
	push(board, "1", "first", tracked, "wrong-token", http.StatusUnauthorized)
	push(board, "2", "first", customRef, "sync-hook-secret", http.StatusUnauthorized)
	push(board, "1", "managed", "refs/heads/husky/dev", "sync-hook-secret", http.StatusNoContent)
	for range 2 {
		push(board, "1", "first", tracked, "sync-hook-secret", http.StatusNoContent)
	}
	push(custom, "2", "first", customRef, "sync-hook-secret", http.StatusNoContent)
	checkCount(t, ctx, db, 2, `SELECT count(*) FROM gitlab_event_inbox`)
	for range 4 {
		runSync(t, ctx, worker) // Two scans and two inbox events across the boards.
	}
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2 AND ticket_key='PAY-42' AND branch_present`, board.Board.ID, tracked)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2 AND ticket_key='123'`, custom.Board.ID, customRef)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2 AND ticket_key='456'`, custom.Board.ID, customFix)
	checkCount(t, ctx, db, 2, `SELECT count(*) FROM cards WHERE board_id=$1`, custom.Board.ID)
	checkCount(t, ctx, db, 0, `SELECT count(*) FROM rebuild_intents`)

	execSync(t, ctx, db, `UPDATE cards SET list_id=(SELECT id FROM board_lists WHERE board_id=$1 AND kind='dev'), position=0 WHERE board_id=$1 AND branch_ref=$2`, board.Board.ID, tracked)
	execSync(t, ctx, db, `UPDATE cards SET archived_at=now() WHERE board_id=$1 AND branch_ref=$2`, board.Board.ID, archived)
	remote.refs[repo][tracked] = newer
	remote.refs[repo][archived] = newer
	for _, id := range []string{"newer-push", "late-older-push"} {
		push(board, "1", id, tracked, "sync-hook-secret", http.StatusNoContent)
		runSync(t, ctx, worker)
	}
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2 AND sha=$3`, board.Board.ID, tracked, newer)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM rebuild_intents i JOIN board_lists l ON l.id=i.list_id WHERE l.board_id=$1 AND l.kind='dev' AND l.revision=i.target_revision AND l.revision=2`, board.Board.ID)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM rebuild_intents`)

	delete(remote.refs[repo], tracked)
	remote.refs[repo][discovered] = newer
	remote.list = func(_ context.Context, id domain.RepositoryID, cursor string) (provider.BranchPage, error) {
		if id != repo {
			return provider.BranchPage{Branches: []provider.Branch{{Ref: customRef, SHA: sha}, {Ref: customFix, SHA: sha}}}, nil
		}
		if cursor == "" {
			return provider.BranchPage{Branches: []provider.Branch{{Ref: discovered, SHA: newer}}, NextCursor: "second"}, nil
		}
		return provider.BranchPage{}, errors.New("simulated second page failure")
	}
	forceScan := func() {
		t.Helper()
		execSync(t, ctx, db, `UPDATE gitlab_sync_state SET next_scan_at=clock_timestamp() WHERE board_id=$1`, board.Board.ID)
	}
	forceScan()
	if err := worker.RunOnce(ctx); err == nil || !strings.Contains(err.Error(), "simulated second page failure") {
		t.Fatalf("partial scan: %v", err)
	}
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2 AND branch_present AND sha=$3`, board.Board.ID, tracked, newer)
	checkCount(t, ctx, db, 0, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2`, board.Board.ID, discovered)
	syncPath := "/api/v1/boards/" + board.Board.ID + "/sync"
	syncRequest := httptest.NewRequest(http.MethodGet, syncPath, nil)
	response := httptest.NewRecorder()
	srv.ServeHTTP(response, syncRequest)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous sync status = %d", response.Code)
	}
	syncRequest.Header.Set("Authorization", "Bearer sync-test-admin")
	response = httptest.NewRecorder()
	srv.ServeHTTP(response, syncRequest)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "simulated second page failure") {
		t.Fatalf("sync status %d %s", response.Code, response.Body)
	}

	remote.list = func(_ context.Context, id domain.RepositoryID, cursor string) (provider.BranchPage, error) {
		if id != repo || cursor != "second" {
			return provider.BranchPage{}, fmt.Errorf("expected to resume the second page, got %s %q", id.ProjectID, cursor)
		}
		return provider.BranchPage{Branches: []provider.Branch{{Ref: archived, SHA: newer}}}, nil
	}
	forceScan()
	runSync(t, ctx, worker)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2 AND NOT branch_present AND sha=$3`, board.Board.ID, tracked, newer)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2 AND archived_at IS NOT NULL AND sha=$3`, board.Board.ID, archived, sha)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2`, board.Board.ID, archived)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards c JOIN board_lists l ON l.id=c.list_id WHERE c.board_id=$1 AND c.branch_ref=$2 AND c.ticket_key='' AND l.kind='local'`, board.Board.ID, discovered)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM rebuild_intents i JOIN board_lists l ON l.id=i.list_id WHERE l.board_id=$1 AND l.kind='dev' AND l.revision=i.target_revision AND l.revision=3`, board.Board.ID)
	status, err := db.GitLabSyncStatus(ctx, board.Board.ID)
	if err != nil || status.ScanError != "" || status.LastSuccessfulScanAt == nil {
		t.Fatalf("recovered scan: %+v, error=%v", status, err)
	}

	remote.list = nil
	forceScan()
	old, err := db.ClaimGitLabSync(ctx, board, false, time.Minute)
	if err != nil || old == nil {
		t.Fatalf("claim: %+v, %v", old, err)
	}
	if duplicate, err := db.ClaimGitLabSync(ctx, board, false, time.Minute); err != nil || duplicate != nil {
		t.Fatalf("board leased twice: %+v, %v", duplicate, err)
	}
	execSync(t, ctx, db, `UPDATE gitlab_sync_state SET lease_until=now()-interval '1 second' WHERE board_id=$1`, board.Board.ID)
	runSync(t, ctx, worker)
	if err := db.FinishGitLabScan(ctx, *old, store.GitLabScanVerification{}); !errors.Is(err, store.ErrGitLabSyncLeaseLost) {
		t.Fatalf("stale worker wrote after recovery: %v", err)
	}
}

func TestPipelineWakeUsesInboxTransaction(t *testing.T) {
	ctx, db := syncDatabase(t)
	binding := addBoard(t, ctx, db, "1", store.SettingsPatch{})
	srv, err := server.New(db, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(srv, db, NewClient(db, nil))
	postHook(t, srv, binding.Connection.ID, "Pipeline Hook", "pipeline-event", "sync-hook-secret",
		`{"object_kind":"pipeline","project":{"id":1},"object_attributes":{"id":14}}`, http.StatusNoContent)
	remote := &branchProvider{}
	runSync(t, ctx, NewWorker(db, remote, nil))
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM gitlab_event_inbox WHERE processed_at IS NULL`)
	execSync(t, ctx, db, `CREATE TABLE test_pipeline_wakes (pipeline_id text PRIMARY KEY)`)
	failWake := true
	wake := func(ctx context.Context, tx pgx.Tx, repo domain.RepositoryID, pipelineID string) error {
		if repo != binding.Board.Repository.RepositoryID || pipelineID != "14" {
			return errors.New("incorrect pipeline wake identity")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO test_pipeline_wakes VALUES ($1)`, pipelineID); err != nil {
			return err
		}
		if failWake {
			return errors.New("simulated transaction failure")
		}
		return nil
	}
	worker := NewWorker(db, remote, wake)
	if err := worker.RunOnce(ctx); err == nil || !strings.Contains(err.Error(), "simulated transaction failure") {
		t.Fatalf("expected rollback: %v", err)
	}
	checkCount(t, ctx, db, 0, `SELECT count(*) FROM test_pipeline_wakes`)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM gitlab_event_inbox WHERE processed_at IS NULL AND attempts=1 AND next_attempt_at>now()`)
	execSync(t, ctx, db, `UPDATE gitlab_event_inbox SET next_attempt_at=now()`)
	failWake = false
	runSync(t, ctx, worker)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM test_pipeline_wakes WHERE pipeline_id='14'`)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM gitlab_event_inbox WHERE processed_at IS NOT NULL AND last_error=''`)
}

func syncDatabase(t *testing.T) (context.Context, *store.Store) {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL for GitLab sync integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	root, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(root.Close)
	schema := fmt.Sprintf("gitlab_sync_%d", time.Now().UnixNano())
	execSync(t, ctx, root, `CREATE SCHEMA `+pgx.Identifier{schema}.Sanitize())
	t.Cleanup(func() {
		execSync(t, context.Background(), root, `DROP SCHEMA `+pgx.Identifier{schema}.Sanitize()+` CASCADE`)
	})
	target, err := url.Parse(dsn)
	if err != nil || target.Scheme == "" {
		t.Fatal("HUSKY_TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	query := target.Query()
	query.Set("search_path", schema)
	target.RawQuery = query.Encode()
	db, err := store.Open(ctx, target.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUSKY_SYNC_TEST_WEBHOOK", "sync-hook-secret")
	return ctx, db
}

func addBoard(t *testing.T, ctx context.Context, db *store.Store, project string, settings store.SettingsPatch) store.Binding {
	t.Helper()
	workspace, err := db.CreateWorkspace(ctx, "Workspace "+project)
	if err != nil {
		t.Fatal(err)
	}
	board, err := db.CreateBoard(ctx, workspace.ID, "Board "+project, store.GitLabBinding{
		BaseURL: "https://gitlab.example", ProjectID: project, CredentialRef: "env:HUSKY_SYNC_TEST_TOKEN",
		WebhookSecretRef: "env:HUSKY_SYNC_TEST_WEBHOOK",
	}, settings)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := db.BindingByBoard(ctx, board.ID)
	if err != nil {
		t.Fatal(err)
	}
	return binding
}

func postHook(t *testing.T, srv *server.Server, connection, kind, id, token, body string, want int) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/hooks/gitlab/"+connection, strings.NewReader(body))
	request.Header.Set("X-Gitlab-Event", kind)
	request.Header.Set("X-Gitlab-Token", token)
	request.Header.Set("Idempotency-Key", id)
	response := httptest.NewRecorder()
	srv.ServeHTTP(response, request)
	if response.Code != want {
		t.Fatalf("webhook %s status = %d, want %d: %s", id, response.Code, want, response.Body)
	}
}

func runSync(t *testing.T, ctx context.Context, worker *Worker) {
	t.Helper()
	if worked, err := worker.runNext(ctx); err != nil || !worked {
		t.Fatalf("sync worked=%t: %v", worked, err)
	}
}

func execSync(t *testing.T, ctx context.Context, db *store.Store, sql string, args ...any) {
	t.Helper()
	if _, err := db.Pool().Exec(ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
}

func checkCount(t *testing.T, ctx context.Context, db *store.Store, want int, sql string, args ...any) {
	t.Helper()
	var count int
	if err := db.Pool().QueryRow(ctx, sql, args...).Scan(&count); err != nil || count != want {
		t.Fatalf("count = %d, want %d, error=%v for %s", count, want, err, sql)
	}
}
