package orchestration

import (
	"context"
	"errors"
	"fmt"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
)

type WorkerOptions struct {
	Clock func() time.Time
	Lease time.Duration
	Retry time.Duration
}

type Worker struct {
	store      *Store
	repository provider.Repository
	git        provider.GitExecutor
	ci         provider.CI
	clock      func() time.Time
	lease      time.Duration
	timeout    time.Duration
	retry      time.Duration
}

func NewWorker(store *Store, repository provider.Repository, git provider.GitExecutor, ci provider.CI, opts WorkerOptions) *Worker {
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.Lease <= 0 {
		opts.Lease = 5 * time.Minute
	}
	if opts.Retry <= 0 {
		opts.Retry = 5 * time.Second
	}
	return &Worker{
		store: store, repository: repository, git: git, ci: ci, clock: opts.Clock,
		lease: opts.Lease, timeout: opts.Lease * 3 / 4, retry: opts.Retry,
	}
}

func (w *Worker) now() time.Time {
	return dbTime(w.clock())
}

// Step resumes one due run. Schedule and Observe may run independently.
func (w *Worker) Step(ctx context.Context) error {
	now := w.now()
	run, err := w.store.claimRun(ctx, now, now.Add(w.lease))
	if err != nil {
		return noWork(err)
	}
	if err := w.step(ctx, run); !errors.Is(err, errLeaseLost) {
		return err
	}
	return nil
}

func (w *Worker) step(ctx context.Context, run runLease) error {
	switch run.status {
	case domain.RunMerging:
		if run.candidate == "" {
			return w.build(ctx, run)
		}
		if run.lineID != "" {
			return w.prepareLineDeployment(ctx, run)
		}
		return w.prepareDeployment(ctx, run)
	case domain.RunDeploying, domain.RunAwaitingReconciliation:
		return w.deploy(ctx, run)
	case domain.RunRefSyncPending:
		return w.syncRef(ctx, run)
	case domain.RunSucceeded, domain.RunSuperseded, domain.RunFailed:
		return w.cleanupPreview(ctx, run)
	default:
		return fmt.Errorf("run %s is due with unexpected status %s", run.id, run.status)
	}
}
