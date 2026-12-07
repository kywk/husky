package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"husky/internal/application"
	"husky/internal/gitlab"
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
	options.ProjectCatalog = gitlab.New(nil, nil, nil)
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
	webDir := os.Getenv("HUSKY_BUNDLED_WEB_DIR")
	if webDir == "" {
		return server.ListenAndServe(ctx, address, srv)
	}
	index := filepath.Join(webDir, "index.html")
	if _, err := os.Stat(index); err != nil {
		return err
	}
	mux := http.NewServeMux()
	for _, prefix := range []string{"/api/", "/auth/", "/healthz"} {
		mux.Handle(prefix, srv)
	}
	mux.Handle("GET /assets/", http.FileServer(http.Dir(webDir)))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		http.ServeFile(w, r, index)
	})
	worker := server.NewWorker()
	if err := application.RegisterJobs(worker, db); err != nil {
		return err
	}
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error { return worker.Run(ctx) })
	group.Go(func() error { return server.ListenAndServe(ctx, address, srv.SecurityHeaders(mux)) })
	return group.Wait()
}
