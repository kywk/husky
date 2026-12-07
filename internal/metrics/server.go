package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	pingTimeout    = 2 * time.Second
	collectTimeout = 5 * time.Second
)

type family struct {
	name, help, kind, label string
	samples                 []sample
}

type sample struct {
	label string
	value float64
}

// Handler 提供 /metrics 與 /healthz。heartbeats 為 nil 表示本行程不執行背景工作。
func Handler(pool *pgxpool.Pool, heartbeats *Heartbeats) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), pingTimeout)
		defer cancel()
		response := struct {
			Status string   `json:"status"`
			Code   string   `json:"code,omitempty"`
			Stale  []string `json:"staleJobs,omitempty"`
		}{Status: "ok"}
		for _, job := range heartbeats.status() {
			if !job.healthy {
				response.Code, response.Stale = "worker_stalled", append(response.Stale, job.job)
			}
		}
		if err := pool.Ping(ctx); err != nil {
			response.Code = "database_unavailable"
		}
		status := http.StatusOK
		if response.Code != "" {
			response.Status, status = "unavailable", http.StatusServiceUnavailable
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(response)
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), collectTimeout)
		defer cancel()
		families := processFamilies(heartbeats)
		success := 1.0
		database, err := collectDatabase(ctx, pool)
		if err != nil {
			// 資料庫故障時仍回傳行程內指標。
			slog.Error("collect database metrics", "error", err)
			success = 0
		}
		families = append(families, database...)
		families = append(families, family{
			name: "husky_metrics_database_up", help: "本次是否成功讀取資料庫指標。", samples: []sample{{value: success}},
		})
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		write(w, families)
	})
	return mux
}

func processFamilies(heartbeats *Heartbeats) []family {
	gitlab := family{name: "husky_gitlab_request_errors_total", help: "本行程的 GitLab API 錯誤次數。", kind: "counter", label: "kind"}
	for i, kind := range gitLabKinds {
		gitlab.samples = append(gitlab.samples, sample{kind, float64(gitLabErrors[i].Load())})
	}
	healthy := family{name: "husky_worker_loop_healthy", help: "背景迴圈是否在期限內完成。", label: "job"}
	age := family{name: "husky_worker_loop_last_completion_age_seconds", help: "最久未完成的迴圈距上次完成的秒數。", label: "job"}
	failures := family{name: "husky_worker_loop_errors_total", help: "背景迴圈回報錯誤的輪次。", kind: "counter", label: "job"}
	for _, job := range heartbeats.status() {
		up := 0.0
		if job.healthy {
			up = 1
		}
		healthy.samples = append(healthy.samples, sample{job.job, up})
		age.samples = append(age.samples, sample{job.job, job.age.Seconds()})
		failures.samples = append(failures.samples, sample{job.job, float64(job.errors)})
	}
	return []family{gitlab, healthy, age, failures}
}

// write 輸出 Prometheus 文字格式；標籤值皆為程式內固定字串。
func write(w io.Writer, families []family) {
	for _, f := range families {
		if len(f.samples) == 0 {
			continue
		}
		kind := f.kind
		if kind == "" {
			kind = "gauge"
		}
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", f.name, f.help, f.name, kind)
		for _, s := range f.samples {
			name := f.name
			if f.label != "" {
				name += "{" + f.label + "=" + strconv.Quote(s.label) + "}"
			}
			fmt.Fprintf(w, "%s %s\n", name, strconv.FormatFloat(s.value, 'f', -1, 64))
		}
	}
}

// Listen 開啟管理埠，回傳的函式服務到 ctx 結束。先行監聽讓位址錯誤在啟動時失敗。
func Listen(address string, handler http.Handler) (func(context.Context) error, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listen on HUSKY_METRICS_ADDR: %w", err)
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return func(ctx context.Context) error {
		stop := context.AfterFunc(ctx, func() { _ = server.Close() })
		defer stop()
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}, nil
}
