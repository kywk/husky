package main

import (
	"context"
	"husky/internal/plugins"
	"husky/internal/plugintransport"
	"husky/internal/store"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := store.Open(ctx, os.Getenv("HUSKY_DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err = db.Migrate(ctx); err != nil {
		log.Fatal(err)
	}
	b := plugins.NewBackend(db)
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
			case <-ctx.Done():
				return
			case <-t.C:
				if b.Reap(ctx) != nil {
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
	env := func(key string) string { return os.Getenv("HUSKY_PLUGINS_" + key) }
	if err = plugintransport.Serve(ctx, env("ADDR"), plugintransport.TLSFiles{CertFile: env("CERT"), KeyFile: env("KEY"), CAFile: env("CA")}, b); err != nil {
		log.Fatal(err)
	}
}
