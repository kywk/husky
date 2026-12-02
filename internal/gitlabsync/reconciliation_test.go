package gitlabsync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

func TestScanBranchSelection(t *testing.T) {
	rules := branchRules{base: "ticket/base", globs: []string{"work/*"}, managed: map[string]bool{"refs/heads/work/published": true}}
	for _, tc := range []struct {
		ref     string
		tracked bool
		want    bool
	}{
		{"refs/heads/work/OPS-1", false, true},
		{"refs/heads/ticket/OPS-1", true, true},
		{"refs/heads/ticket/OPS-1", false, false},
		{"refs/heads/ticket/base", true, false},
		{"refs/heads/husky/dev", true, false},
		{"refs/heads/preview/dev/run", true, false},
		{"refs/heads/work/published", true, false},
		{"refs/heads/work/published", false, false},
	} {
		if got := rules.verifies(tc.ref, tc.tracked); got != tc.want {
			t.Errorf("verify %s (tracked=%t) = %t, want %t", tc.ref, tc.tracked, got, tc.want)
		}
	}
}

func TestTrackedBranchesSurviveGlobChange(t *testing.T) {
	ctx, db := syncDatabase(t)
	binding := addBoard(t, ctx, db, "1", store.SettingsPatch{})
	board, repo := binding.Board.ID, binding.Board.Repository.RepositoryID
	const (
		tracked        = "refs/heads/ticket/OPS-1"
		archived       = "refs/heads/ticket/OPS-2"
		base           = "ticket/OPS-base"
		baseRef        = "refs/heads/" + base
		oldGlobOnly    = "refs/heads/ticket/OPS-3"
		discovered     = "refs/heads/work/OPS-4"
		retiredSuccess = "refs/heads/work/published"
	)
	sha, newer := strings.Repeat("a", 40), strings.Repeat("b", 40)
	refs := map[string]string{tracked: sha, archived: sha, baseRef: sha}
	remote := &branchProvider{refs: map[domain.RepositoryID]map[string]string{repo: refs}}
	worker := NewWorker(db, remote, nil)
	runSync(t, ctx, worker)
	execSync(t, ctx, db, `UPDATE cards SET list_id=(SELECT id FROM board_lists WHERE board_id=$1 AND kind='dev'), position=0
		WHERE board_id=$1 AND branch_ref=$2`, board, tracked)
	execSync(t, ctx, db, `UPDATE cards SET archived_at=now() WHERE board_id=$1 AND branch_ref=$2`, board, archived)

	// An earlier deployment used a ref that matches the new ticket glob.
	execSync(t, ctx, db, `UPDATE deployment_line_configs SET topology=jsonb_set(topology, '{targets,0,successBranch}', '"work/published"')
		WHERE board_id=$1`, board)
	execSync(t, ctx, db, `INSERT INTO orchestration_runs (board_id, list_id, environment, created_at, snapshot, base_ref, preview_ref, status)
		SELECT board_id, id, 'DEV', now(), '{}', 'refs/heads/main', 'refs/heads/preview/dev/retired', 'succeeded'
		FROM board_lists WHERE board_id=$1 AND kind='dev'`, board)
	execSync(t, ctx, db, `UPDATE deployment_line_configs SET topology=topology #- '{targets,0,successBranch}' WHERE board_id=$1`, board)
	forceDueGitLabScan(t, ctx, db, board)
	old, err := db.ClaimGitLabSync(ctx, binding, false, time.Minute)
	if err != nil || old == nil {
		t.Fatalf("claim old scan: %v", err)
	}
	if err := db.SaveGitLabScanPage(ctx, old, provider.BranchPage{NextCursor: "old-cursor"}); err != nil {
		t.Fatal(err)
	}
	glob, baseBranch := "work/*", base
	if _, err := db.UpdateBoardSettings(ctx, board, store.SettingsPatch{BaseBranch: &baseBranch, TicketBranchPattern: &glob}); err != nil {
		t.Fatal(err)
	}
	if work, err := db.ClaimGitLabSync(ctx, binding, false, time.Minute); work != nil || err != nil {
		t.Fatalf("settings change bypassed the active lease: %v, %v", work, err)
	}
	err = db.SaveGitLabScanPage(ctx, old, provider.BranchPage{})
	if err == nil || !strings.Contains(err.Error(), "branch rules changed") {
		t.Fatalf("old scan wrote after settings changed: %v", err)
	}
	if err := db.FailGitLabSync(ctx, *old, err); err != nil {
		t.Fatal(err)
	}
	refs[baseRef], refs[archived], refs[oldGlobOnly], refs[discovered], refs[retiredSuccess] = newer, newer, newer, newer, newer
	refs["refs/heads/husky/dev"], refs["refs/heads/preview/dev/retired"] = newer, newer
	runSync(t, ctx, worker) // The settings change schedules a scan immediately.
	checkCount(t, ctx, db, 4, `SELECT count(*) FROM cards WHERE board_id=$1`, board)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2 AND ticket_key='OPS-4'`, board, discovered)

	srv, err := server.New(db, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(srv, db, NewClient(db, nil))
	push := func(ref, delivery string) {
		t.Helper()
		postHook(t, srv, binding.Connection.ID, "Push Hook", delivery, "sync-hook-secret",
			fmt.Sprintf(`{"object_kind":"push","project_id":1,"ref":%q}`, ref), http.StatusNoContent)
	}
	refs[tracked] = newer
	push(tracked, "update-active")
	runSync(t, ctx, worker)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM rebuild_intents WHERE board_id=$1`, board)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE branch_ref=$1 AND sha=$2 AND branch_present`, tracked, newer)
	delete(refs, tracked)
	push(tracked, "delete-active")
	runSync(t, ctx, worker)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE branch_ref=$1 AND sha=$2 AND NOT branch_present`, tracked, newer)

	for i, ref := range []string{baseRef, archived, oldGlobOnly, retiredSuccess, "refs/heads/husky/dev", "refs/heads/preview/dev/retired"} {
		push(ref, fmt.Sprintf("excluded-%d", i))
	}
	for range 3 { // The base, archived and out-of-glob pushes are consumed without modifying cards.
		runSync(t, ctx, worker)
	}
	if worked, err := worker.runNext(ctx); worked || err != nil {
		t.Fatalf("unexpected due work after excluded pushes: %t, %v", worked, err)
	}
	checkCount(t, ctx, db, 2, `SELECT count(*) FROM cards WHERE branch_ref=ANY($1) AND sha=$2`, []string{baseRef, archived}, sha)
	checkCount(t, ctx, db, 4, `SELECT count(*) FROM cards WHERE board_id=$1`, board)

	refs[tracked] = sha
	forceDueGitLabScan(t, ctx, db, board)
	runSync(t, ctx, worker)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE branch_ref=$1 AND sha=$2 AND branch_present`, tracked, sha)
	refs[tracked] = newer
	forceDueGitLabScan(t, ctx, db, board)
	runSync(t, ctx, worker)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE branch_ref=$1 AND sha=$2 AND branch_present`, tracked, newer)
	delete(refs, tracked)
	forceDueGitLabScan(t, ctx, db, board)
	runSync(t, ctx, worker)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE branch_ref=$1 AND sha=$2 AND NOT branch_present`, tracked, newer)
}

func TestAdditionalBranchRulesRescheduleScan(t *testing.T) {
	ctx, db := syncDatabase(t)
	binding := addBoard(t, ctx, db, "1", store.SettingsPatch{})
	board, repo := binding.Board.ID, binding.Board.Repository.RepositoryID
	const hotfix = "refs/heads/hotfix/OPS-55"
	remote := &branchProvider{refs: map[domain.RepositoryID]map[string]string{
		repo: {hotfix: strings.Repeat("a", 40)},
	}}
	worker := NewWorker(db, remote, nil)
	runSync(t, ctx, worker)
	checkCount(t, ctx, db, 0, `SELECT count(*) FROM cards WHERE board_id=$1`, board)
	forceDueGitLabScan(t, ctx, db, board)
	old, err := db.ClaimGitLabSync(ctx, binding, false, time.Minute)
	if err != nil || old == nil {
		t.Fatalf("claim initial rules: %v", err)
	}
	var revision domain.Revision
	if err := db.Pool().QueryRow(ctx, `SELECT lines_revision FROM boards WHERE id=$1`, board).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpdateBoardSettings(ctx, board, store.SettingsPatch{TicketBranchPatterns: []string{"ticket/*", "hotfix/*"}}); err != nil {
		t.Fatal(err)
	}
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM boards WHERE id=$1 AND lines_revision=$2`, board, revision+1)
	if err = db.SaveGitLabScanPage(ctx, old, provider.BranchPage{}); err == nil || !strings.Contains(err.Error(), "branch rules changed") {
		t.Fatalf("scan was not invalidated by an added rule: %v", err)
	}
	if err := db.FailGitLabSync(ctx, *old, err); err != nil {
		t.Fatal(err)
	}
	runSync(t, ctx, worker)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1 AND branch_ref=$2 AND ticket_key='OPS-55'`, board, hotfix)
}

func TestGitLabScanResumesVerifiedProgress(t *testing.T) {
	ctx, db := syncDatabase(t)
	binding := addBoard(t, ctx, db, "1", store.SettingsPatch{})
	board, repo := binding.Board.ID, binding.Board.Repository.RepositoryID
	const gone, changed = "refs/heads/ticket/AA-1", "refs/heads/ticket/BB-2"
	const unknown, later = "refs/heads/ticket/CC-3", "refs/heads/ticket/DD-4"
	sha, newer := strings.Repeat("a", 40), strings.Repeat("b", 40)
	refs := map[string]string{gone: sha, changed: sha, unknown: sha}
	remote := &branchProvider{refs: map[domain.RepositoryID]map[string]string{repo: refs}}
	runSync(t, ctx, NewWorker(db, remote, nil))
	before, err := db.GitLabSyncStatus(ctx, board)
	if err != nil || before.LastSuccessfulScanAt == nil {
		t.Fatalf("initial scan: %+v: %v", before, err)
	}
	delete(refs, gone)
	refs[changed], refs[later] = newer, newer
	var cursors, lookups []string
	remote.list = func(_ context.Context, _ domain.RepositoryID, cursor string) (provider.BranchPage, error) {
		cursors = append(cursors, cursor)
		if cursor == "" {
			return provider.BranchPage{NextCursor: "second", Branches: []provider.Branch{{Ref: changed, SHA: newer}}}, nil
		}
		return provider.BranchPage{Branches: []provider.Branch{{Ref: later, SHA: newer}}}, nil
	}
	blockLookup := true
	remote.lookup = func(ctx context.Context, _ domain.RepositoryID, ref string) (string, bool, error) {
		lookups = append(lookups, ref)
		if ref == unknown && blockLookup {
			<-ctx.Done()
			return "", false, ctx.Err()
		}
		sha, present := refs[ref]
		return sha, present, nil
	}
	forceDueGitLabScan(t, ctx, db, board)
	worker := NewWorker(db, remote, nil)
	worker.scanLimit = 1
	runSync(t, ctx, worker)
	if !slices.Equal(cursors, []string{""}) || len(lookups) != 0 {
		t.Fatalf("first page verified before full pagination: cursors %q, lookups %q", cursors, lookups)
	}
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE branch_ref=$1 AND branch_present`, gone)

	worker = NewWorker(db, remote, nil) // Resume in a new worker after the first page.
	worker.timeout = time.Second
	if err := worker.RunOnce(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected an incomplete scan with a lookup timeout: %v", err)
	}
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE branch_ref=$1 AND NOT branch_present AND sha=$2`, gone, sha)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE branch_ref=$1 AND branch_present AND sha=$2`, changed, newer)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE branch_ref=$1 AND branch_present AND sha=$2`, unknown, sha)
	status, err := db.GitLabSyncStatus(ctx, board)
	if err != nil || status.ScanError == "" || status.LastSuccessfulScanAt == nil || !status.LastSuccessfulScanAt.Equal(*before.LastSuccessfulScanAt) {
		t.Fatalf("lookup timeout advanced successful scan: %+v, %v", status, err)
	}

	worker = NewWorker(db, remote, nil)
	forceDueGitLabScan(t, ctx, db, board)
	runSync(t, ctx, worker) // The later ref advances while the unknown lookup is in backoff.
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE branch_ref=$1 AND branch_present`, later)
	checkCount(t, ctx, db, 1, `SELECT count(*) FROM gitlab_scan_branches WHERE board_id=$1 AND branch_ref=$2`, board, unknown)
	blockLookup = false
	execSync(t, ctx, db, `UPDATE gitlab_scan_branches SET verify_at=clock_timestamp() WHERE board_id=$1 AND branch_ref=$2`, board, unknown)
	forceDueGitLabScan(t, ctx, db, board)
	runSync(t, ctx, worker)
	status, err = db.GitLabSyncStatus(ctx, board)
	if err != nil || status.ScanError != "" || status.LastSuccessfulScanAt == nil || !status.LastSuccessfulScanAt.After(*before.LastSuccessfulScanAt) {
		t.Fatalf("resumed scan did not finish: %+v, %v", status, err)
	}
	if !slices.Equal(cursors, []string{"", "second"}) || !slices.Equal(lookups, []string{gone, changed, unknown, later, unknown}) {
		t.Fatalf("scan retried verified work: cursors %q, lookups %q", cursors, lookups)
	}
}

