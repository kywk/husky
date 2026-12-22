package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"husky/internal/application"
	"husky/internal/artifacts"
	"husky/internal/gitlab"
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
	options, ldapConfig, err := readAuthOptions(os.Getenv)
	if err != nil {
		return err
	}
	if value := os.Getenv("HUSKY_REQUIRE_SECOND_APPROVER"); value != "" {
		if options.RequireSecondApprover, err = strconv.ParseBool(value); err != nil {
			return errors.New("HUSKY_REQUIRE_SECOND_APPROVER must be a boolean")
		}
	}
	haConfig, err := ha.FromEnv(os.Getenv)
	if err != nil {
		return err
	}
	embedded, deprecated, err := embeddedWorker(os.Getenv)
	if err != nil {
		return err
	}
	if haConfig.Enabled {
		// Replicas are interchangeable; background jobs run in dedicated workers.
		if os.Getenv("HUSKY_EMBEDDED_WORKER") == "true" {
			return errors.New("HUSKY_HA_ENABLED requires HUSKY_EMBEDDED_WORKER=false")
		}
		embedded, deprecated = false, false
	}
	if deprecated {
		log.Print("deprecated: HUSKY_BUNDLED_WEB_DIR enables the embedded worker; set HUSKY_EMBEDDED_WORKER=true or false explicitly")
	}
	webDir := os.Getenv("HUSKY_BUNDLED_WEB_DIR")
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
	if ldapConfig != nil {
		options.BrowserAuth, err = server.NewBrowserAuth(*ldapConfig, db)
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
	if err := haConfig.PrepareSchema(startup, db); err != nil {
		return err
	}
	cancel()
	if err := application.RegisterRoutes(srv, db); err != nil {
		return err
	}
	readiness := &ha.Readiness{Role: "api", Config: haConfig, DB: db, Checks: []ha.Check{artifacts.ReadyCheck(db.Pool())}}
	srv.HandlePublic("GET /readyz", readiness)
	log.Printf("Husky API listening at %s", address)
	var handler http.Handler = srv
	if webDir != "" {
		if handler, err = bundledWeb(srv, webDir); err != nil {
			return err
		}
	}
	var heartbeats *metrics.Heartbeats
	if haConfig.Enabled {
		ctx = readiness.Stop(ctx)
	}
	group, ctx := errgroup.WithContext(ctx)
	if embedded {
		worker := server.NewWorker()
		if err := application.RegisterJobs(worker, db); err != nil {
			return err
		}
		heartbeats = worker.Heartbeats()
		group.Go(func() error { return worker.Run(ctx) })
	}
	if metricsAddress := os.Getenv("HUSKY_METRICS_ADDR"); metricsAddress != "" {
		manage, err := metrics.Listen(metricsAddress, metrics.Handler(db.Pool(), heartbeats))
		if err != nil {
			return err
		}
		group.Go(func() error { return manage(ctx) })
	}
	group.Go(func() error { return server.ListenAndServe(ctx, address, handler) })
	return group.Wait()
}

func bundledWeb(srv *server.Server, webDir string) (http.Handler, error) {
	index := filepath.Join(webDir, "index.html")
	if _, err := os.Stat(index); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	for _, prefix := range []string{"/api/", "/auth/", "/healthz", "/readyz"} {
		mux.Handle(prefix, srv)
	}
	mux.Handle("GET /assets/", server.Compress(hashedAssets(webDir)))
	mux.Handle("/", server.Compress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		// index.html 指向帶雜湊的資源，不快取才能在升級或回切後立即換版。
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, index)
	})))
	return srv.SecurityHeaders(mux), nil
}

// hashedAssets 提供 Vite 的雜湊檔名資源。內容改變時檔名一併改變，因此可長期快取。
// 目錄與不存在的檔案回 404，避免列出目錄或讓錯誤回應被長期快取。
func hashedAssets(webDir string) http.Handler {
	root := http.Dir(webDir)
	files := http.FileServer(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, err := root.Open(path.Clean(r.URL.Path))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		info, err := file.Stat()
		file.Close()
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	})
}

// embeddedWorker 決定 API 行程是否同時執行背景工作。未設定時沿用舊行為：
// 提供內建網頁即啟用，第二個回傳值表示依賴了這項即將淘汰的推定。
func embeddedWorker(getenv func(string) string) (enabled, deprecated bool, err error) {
	value := getenv("HUSKY_EMBEDDED_WORKER")
	if value == "" {
		inferred := getenv("HUSKY_BUNDLED_WEB_DIR") != ""
		return inferred, inferred, nil
	}
	if enabled, err = strconv.ParseBool(value); err != nil {
		return false, false, errors.New("HUSKY_EMBEDDED_WORKER must be a boolean")
	}
	return enabled, false, nil
}
