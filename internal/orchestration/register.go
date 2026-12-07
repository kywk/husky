package orchestration

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/metrics"
	"husky/internal/server"
	"husky/internal/store"
)

func RegisterJobs(runtime *server.Worker, worker *Worker, poll time.Duration) error {
	if poll <= 0 {
		poll = time.Second
	}
	for _, job := range []struct {
		name        string
		step        func(context.Context) error
		parallelism int
	}{
		{"orchestration-schedule", worker.Schedule, 2},
		{"deployment-line-schedule", worker.ScheduleLine, 4},
		{"orchestration-runs", worker.Step, 4},
		{"orchestration-observe", worker.Observe, 1},
		{"control-center-observe", worker.ObservePhysicalTarget, 2},
	} {
		if err := runtime.RegisterJob(job.name, func(ctx context.Context) error {
			var group sync.WaitGroup
			for range job.parallelism {
				group.Go(func() { pollJob(ctx, job.name, job.step, poll, 2*worker.lease) })
			}
			group.Wait()
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func pollJob(ctx context.Context, name string, step func(context.Context) error, poll, stalledAfter time.Duration) {
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	beat := metrics.Loop(ctx, stalledAfter)
	for ctx.Err() == nil {
		err := step(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("orchestration job failed", "job", name, "error", err)
		}
		beat(err)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RegisterRoutes mounts deployment commands. T04 owns authorized run and board reads.
func RegisterRoutes(srv *server.Server, operations *Store, tokens RunnerTokenSource) {
	registerLineRoutes(srv, operations)
	srv.Handle("POST /api/v1/runs/{runID}/retry", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		runID := r.PathValue("runID")
		boardID, err := operations.RunBoardID(ctx, runID)
		if err != nil {
			writeCommandError(w, err)
			return
		}
		if err := authorizeOperation(ctx, srv, boardID); err != nil {
			writeCommandError(w, err)
			return
		}
		if err := operations.RetryRun(ctx, boardID, runID, time.Now()); err != nil {
			writeCommandError(w, err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
	srv.Handle("POST /api/v1/boards/{boardID}/environments/{env}/reconcile", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		boardID := r.PathValue("boardID")
		if err := authorizeOperation(ctx, srv, boardID); err != nil {
			writeCommandError(w, err)
			return
		}
		env := domain.Environment(r.PathValue("env"))
		if err := operations.RequestReconcile(ctx, boardID, env, time.Now()); err != nil {
			writeCommandError(w, err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
	srv.HandlePublic("POST /api/v1/internal/deployments/{operationID}/validate", operations.runnerValidation(tokens))
}

func authorizeOperation(ctx context.Context, srv *server.Server, boardID string) error {
	if _, err := srv.Board(ctx, boardID); err != nil {
		return err
	}
	return srv.RequireGlobalAdmin(ctx)
}

func writeCommandError(w http.ResponseWriter, err error) {
	var conflict lineRevisionConflict
	if errors.As(err, &conflict) {
		server.WriteJSON(w, http.StatusConflict, struct {
			Code            string          `json:"code"`
			CurrentRevision domain.Revision `json:"currentRevision"`
		}{"revision_conflict", conflict.current})
		return
	}
	for code, conflictErr := range map[string]error{
		"candidate_unconfirmed":   errCandidateUnconfirmed,
		"target_requires_release": errReleaseTarget,
		"run_not_retryable":       errRunNotRetryable,
	} {
		if errors.Is(err, conflictErr) {
			server.WriteJSON(w, http.StatusConflict, struct {
				Code string `json:"code"`
			}{code})
			return
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = store.ErrNotFound
	}
	server.WriteError(w, err)
}