func TestGitLabWorkerReusesFreeSlotsWhileBoardsAreSlow(t *testing.T) {
	ctx, db := syncDatabase(t)
	const dueBoards = parallelBoards + 2
	slow := make(map[domain.RepositoryID]bool)
	for i := range dueBoards + 1 {
		binding := addBoard(t, ctx, db, fmt.Sprint(i+1), store.SettingsPatch{})
		if i == dueBoards {
			execSync(t, ctx, db, `UPDATE gitlab_sync_state SET next_scan_at=now()+interval '1 day' WHERE board_id=$1`, binding.Board.ID)
			continue
		}
		execSync(t, ctx, db, `UPDATE gitlab_sync_state SET next_scan_at=now()-make_interval(secs => $2) WHERE board_id=$1`, binding.Board.ID, float64(dueBoards-i))
		slow[binding.Board.Repository.RepositoryID] = i < parallelBoards-1
	}
	started := make(chan domain.RepositoryID, dueBoards+1)
	finishFast := make(chan struct{}, dueBoards)
	var concurrent atomic.Int32
	var exceededLimit atomic.Bool
	remote := &branchProvider{list: func(ctx context.Context, repo domain.RepositoryID, _ string) (provider.BranchPage, error) {
		if concurrent.Add(1) > parallelBoards {
			exceededLimit.Store(true)
		}
		defer concurrent.Add(-1)
		started <- repo
		if slow[repo] {
			<-ctx.Done()
			return provider.BranchPage{}, ctx.Err()
		}
		select {
		case <-finishFast:
			return provider.BranchPage{}, nil
		case <-ctx.Done():
			return provider.BranchPage{}, ctx.Err()
		}
	}}
	worker := NewWorker(db, remote, nil)
	workerCtx, cancel := context.WithCancel(ctx)
	finished := make(chan error, 1)
	go func() { finished <- worker.Run(workerCtx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-finished; err != nil {
			t.Error(err)
		}
	})
	seen := make(map[domain.RepositoryID]bool)
	deadline := time.After(8 * time.Second)
	for i := range dueBoards {
		select {
		case repo := <-started:
			if _, due := slow[repo]; !due || seen[repo] {
				t.Fatalf("provider called for idle or already leased board %s", repo.ProjectID)
			}
			seen[repo] = true
		case <-deadline:
			t.Fatalf("only %d of %d due boards started while slow boards were leased", len(seen), dueBoards)
		}
		if i+1 >= parallelBoards && i+1 < dueBoards {
			finishFast <- struct{}{}
		}
	}
	if concurrent.Load() < parallelBoards-1 || exceededLimit.Load() {
		t.Fatal("worker did not preserve the concurrency limit while processing other due boards")
	}
}

func forceDueGitLabScan(t *testing.T, ctx context.Context, db *store.Store, board string) {
	t.Helper()
	execSync(t, ctx, db, `UPDATE gitlab_sync_state SET next_scan_at=clock_timestamp() WHERE board_id=$1`, board)
}
