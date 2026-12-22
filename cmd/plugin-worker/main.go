package main

import (
	"context"
	"errors"
	"husky/internal/ha"
	"husky/internal/metrics"
	"husky/internal/plugins"
	"husky/internal/plugintransport"
	"husky/internal/store"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	haConfig, err := ha.FromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	db, err := store.Open(ctx, os.Getenv("HUSKY_DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err = haConfig.PrepareSchema(ctx, db); err != nil {
		log.Fatal(err)
	}
	env := func(key string) string { return os.Getenv("HUSKY_PLUGINS_" + key) }
	files := plugintransport.TLSFiles{CertFile: env("CERT"), KeyFile: env("KEY"), CAFile: env("CA")}
	readiness := &ha.Readiness{Role: "plugin-worker", Config: haConfig, DB: db, Checks: []ha.Check{func(context.Context) error {
		if _, err := files.ServerConfig(); err != nil {
			return errors.New("machine_tls_unavailable")
		}
		return nil
	}}}
	b := plugins.NewBackend(db)
	b.Draining = readiness.IsDraining
	// Loops and the machine listener stop after the drain delay, so Runners
	// that already hold a lease can renew and report through this replica.
	serve := readiness.Stop(ctx)
	if address := os.Getenv("HUSKY_METRICS_ADDR"); address != "" {
		mux := http.NewServeMux()
		mux.Handle("GET /readyz", readiness)
		mux.Handle("/", metrics.Handler(db.Pool(), nil))
		manage, err := metrics.Listen(address, mux)
		if err != nil {
			log.Fatal(err)
		}
		go manage(serve)
	}
	go func() {
		t := time.NewTicker(15 * time.Minute)
		defer t.Stop()
		for {
			if os.Getenv("HUSKY_PLUGINS_HOUSEKEEPING") == "true" && plugins.Maintenance(ctx, db) != nil {
				log.Print("plugin maintenance incomplete")
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-serve.Done():
				return
			case <-t.C:
				if b.Reap(serve) != nil {
					log.Print("plugin lease recovery failed")
				}
			}
		}
	}()
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for i := 0; ; i++ {
			if b.Observe(ctx, i%60 == 0) != nil {
				log.Print("plugin observation incomplete")
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	if err = plugintransport.Serve(serve, env("ADDR"), files, b); err != nil {
		log.Fatal(err)
	}
}
