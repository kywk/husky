package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"husky/internal/application"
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
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, err := store.Open(startup, os.Getenv("HUSKY_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Migrate(startup); err != nil {
		return err
	}
	cancel()
	worker := server.NewWorker()
	if err := application.RegisterJobs(worker, db); err != nil {
		return err
	}
	log.Print("Husky worker ready")
	return worker.Run(ctx)
}
