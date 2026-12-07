package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sync/errgroup"

	"husky/internal/metrics"
)

type Worker struct {
	jobs       map[string]func(context.Context) error
	heartbeats *metrics.Heartbeats
}

func NewWorker() *Worker {
	return &Worker{jobs: make(map[string]func(context.Context) error), heartbeats: metrics.NewHeartbeats()}
}

// Heartbeats 回傳各背景迴圈的心跳，供管理埠判定健康狀態。
func (w *Worker) Heartbeats() *metrics.Heartbeats {
	return w.heartbeats
}

// RegisterJob 在 Run 前註冊背景服務的執行函式。
func (w *Worker) RegisterJob(name string, run func(context.Context) error) error {
	if strings.TrimSpace(name) == "" || run == nil {
		return errors.New("worker job needs a name and function")
	}
	if _, exists := w.jobs[name]; exists {
		return fmt.Errorf("worker job %q already registered", name)
	}
	w.jobs[name] = run
	return nil
}

func (w *Worker) Run(ctx context.Context) error {
	if len(w.jobs) == 0 {
		<-ctx.Done()
		return nil
	}
	group, ctx := errgroup.WithContext(ctx)
	for name, run := range w.jobs {
		group.Go(func() error {
			if err := run(w.heartbeats.WithJob(ctx, name)); err != nil && !errors.Is(err, ctx.Err()) {
				return fmt.Errorf("worker job %s: %w", name, err)
			}
			return nil
		})
	}
	return group.Wait()
}
