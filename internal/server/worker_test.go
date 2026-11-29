package server_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"husky/internal/server"
)

func TestWorkerCancelsOtherJobsOnFailure(t *testing.T) {
	worker := server.NewWorker()
	started := make(chan struct{})
	stopped := make(chan struct{})
	if err := worker.RegisterJob("watch", func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("job failed")
	fail := func(ctx context.Context) error {
		select {
		case <-started:
			return failure
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := worker.RegisterJob("fail", fail); err != nil {
		t.Fatal(err)
	}
	if err := worker.RegisterJob("fail", fail); err == nil {
		t.Fatal("duplicate registration succeeded")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := worker.Run(ctx); !errors.Is(err, failure) {
		t.Fatalf("worker returned %v", err)
	}
	select {
	case <-stopped:
	default:
		t.Fatal("worker returned before the other job stopped")
	}
}
