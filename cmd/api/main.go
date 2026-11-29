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
	options, oidcConfig, err := readAuthOptions(os.Getenv)
	if err != nil {
		return err
	}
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
	if oidcConfig != nil {
		options.BrowserAuth, err = server.NewBrowserAuth(startup, *oidcConfig, db)
		if err != nil {
			return err
		}
		options.NamedUsersAreGlobalAdmins = true
	}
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
