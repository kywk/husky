package orchestration

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/store"
)

type fixture struct {
	t     *testing.T
	ctx   context.Context
	db    *store.Store
	store *Store
	board store.Board
	work  *Worker
	now   time.Time
	repo  *testRepository
	git   *testGit
	ci    *testCI
}

func testPostgres(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("HUSKY_TEST_DATABASE_URL is required for PostgreSQL integration")
	}
	ctx := t.Context()
	db, err := pgx.Connect(ctx, dsn)
	check(t, err)
	schema := fmt.Sprintf("orchestration_test_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	_, err = db.Exec(ctx, "CREATE SCHEMA "+quoted)
	check(t, err)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		defer db.Close(cleanup)
		if _, err := db.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	parsed, err := url.Parse(dsn)
	check(t, err)
	params := parsed.Query()
	params.Set("search_path", schema)
	parsed.RawQuery = params.Encode()
	foundation, err := store.Open(ctx, parsed.String())
	check(t, err)
	t.Cleanup(foundation.Close)
	check(t, foundation.Migrate(ctx))
	workspace, err := foundation.CreateWorkspace(ctx, "Orchestration")
	check(t, err)
	board, err := foundation.CreateBoard(ctx, workspace.ID, "Payments", store.GitLabBinding{
		BaseURL: "https://git.example.test", ProjectID: "42", CredentialRef: "env:T06_TEST_GITLAB_TOKEN",
	}, store.SettingsPatch{})
	check(t, err)
	f := &fixture{
		t: t, ctx: ctx, db: foundation, store: NewStore(foundation.Pool()), board: board,
		repo: &testRepository{refs: map[string]string{"refs/heads/main": sha("a")}},
		ci:   &testCI{}, now: time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC),
	}
	f.git = &testGit{repo: f.repo}
	f.work = f.worker()
	return f
}

func (f *fixture) worker() *Worker {
	return NewWorker(f.store, f.repo, f.git, f.ci, WorkerOptions{Clock: func() time.Time { return f.now }})
}

func (f *fixture) initializeEnvironments() {
	f.t.Helper()
	for range 3 {
		check(f.t, f.work.Observe(f.ctx))
	}
	for env, status := range f.environments() {
		if status.State != domain.EnvironmentEmpty {
			f.t.Fatalf("%s did not observe an empty target: %+v", env, status)
		}
	}
}

func (f *fixture) list(kind domain.ListKind) string {
	f.t.Helper()
	var id string
	check(f.t, f.db.Pool().QueryRow(f.ctx, "SELECT id::text FROM board_lists WHERE board_id=$1 AND kind=$2", f.board.ID, kind).Scan(&id))
	return id
}

func (f *fixture) release(key string, position int) string {
	f.t.Helper()
	var id string
	check(f.t, f.db.Pool().QueryRow(f.ctx, `
		INSERT INTO board_lists(board_id, kind, release_key, position) VALUES ($1,'release',$2,$3) RETURNING id::text
	`, f.board.ID, key, position).Scan(&id))
	return id
}

func (f *fixture) queue(list string, advanceRevision bool) {
	f.t.Helper()
	check(f.t, pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
		if err := lockBoard(f.ctx, tx, f.board.ID); err != nil {
			return err
		}
		if advanceRevision {
			if _, err := tx.Exec(f.ctx, "UPDATE board_lists SET revision=revision+1 WHERE id=$1", list); err != nil {
				return err
			}
		}
		return store.QueueRebuild(f.ctx, tx, f.board.ID, list, f.now)
	}))
}

func (f *fixture) card(list, key, commit string, position int) string {
	f.t.Helper()
	var id string
	check(f.t, f.db.Pool().QueryRow(f.ctx, `
		INSERT INTO cards(board_id,list_id,branch_ref,ticket_key,sha,position)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text
	`, f.board.ID, list, "refs/heads/ticket/"+key, key, commit, position).Scan(&id))
	return id
}

func (f *fixture) environments() map[domain.Environment]domain.EnvironmentStatus {
	f.t.Helper()
	env, err := f.store.Environments(f.ctx, f.board.ID)
	check(f.t, err)
	return env
}

