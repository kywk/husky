package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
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
	var options server.Options
	if value := os.Getenv("HUSKY_DEV_ADMIN_ENABLED"); value != "" {
		enabled, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("HUSKY_DEV_ADMIN_ENABLED must be a boolean")
		}
		options.DevelopmentAdminEnabled = enabled
	}
	options.DevelopmentAdminToken = os.Getenv("HUSKY_DEV_ADMIN_TOKEN")
	address := os.Getenv("HUSKY_API_ADDR")
	if address == "" {
		address = "127.0.0.1:8080"
	}
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, err := store.Open(startup, os.Getenv("HUSKY_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	srv, err := server.New(db, options)
	if err != nil {
		return err
	}
	if err := db.Migrate(startup); err != nil {
		return err
	}
	cancel()
	if err := application.RegisterRoutes(srv, db); err != nil {
		return err
	}
	log.Printf("Husky API listening at %s", address)
	return server.ListenAndServe(ctx, address, srv)
}
