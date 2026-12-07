package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"husky/internal/store"
)

func get(t *testing.T, handler http.Handler, path string) (int, string) {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	return response.Code, response.Body.String()
}

func TestStalledLoopFailsHealthAndMetrics(t *testing.T) {
	url := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("HUSKY_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	heartbeats := NewHeartbeats()
	heartbeats.now = func() time.Time { return now }
	job := heartbeats.WithJob(ctx, "release")
	stuck, alive := Loop(job, time.Minute), Loop(job, time.Minute)
	handler := Handler(db.Pool(), heartbeats)
	stuck(nil)
	if status, body := get(t, handler, "/healthz"); status != http.StatusOK {
		t.Fatalf("fresh loops: %d %s", status, body)
	}

	// 同一工作的其他迴圈仍在跑，不能掩蓋停滯的那一個。
	now = now.Add(2 * time.Minute)
	alive(errors.New("GitLab unavailable"))
	if status, body := get(t, handler, "/healthz"); status != http.StatusServiceUnavailable || !strings.Contains(body, `"staleJobs":["release"]`) {
		t.Fatalf("stalled loop: %d %s", status, body)
	}
	status, body := get(t, handler, "/metrics")
	for _, want := range []string{
		`husky_worker_loop_healthy{job="release"} 0`,
		`husky_worker_loop_last_completion_age_seconds{job="release"} 120`,
		`husky_worker_loop_errors_total{job="release"} 1`,
		`husky_queue_oldest_due_age_seconds{queue="release"} `,
		`husky_queue_due_jobs{queue="deployment_schedule"} `,
		`husky_release_jobs{phase="deploying"} `,
		`husky_webhook_deliveries{state="retrying"} `,
		`husky_gitlab_request_errors_total{kind="transport"} `,
		"husky_metrics_database_up 1",
	} {
		if status != http.StatusOK || !strings.Contains(body, want) {
			t.Fatalf("metrics %d missing %q:\n%s", status, want, body)
		}
	}
}

func TestLoopWithoutJobIsIgnored(t *testing.T) {
	Loop(context.Background(), time.Second)(errors.New("ignored"))
}