func (f *fixture) runs() []domain.Run {
	f.t.Helper()
	runs, err := f.store.ListRuns(f.ctx, f.board.ID)
	check(f.t, err)
	return runs
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func sha(digit string) string { return strings.Repeat(digit, 40) }

type testRepository struct {
	provider.Repository
	refs map[string]string
}

func (r *testRepository) LookupRef(_ context.Context, _ domain.RepositoryID, ref string) (string, bool, error) {
	head, exists := r.refs[ref]
	return head, exists, nil
}

type testGit struct {
	provider.GitExecutor
	repo     *testRepository
	conflict string
}

func (g *testGit) Build(_ context.Context, _ domain.RepositoryID, ref string, snapshot domain.RunSnapshot,
	record func(domain.MergeStep) error) (string, error) {
	candidate := snapshot.BaseSHA
	for _, step := range initialSteps(snapshot) {
		if step.CardID != "" && step.CardID == g.conflict {
			step.Status, step.ConflictFiles = domain.StepConflict, []string{"second.txt"}
			return "", record(step)
		}
		step.Status, step.ResultSHA = domain.StepMerged, step.InputSHA
		if err := record(step); err != nil {
			return "", err
		}
		candidate = step.ResultSHA
	}
	g.repo.refs[ref] = candidate
	return candidate, nil
}

type testCI struct {
	provider.CI
}

func (*testCI) ObserveEnvironment(context.Context, domain.RepositoryID, domain.Environment) (*domain.DeploymentEvidence, error) {
	return nil, nil
}

func TestPostgresDebounceAndInheritedWaiting(t *testing.T) {
	f := testPostgres(t)
	dev, sit := f.list(domain.ListDEV), f.list(domain.ListSIT)
	for _, view := range f.environments() {
		if view.State != domain.EnvironmentUnknown || view.Queue == nil || len(view.Queue) != 0 {
			t.Fatalf("incorrect unobserved environment: %+v", view)
		}
	}
	f.initializeEnvironments()
	first := f.now
	f.queue(f.list(domain.ListLocal), false)
	f.queue(dev, true)
	f.queue(sit, true)
	f.now = first.Add(6 * time.Second)
	f.queue(sit, true)
	if queue := f.environments()[domain.EnvSIT].Queue; len(queue) != 1 || !queue[0].ReadyAt.Equal(first.Add(16*time.Second)) {
		t.Fatalf("debounce did not extend from last change: %+v", queue)
	}
	for _, second := range []int{15, 24, 33, 42, 51, 59} {
		f.now = first.Add(time.Duration(second) * time.Second)
		f.queue(sit, true)
		check(t, f.work.Schedule(f.ctx))
	}
	if len(f.runs()) != 0 {
		t.Fatal("UAT/SIT dependency or debounce was skipped")
	}
	env := f.environments()
	if len(env[domain.EnvSIT].Queue) != 1 || !env[domain.EnvSIT].Queue[0].ReadyAt.Equal(first.Add(time.Minute)) ||
		env[domain.EnvDEV].WaitingReason != "等待 SIT" {
		t.Fatalf("expected one SIT request capped at 60s and DEV waiting: %+v", env)
	}
	f.now = first.Add(time.Minute)
	check(t, f.work.Schedule(f.ctx))
	runs := f.runs()
	if len(runs) != 1 || runs[0].ListID != sit || runs[0].Snapshot.ListRevision != 9 ||
		runs[0].Snapshot.Upstream != nil || runs[0].Snapshot.Cards == nil {
		t.Fatalf("incorrect first snapshot: %+v", runs)
	}
	check(t, f.work.Schedule(f.ctx))
	if len(f.runs()) != 1 || len(f.environments()[domain.EnvDEV].Queue) != 1 {
		t.Fatal("DEV did not preserve its intent while SIT had an active run")
	}
}

func TestPostgresMergeReportAndExpiredLease(t *testing.T) {
	f := testPostgres(t)
	f.initializeEnvironments()
	sit, dev := f.list(domain.ListSIT), f.list(domain.ListDEV)
	first := f.card(sit, "PAY-1", sha("b"), 0)
	second := f.card(sit, "PAY-2", sha("c"), 1)
	third := f.card(sit, "PAY-3", sha("d"), 2)
	f.git.conflict = second
	f.queue(sit, true)
	f.queue(dev, true)
	f.now = f.now.Add(10 * time.Second)
	check(t, f.work.Schedule(f.ctx))
	old, err := f.store.claimRun(f.ctx, f.now, f.now.Add(time.Second))
	check(t, err)
	f.now = f.now.Add(time.Second)
	recovered, err := f.store.claimRun(f.ctx, f.now, f.now.Add(time.Minute))
	check(t, err)
	initial := initialSteps(old.snapshot)[0]
	initial.Status, initial.ResultSHA = domain.StepMerged, initial.InputSHA
	if err := f.store.recordStep(f.ctx, old, f.now, 0, initial); !errors.Is(err, errLeaseLost) {
		t.Fatalf("expired lease still accepted a report: %v", err)
	}
	check(t, f.worker().build(f.ctx, recovered))
	runs := f.runs()
	if len(runs) != 1 {
		t.Fatalf("unexpected runs: %+v", runs)
	}
	run := runs[0]
	if run.Status != domain.RunBlocked || len(run.Deployments) != 0 || len(run.Steps) != 3 ||
		run.Steps[0].CardID != first || run.Steps[0].Status != domain.StepMerged ||
		run.Steps[1].CardID != second || run.Steps[1].Status != domain.StepConflict ||
		len(run.Steps[1].ConflictFiles) != 1 || run.Steps[1].ConflictFiles[0] != "second.txt" ||
		run.Steps[2].CardID != third || run.Steps[2].Status != domain.StepPending {
		t.Fatalf("incorrect conflict report: %+v", run)
	}
	found, err := f.store.LatestCardRun(f.ctx, f.board.ID, second)
	check(t, err)
	if found.ID != run.ID {
		t.Fatalf("wrong latest card run: %+v", found)
	}
	var eventTarget, eventCard string
	var eventStep int
	check(t, f.db.Pool().QueryRow(f.ctx, `SELECT target_id, payload->>'cardId', (payload->>'stepOrdinal')::int
		FROM deployment_webhook_events WHERE run_id = $1 AND type = 'merge_failed'`, run.ID).
		Scan(&eventTarget, &eventCard, &eventStep))
	if eventTarget != "sit" || eventCard != second || eventStep != 1 {
		t.Fatalf("merge event points to %s/%s/%d, want sit/%s/1", eventTarget, eventCard, eventStep, second)
	}
	check(t, f.work.Schedule(f.ctx))
	if f.environments()[domain.EnvDEV].WaitingReason != "等待 SIT" || len(f.runs()) != 1 {
		t.Fatal("DEV inherited an unsuccessful SIT")
	}
}

func TestPostgresSupersedesOnlyTheClaimedRevision(t *testing.T) {
	f := testPostgres(t)
	f.initializeEnvironments()
	a, b := f.release("A", 3), f.release("B", 4)
	card := f.card(a, "PAY-1", sha("b"), 0)
	f.queue(a, true)
	f.now = f.now.Add(time.Second)
	f.queue(b, true)
	f.now = f.now.Add(10 * time.Second)
	check(t, f.work.Schedule(f.ctx))
	check(t, f.work.Schedule(f.ctx))
	check(t, f.work.Step(f.ctx))
	if runs := f.runs(); len(runs) != 1 || runs[0].ListID != a || runs[0].CandidateSHA != sha("b") {
		t.Fatalf("UAT queue did not select its head: %+v", runs)
	}
	_, err := f.db.Pool().Exec(f.ctx, "UPDATE cards SET sha=$2 WHERE id=$1", card, sha("c"))
	check(t, err)
	f.queue(a, true)
	check(t, f.work.Step(f.ctx))
	runs := f.runs()
	queue := f.environments()[domain.EnvUAT].Queue
	if runs[0].Status != domain.RunSuperseded || runs[0].Snapshot.Cards[0].SHA != sha("b") ||
		len(runs[0].Deployments) != 0 || len(queue) != 2 || queue[0].ListID != b ||
		queue[1].ListID != a || queue[1].ListRevision != 3 {
		t.Fatalf("superseded snapshot or newer intent lost: %+v queue=%+v", runs, queue)
	}
}
