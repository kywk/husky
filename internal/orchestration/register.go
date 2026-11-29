package orchestration

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/server"
	"husky/internal/store"
)

func RegisterJobs(runtime *server.Worker, worker *Worker, poll time.Duration) error {
	if poll <= 0 {
		poll = time.Second
	}
	for _, job := range []struct {
		name string
		step func(context.Context) error
	}{
		{"orchestration-schedule", worker.Schedule},
		{"orchestration-runs", worker.Step},
		{"orchestration-observe", worker.Observe},
	} {
		if err := runtime.RegisterJob(job.name, func(ctx context.Context) error {
			ticker := time.NewTicker(poll)
			defer ticker.Stop()
			for ctx.Err() == nil {
				if err := job.step(ctx); err != nil && ctx.Err() == nil {
					slog.Error("orchestration job failed", "job", job.name, "error", err)
				}
				select {
				case <-ctx.Done():
					return nil
				case <-ticker.C:
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// RegisterRoutes mounts deployment commands. T04 owns authorized run and board reads.
func RegisterRoutes(srv *server.Server, operations *Store, tokens RunnerTokenSource) {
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
	subject, _ := server.SubjectFromContext(ctx)
	if !subject.DevelopmentAdmin {
		return server.ErrForbidden
	}
	return nil
}

func writeCommandError(w http.ResponseWriter, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		err = store.ErrNotFound
	}
	server.WriteError(w, err)
}
