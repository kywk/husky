package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"husky/internal/application"
	"husky/internal/artifacts"
	"husky/internal/ha"
	"husky/internal/metrics"
	"husky/internal/server"
	"husky/internal/store"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	haConfig, err := ha.FromEnv(os.Getenv)
	if err != nil {
		return err
	}
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, err := store.Open(startup, os.Getenv("HUSKY_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := haConfig.PrepareSchema(startup, db); err != nil {
		return err
	}
	cancel()
	worker := server.NewWorker()
	if err := application.RegisterJobs(worker, db); err != nil {
		return err
	}
	var manage func(context.Context) error
	if address := os.Getenv("HUSKY_METRICS_ADDR"); address != "" {
		readiness := &ha.Readiness{Role: "worker", Config: haConfig, DB: db, Checks: []ha.Check{artifacts.ReadyCheck(db.Pool())}}
		mux := http.NewServeMux()
		mux.Handle("GET /readyz", readiness)
		mux.Handle("/", metrics.Handler(db.Pool(), worker.Heartbeats()))
		manage, err = metrics.Listen(address, mux)
		if err != nil {
			return err
		}
	}
	log.Print("Husky worker ready")
	if manage == nil {
		return worker.Run(ctx)
	}
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error { return worker.Run(ctx) })
	group.Go(func() error { return manage(ctx) })
	return group.Wait()
}
