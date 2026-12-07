package release

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/provider"
	"husky/internal/store"
)

func TestWorkerOptionsFromEnvironment(t *testing.T) {
	for _, test := range []struct {
		workers, timeout string
		want             WorkerOptions
		invalid          bool
	}{
		{want: WorkerOptions{Workers: 4, StepTimeout: 3 * time.Minute}},
		{workers: "8", timeout: "10m", want: WorkerOptions{Workers: 8, StepTimeout: 10 * time.Minute}},
		{workers: "0", invalid: true},
		{workers: "many", invalid: true},
		{timeout: "-1s", invalid: true},
		{timeout: "180", invalid: true},
	} {
		t.Setenv("HUSKY_RELEASE_WORKERS", test.workers)
		t.Setenv("HUSKY_RELEASE_STEP_TIMEOUT", test.timeout)
		options, err := WorkerOptionsFromEnvironment()
		if (err != nil) != test.invalid || !test.invalid && options.withDefaults() != test.want {
			t.Errorf("workers=%q timeout=%q: %+v, %v", test.workers, test.timeout, options, err)
		}
	}
}

// HD-AC11：慢看板不拖住其他看板，步驟中途重啟後不重複派送。
func TestPublishRunsBoardsConcurrentlyAndSurvivesRestart(t *testing.T) {
	db := releaseDatabase(t)
	ledger := orchestration.NewStore(db.Pool())
	state := NewStore(db, ledger)
	api := releaseAPI(t, db, state)
	git := boardsGit{}
	ci := &sharedCI{releaseCI: releaseCI{guard: ledger, attempts: map[string]domain.DeploymentAttempt{}, succeedOnFirst: true},
		starts: map[string]int{}, dispatched: make(chan struct{})}
	var publishes []string
	for i := range 4 {
		g := newReleaseGit(t)
		g.repo.ProjectID = strconv.Itoa(i + 1)
		fixture := seedRelease(t, db, g, "production")
		git[g.repo.ProjectID] = g
		approval := callRelease[Approval](t, api, http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
		started := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"),
			PublishRequest{Selection: fixture.selection, ApprovalID: approval.ID}, http.StatusAccepted)
		publishes = append(publishes, started.ID)
	}
	slow, others := publishes[0], publishes[1:]
	ci.hang = slow

	blocked := &slowGit{boardsGit: git, project: "1", entered: make(chan time.Duration, 1), release: make(chan struct{})}
	stop := startWorker(t, NewWorker(state, git, blocked, ci, WorkerOptions{}))
	var budget time.Duration
	select {
	case budget = <-blocked.entered:
	case <-time.After(30 * time.Second):
		t.Fatal("slow Git step did not start")
	}
	if budget <= 2*time.Minute || budget > 3*time.Minute {
		t.Fatalf("step budget = %s, want the 3m default", budget)
	}
	var lease float64
	if err := db.Pool().QueryRow(t.Context(), `SELECT EXTRACT(EPOCH FROM lease_until-clock_timestamp())::float8
		FROM release_publish_jobs WHERE id=$1`, slow).Scan(&lease); err != nil || lease <= budget.Seconds()+50 || lease > 240 {
		t.Fatalf("lease = %.0fs for a step budget of %s, %v", lease, budget, err)
	}
	awaitPublished(t, db, state, others)
	if got, err := state.readPublish(t.Context(), slow); err != nil || got.Status == Succeeded || got.MainSHA != "" {
		t.Fatalf("slow publish should still be in its Git step: %+v, %v", got, err)
	}

	close(blocked.release)
	awaitSignal(t, db, slow, ci.dispatched)
	stop() // 派送已受理、回應尚未保存時重啟。
	if _, err := db.Pool().Exec(t.Context(), `UPDATE release_publish_jobs
		SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, slow); err != nil {
		t.Fatal(err)
	}
	stop = startWorker(t, NewWorker(NewStore(db, ledger), git, git, ci, WorkerOptions{}))
	defer stop()
	awaitPublished(t, db, state, publishes)
	for _, id := range publishes {
		if got := ci.starts["publish-"+id+"-1"]; got != 1 {
			t.Fatalf("publish %s dispatched %d times", id, got)
		}
	}
	if len(ci.starts) != len(publishes) {
		t.Fatalf("dispatched operations: %v", ci.starts)
	}
}

func startWorker(t *testing.T, worker *Worker) (stop func()) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	return sync.OnceFunc(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("worker run: %v", err)
		}
	})
}

func awaitPublished(t *testing.T, db *store.Store, state *Store, ids []string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for _, id := range ids {
		for {
			got, err := state.readPublish(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status == Succeeded {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("publish did not finish: %+v", got)
			}
			skipPollDelay(t, db, id)
			time.Sleep(50 * time.Millisecond)
		}
	}
}

func awaitSignal(t *testing.T, db *store.Store, id string, signal <-chan struct{}) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case <-signal:
			return
		case <-deadline:
			t.Fatal("production dispatch did not start")
		case <-time.After(50 * time.Millisecond):
			skipPollDelay(t, db, id)
		}
	}
}

// skipPollDelay 只提早已排定的下次嘗試，不影響租約與暫停中的工作。
func skipPollDelay(t *testing.T, db *store.Store, id string) {
	t.Helper()
	if _, err := db.Pool().Exec(t.Context(), `UPDATE release_publish_jobs SET next_attempt_at=clock_timestamp()
		WHERE id=$1 AND lease_until IS NULL AND next_attempt_at IS NOT NULL`, id); err != nil {
		t.Fatal(err)
	}
}

type boardsGit map[string]releaseGit

func (b boardsGit) LookupRef(ctx context.Context, repo domain.RepositoryID, ref string) (string, bool, error) {
	return b[repo.ProjectID].LookupRef(ctx, repo, ref)
}

func (b boardsGit) IsAncestor(ctx context.Context, repo domain.RepositoryID, ancestor, descendant string) (bool, error) {
	return b[repo.ProjectID].executor.IsAncestor(ctx, repo, ancestor, descendant)
}

func (b boardsGit) CompareAndSwapRef(ctx context.Context, repo domain.RepositoryID, update provider.RefUpdate) error {
	return b[repo.ProjectID].executor.CompareAndSwapRef(ctx, repo, update)
}

// slowGit 讓指定專案的第一次 ref 更新停住，直到 release 關閉。
type slowGit struct {
	boardsGit
	project string
	once    sync.Once
	entered chan time.Duration
	release chan struct{}
}

func (g *slowGit) CompareAndSwapRef(ctx context.Context, repo domain.RepositoryID, update provider.RefUpdate) error {
	if repo.ProjectID == g.project {
		g.once.Do(func() {
			deadline, _ := ctx.Deadline()
			g.entered <- time.Until(deadline)
			select {
			case <-g.release:
			case <-ctx.Done():
			}
		})
	}
	return g.boardsGit.CompareAndSwapRef(ctx, repo, update)
}

// sharedCI 讓 releaseCI 可併用，並讓指定發版在派送受理後遺失回應。
type sharedCI struct {
	releaseCI
	mu         sync.Mutex
	hang       string
	starts     map[string]int
	dispatched chan struct{}
}

func (c *sharedCI) StartDeployment(ctx context.Context, repo domain.RepositoryID, req provider.DeploymentRequest) (domain.Pipeline, error) {
	c.mu.Lock()
	c.starts[req.OperationID]++
	pipeline, err := c.releaseCI.StartDeployment(ctx, repo, req)
	c.mu.Unlock()
	if req.OperationID == "publish-"+c.hang+"-1" {
		close(c.dispatched)
		<-ctx.Done()
		return domain.Pipeline{}, ctx.Err()
	}
	return pipeline, err
}

func (c *sharedCI) LookupDeployment(ctx context.Context, repo domain.RepositoryID, operationID string) (domain.DeploymentAttempt, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.releaseCI.LookupDeployment(ctx, repo, operationID)
}
