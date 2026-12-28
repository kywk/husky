package pluginsource

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/store"
)

func readerStore(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	admin, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	schema := fmt.Sprintf("husky_pluginsource_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := store.Open(t.Context(), parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return db
}

// 外掛只能讀到指定部署的檔案。以真實資料列核對歸屬、保留期與內容摘要。
func TestPostgresReaderScopesArtifacts(t *testing.T) {
	t.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", "gitlab.example.test")
	t.Setenv("HUSKY_ALLOWED_SECRET_REFS", "HUSKY_UNSET_PLUGIN_TOKEN")
	db := readerStore(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Pool().Exec(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	workspace, err := db.CreateWorkspace(t.Context(), "plugins")
	if err != nil {
		t.Fatal(err)
	}
	board := func(project string) string {
		b, err := db.CreateBoard(t.Context(), workspace.ID, "service "+project, store.GitLabBinding{
			BaseURL: "https://gitlab.example.test", ProjectID: project, CredentialRef: "env:HUSKY_UNSET_PLUGIN_TOKEN"}, store.SettingsPatch{})
		if err != nil {
			t.Fatal(err)
		}
		return b.ID
	}
	first, second := board("12"), board("13")
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	deploy := func(boardID, operation, pipeline, sha string) Event {
		t.Helper()
		e := Event{BoardID: boardID, LineID: "default", StageID: "dev", TargetID: "dev", AttemptID: operation, PipelineID: pipeline, SHA: sha}
		err := db.Pool().QueryRow(t.Context(), `INSERT INTO orchestration_runs (board_id, list_id, environment, target_environment,
				created_at, snapshot, base_ref, preview_ref, candidate_sha, status)
			SELECT board_id, id, 'DEV', 'DEV', $3, '{}', 'refs/heads/main', 'refs/heads/preview/' || $2, $4, 'succeeded'
			  FROM board_lists WHERE board_id = $1 AND kind = 'dev' RETURNING id::text`, boardID, operation, at, sha).Scan(&e.SourceRunID)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO orchestration_dispatches (operation_id, board_id, run_id, candidate_ref, candidate_sha, environment,
				target_environment, dispatch_started_at, target_config)
			SELECT $2, board_id, id, preview_ref, candidate_sha, environment, target_environment, $3, target_config
			  FROM orchestration_runs WHERE id::text = $1`, e.SourceRunID, operation, at)
		exec(`INSERT INTO orchestration_deployments (operation_id, status, started_at, finished_at, pipeline_id, deployment_id, evidence)
			VALUES ($1, 'succeeded', $2, $2, $3, '9', jsonb_build_object('environment', 'DEV', 'sha', $4::text, 'artifactId', 'digest',
				'deploymentId', '9', 'deployedAt', $2::timestamptz, 'pipeline', jsonb_build_object('id', $3::text)))`, operation, at, pipeline, sha)
		return e
	}
	sha := strings.Repeat("a", 40)
	own, other := deploy(first, "op-own", "8", sha), deploy(second, "op-other", "8", sha)

	dir := t.TempDir()
	reader := Reader{DB: db, ArtifactDir: dir}
	content := []byte("report")
	digest := fmt.Sprintf("%x", sha256.Sum256(content))
	receive := func(e Event, path, hash string, expires time.Time) string {
		t.Helper()
		var key string
		err := db.Pool().QueryRow(t.Context(), `INSERT INTO deployment_artifacts (board_id, run_id, candidate_id, target_id, operation_id,
				pipeline_id, job_id, candidate_sha, path, size_bytes, sha256, received_at, expires_at, state, object_key)
			VALUES ($1, $2, $2, $3, $4, $5, '7', $6, $7, $8, $9, $10, $11, 'available', gen_random_uuid()) RETURNING object_key::text`,
			e.BoardID, e.SourceRunID, e.TargetID, e.AttemptID, e.PipelineID, e.SHA, path, len(content), hash, at, expires).Scan(&key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, key), content, 0o600); err != nil {
			t.Fatal(err)
		}
		return key
	}
	later := time.Now().Add(time.Hour)
	receive(own, "out/report.txt", digest, later)
	receive(own, "out/corrupt.txt", strings.Repeat("0", 64), later)
	receive(own, "out/expired.txt", digest, time.Now().Add(-time.Minute))
	receive(other, "out/other.txt", digest, later)
	linked := receive(own, "out/link.txt", digest, later)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(filepath.Join(dir, linked)), os.Symlink(outside, filepath.Join(dir, linked))); err != nil {
		t.Fatal(err)
	}

	source, err := reader.lookup(t.Context(), own)
	if err != nil || source.TargetID != "dev" || source.StageID != "dev" || source.SHA != sha {
		t.Fatalf("lookup: %+v, %v", source, err)
	}
	if data, err := reader.attachment(t.Context(), source, job{ID: "7"}, "out/report.txt", 1<<20); err != nil || string(data) != "report" {
		t.Fatalf("attachment: %q, %v", data, err)
	}
	for name, read := range map[string]func() ([]byte, error){
		"corrupt": func() ([]byte, error) {
			return reader.attachment(t.Context(), source, job{ID: "7"}, "out/corrupt.txt", 1<<20)
		},
		"expired": func() ([]byte, error) {
			return reader.attachment(t.Context(), source, job{ID: "7"}, "out/expired.txt", 1<<20)
		},
		"symlink": func() ([]byte, error) {
			return reader.attachment(t.Context(), source, job{ID: "7"}, "out/link.txt", 1<<20)
		},
		"other job": func() ([]byte, error) {
			return reader.attachment(t.Context(), source, job{ID: "6"}, "out/report.txt", 1<<20)
		},
		"too large": func() ([]byte, error) {
			return reader.attachment(t.Context(), source, job{ID: "7"}, "out/report.txt", 5)
		},
		"unrelated target": func() ([]byte, error) {
			x := source
			x.TargetID = "sit"
			return reader.attachment(t.Context(), x, job{ID: "7"}, "out/report.txt", 1<<20)
		},
	} {
		if data, err := read(); !errors.Is(err, ErrEvidence) || data != nil {
			t.Errorf("%s: %q, %v", name, data, err)
		}
	}
	// 其他看板的檔案查無收件紀錄，呼叫端才會改向 GitLab 核對。
	if _, err := reader.attachment(t.Context(), source, job{ID: "7"}, "out/other.txt", 1<<20); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("other board: %v", err)
	}
	for name, change := range map[string]func(*Event){
		"other board": func(e *Event) { e.BoardID = second }, "other run": func(e *Event) { e.SourceRunID = other.SourceRunID },
		"other stage": func(e *Event) { e.StageID = "sit" }, "missing attempt": func(e *Event) { e.AttemptID = "" },
	} {
		event := own
		change(&event)
		if _, err := reader.lookup(t.Context(), event); !errors.Is(err, ErrEvidence) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// GitLab 憑證不可用時，已核對的部署事件仍須送出。
	events, err := reader.Poll(t.Context(), first, time.Time{})
	if err == nil || len(events) != 1 || events[0].Kind != "deployment.succeeded" || events[0].AttemptID != "op-own" {
		t.Fatalf("poll: %+v, %v", events, err)
	}
	if events, _ := reader.Poll(t.Context(), first, at.Add(time.Second)); len(events) != 0 {
		t.Fatalf("poll after cutoff: %+v", events)
	}
	if manual, err := reader.Manual(t.Context(), first, "default", "dev", own.SourceRunID, "op-own"); err != nil || manual.Kind != "manual" {
		t.Fatalf("manual: %+v, %v", manual, err)
	}

	// 同一條 pipeline 被兩次獨立部署使用時，無從判定歸屬。
	deploy(first, "op-duplicate", "8", sha)
	if _, err := reader.lookup(t.Context(), own); !errors.Is(err, ErrEvidence) {
		t.Fatalf("shared pipeline: %v", err)
	}
}
