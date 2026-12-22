package artifacts

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

const (
	fixtureJob      = "deploy_cms"
	fixturePath     = "dist/版本 manifest.json"
	fixtureOther    = "dist/second.bin"
	fixtureAudience = "https://husky.example.test/artifacts"
	fixtureRef      = "refs/heads/preview/cms-dev"
)

type scopedReaders struct{}

func (scopedReaders) Authenticate(r *http.Request) (domain.Subject, error) {
	id := r.Header.Get("X-Test-Workspace")
	if id == "" {
		return domain.Subject{}, server.ErrUnauthenticated
	}
	return domain.Subject{ID: id}, nil
}

func (scopedReaders) IsWorkspaceMember(_ context.Context, user domain.Subject, workspaceID string) (bool, error) {
	return user.ID == workspaceID, nil
}

func (scopedReaders) CanReadRepository(_ context.Context, user domain.Subject, workspaceID string, _ domain.RepositoryID) (bool, error) {
	return user.ID == workspaceID, nil
}

func (scopedReaders) CanMoveCard(context.Context, domain.Subject, provider.CardMoveScope) (bool, error) {
	return false, nil
}

type fixtureRunner struct {
	issuer string
	jobs   map[string]JobIdentity
}

func (f fixtureRunner) Authenticate(_ context.Context, issuer, audience, raw string) (JobIdentity, error) {
	if job, ok := f.jobs[raw]; ok && issuer == f.issuer && audience == fixtureAudience {
		return job, nil
	}
	return JobIdentity{}, server.ErrUnauthenticated
}

func (f fixtureRunner) MatchesJob(_ context.Context, repo domain.RepositoryID, _ string, job JobIdentity, name string) (bool, error) {
	return repo.ProjectID == job.ProjectID && (job.JobID == "911" || job.JobID == "915") && name == fixtureJob, nil
}

func postgresLedger(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("HUSKY_TEST_DATABASE_URL is required for PostgreSQL integration")
	}
	config, err := pgx.ParseConfig(dsn)
	must(t, err)
	admin, err := pgx.ConnectConfig(t.Context(), config)
	must(t, err)
	schema := fmt.Sprintf("husky_artifacts_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	_, err = admin.Exec(t.Context(), "CREATE SCHEMA "+quoted)
	must(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		defer admin.Close(ctx)
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	addr, err := url.Parse(dsn)
	must(t, err)
	query := addr.Query()
	query.Set("search_path", schema)
	addr.RawQuery = query.Encode()
	db, err := store.Open(t.Context(), addr.String())
	must(t, err)
	t.Cleanup(db.Close)
	must(t, db.Migrate(t.Context()))
	return db
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestPostgresArtifactLifecycle(t *testing.T) {
	db := postgresLedger(t)
	ctx, pool := t.Context(), db.Pool()
	objects, dir := newTestDirectory(t)
	var fixture struct {
		Workspaces []struct {
			Name   string
			Boards []struct {
				Name       string
				Repository struct{ Instance, ProjectID, Path string }
				Targets    []struct {
					ID, Environment string
					Current         struct {
						SHA, ArtifactID string
						Pipeline        struct{ ID string }
					}
				}
			}
		}
	}
	data, err := os.ReadFile("../../docs/api/control-center-cc01.json")
	must(t, err)
	must(t, json.Unmarshal(data, &fixture))
	boards, runs := make([]store.Board, 2), make([]string, 2)
	var snapshotColumn bool
	must(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'orchestration_dispatches' AND column_name = 'target_config')`).Scan(&snapshotColumn))
	for index, work := range fixture.Workspaces {
		cms, target := work.Boards[0], work.Boards[0].Targets[0]
		w, err := db.CreateWorkspace(ctx, work.Name)
		must(t, err)
		board, err := db.CreateBoard(ctx, w.ID, cms.Name, store.GitLabBinding{
			BaseURL: cms.Repository.Instance, ProjectID: cms.Repository.ProjectID, ProjectPath: cms.Repository.Path,
			CredentialRef: "env:HUSKY_CC08_FIXTURE_CREDENTIAL",
		}, store.SettingsPatch{})
		must(t, err)
		boards[index] = board
		ci, err := json.Marshal(map[string]any{"triggerMode": "after_merge", "deploymentJob": fixtureJob,
			"artifactPaths": []string{fixturePath, fixtureOther}})
		must(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO deployment_line_configs (board_id, revision, topology)
			SELECT board_id, 2, jsonb_set(topology, '{targets}', (SELECT jsonb_agg(
			CASE WHEN element.value->>'id' = $3 THEN element.value || jsonb_build_object('ci', $2::jsonb)
			ELSE element.value END ORDER BY element.ordinality) FROM jsonb_array_elements(topology->'targets') WITH ORDINALITY element))
			FROM deployment_line_configs WHERE board_id = $1 AND revision = 1`, board.ID, ci, target.ID)
		must(t, err)
		// Keep the board on configuration 1 to prove the intake uses the run's frozen CI settings.
		must(t, pool.QueryRow(ctx, `INSERT INTO orchestration_runs (board_id, list_id, environment, snapshot, base_ref,
			preview_ref, candidate_sha, created_at, status, line_id, stage_id, target_id, target_environment, config_revision, artifact_id)
			SELECT l.board_id, l.id, 'DEV', '{}', 'refs/heads/main', $2, $3, clock_timestamp(), 'succeeded', 'default', 'dev', $4, $5, 2, $6
			FROM board_lists l WHERE l.board_id = $1 AND l.kind = 'dev' RETURNING id::text`, board.ID,
			fmt.Sprintf("%s-%d", fixtureRef, index), target.Current.SHA, target.ID, target.Environment, target.Current.ArtifactID).Scan(&runs[index]))
	}
	board, other := boards[0], boards[1]
	dev := fixture.Workspaces[0].Boards[0].Targets[0]
	op := "cc08-ordinary"
	_, err = pool.Exec(ctx, `INSERT INTO orchestration_dispatches (operation_id, board_id, run_id, candidate_ref, candidate_sha, environment,
		target_environment, dispatch_started_at) VALUES ($1, $2, $3, $4, $5, 'DEV', $6, clock_timestamp())`,
		op, board.ID, runs[0], fixtureRef, dev.Current.SHA, dev.Environment)
	must(t, err)
	if snapshotColumn {
		_, err = pool.Exec(ctx, `UPDATE orchestration_dispatches SET target_config = r.target_config FROM orchestration_runs r
			WHERE orchestration_dispatches.operation_id = $1 AND orchestration_dispatches.run_id = r.id`, op)
		must(t, err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO orchestration_deployments (operation_id, status, started_at) VALUES ($1, 'deploying', clock_timestamp())`, op)
	must(t, err)
	job := JobIdentity{ProjectID: board.Repository.ProjectID, PipelineID: dev.Current.Pipeline.ID, JobID: "911",
		Ref: fixtureRef, SHA: dev.Current.SHA, Environment: dev.Environment}
	foreignJob, wrongPipeline, wrongJob, wrongRef, wrongEnvironment := job, job, job, job, job
	foreignJob.ProjectID = other.Repository.ProjectID
	wrongPipeline.PipelineID = "8080"
	wrongJob.JobID = "912"
	wrongRef.Ref = "refs/heads/main"
	wrongEnvironment.Environment = "production"
	runner := fixtureRunner{issuer: fixture.Workspaces[0].Boards[0].Repository.Instance,
		jobs: map[string]JobIdentity{"deployment": job, "different-repo": foreignJob, "different-pipeline": wrongPipeline,
			"different-job": wrongJob, "different-ref": wrongRef, "different-environment": wrongEnvironment}}
	s := &Service{pool: pool, objects: objects, maxBytes: 64, retention: defaultRetention, audience: fixtureAudience, runner: runner}
	srv, err := server.New(db, server.Options{Identity: scopedReaders{}, Authorization: scopedReaders{}})
	must(t, err)
	s.RegisterRoutes(srv)
	readPath := func(boardID, runID string) string {
		return fmt.Sprintf("/api/v1/boards/%s/runs/%s/artifacts", boardID, runID)
	}
	base := readPath(board.ID, runs[0])
	read := func(path, workspace string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("X-Test-Workspace", workspace)
		return checkResponse(t, srv, r, want)
	}
	const content = "\x00Husky deployment artifact\xff"
	uploadRequest := func(identity, requestedPath, body string, id int) *http.Request {
		r := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/internal/deployments/%s/artifacts/10000000-0000-4000-8000-%012d?%s",
			op, id, url.Values{"path": {requestedPath}}.Encode()), strings.NewReader(body))
		if identity != "" {
			r.Header.Set("Authorization", "Bearer "+identity)
		}
		r.Header.Set("Content-Type", "application/octet-stream")
		r.Header.Set("X-Artifact-SHA256", fmt.Sprintf("%x", sha256.Sum256([]byte(body))))
		return r
	}
	put := func(identity, requestedPath, body string, id, want int, code string) *httptest.ResponseRecorder {
		t.Helper()
		out := checkResponse(t, srv, uploadRequest(identity, requestedPath, body, id), want)
		if code != "" && !strings.Contains(out.Body.String(), `"code":"`+code+`"`) {
			t.Fatalf("upload response %s missing %s", out.Body, code)
		}
		return out
	}
	put("", fixturePath, content, 1, 401, "unauthenticated")
	put("malformed", fixturePath, content, 1, 401, "unauthenticated")
	put("different-repo", fixturePath, content, 1, 403, "forbidden")
	put("deployment", fixturePath, content, 1, 409, "artifact_operation_pending")
	_, err = pool.Exec(ctx, `UPDATE orchestration_deployments SET pipeline_id = $2 WHERE operation_id = $1`, op, job.PipelineID)
	must(t, err)
	for _, identity := range []string{"different-pipeline", "different-job", "different-ref", "different-environment"} {
		put(identity, fixturePath, content, 1, 403, "forbidden")
	}
	put("deployment", "dist/unsafe.txt", content, 1, 403, "forbidden")
	put("deployment", "dist/../unsafe.txt", content, 1, 403, "forbidden")
	put("deployment", fixturePath, strings.Repeat("x", 65), 1, 413, "artifact_too_large")
	broken := uploadRequest("deployment", fixturePath, content, 1)
	broken.Body = io.NopCloser(interruptedReader{strings.NewReader(content[:3])})
	checkResponse(t, srv, broken, 422)
	s.objects = brokenStorage{objects}
	put("deployment", fixturePath, content, 1, 503, "artifact_storage_unavailable")
	s.objects = objects
	var page artifactPage
	must(t, json.Unmarshal(read(base, board.WorkspaceID, 200).Body.Bytes(), &page))
	if page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("incomplete transfer appeared in %+v", page)
	}
	must(t, s.cleanup(ctx))
	entries, err := os.ReadDir(dir)
	must(t, err)
	if len(entries) != 0 {
		t.Fatalf("aborted staging files remaining: %v", entries)
	}

	// Two valid concurrent sends converge on one receipt.
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			out := httptest.NewRecorder()
			srv.ServeHTTP(out, uploadRequest("deployment", fixturePath, content, 1))
			responses <- out
		}()
	}
	first, second := <-responses, <-responses
	if first.Code+second.Code != 401 || (first.Code != 201 && second.Code != 201) {
		t.Fatalf("duplicate statuses %d/%d: %s / %s", first.Code, second.Code, first.Body, second.Body)
	}
	var saved, repeated Artifact
	must(t, json.Unmarshal(first.Body.Bytes(), &saved))
	must(t, json.Unmarshal(second.Body.Bytes(), &repeated))
	if saved.ID == "" || saved != repeated || saved.State != "available" || saved.CandidateID != runs[0] ||
		saved.TargetID != dev.ID || saved.DeploymentArtifactID != "" {
		t.Fatalf("unexpected receipt: %+v / %+v", saved, repeated)
	}
	put("deployment", fixturePath, "different", 1, 409, "artifact_content_conflict")
	alias := put("deployment", fixturePath, content, 2, 200, "")
	must(t, json.Unmarshal(alias.Body.Bytes(), &repeated))
	if repeated.ID != saved.ID {
		t.Fatalf("different ID returned for same bytes/path: %+v", repeated)
	}
	put("deployment", fixtureOther, content, 2, 409, "artifact_content_conflict")
	put("deployment", fixtureOther, "second", 3, 201, "")
	var status string
	must(t, pool.QueryRow(ctx, `SELECT status FROM orchestration_deployments WHERE operation_id = $1`, op).Scan(&status))
	if status != "deploying" {
		t.Fatalf("receipt changed deployment state to %s", status)
	}

	read(base, "", 401)
	read(readPath(other.ID, runs[1]), board.WorkspaceID, 404)
	read(readPath(board.ID, runs[1]), board.WorkspaceID, 404)
	read(readPath(other.ID, runs[1])+"/"+saved.ID+"/download", other.WorkspaceID, 404)
	must(t, json.Unmarshal(read(readPath(other.ID, runs[1]), other.WorkspaceID, 200).Body.Bytes(), &page))
	if page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("old run should have an empty attachment list: %+v", page)
	}
	page = artifactPage{}
	filtered := base + "?limit=1&targetId=" + dev.ID
	must(t, json.Unmarshal(read(filtered, board.WorkspaceID, 200).Body.Bytes(), &page))
	if len(page.Items) != 1 || page.Items[0].Path != fixtureOther || page.NextCursor == "" {
		t.Fatalf("first page %+v", page)
	}
	read(base+"?cursor="+page.NextCursor, board.WorkspaceID, 400)
	var tail artifactPage
	must(t, json.Unmarshal(read(filtered+"&cursor="+page.NextCursor, board.WorkspaceID, 200).Body.Bytes(), &tail))
	if len(tail.Items) != 1 || tail.Items[0].ID != saved.ID || tail.NextCursor != "" {
		t.Fatalf("second page %+v", tail)
	}
	_, err = pool.Exec(ctx, `UPDATE orchestration_deployments SET status = 'succeeded', evidence = jsonb_build_object('artifactId', $2::text)
		WHERE operation_id = $1`, op, dev.Current.ArtifactID)
	must(t, err)
	must(t, json.Unmarshal(put("deployment", fixturePath, content, 1, 200, "").Body.Bytes(), &repeated))
	if repeated.DeploymentArtifactID != dev.Current.ArtifactID {
		t.Fatalf("missing confirmed deployment proof: %+v", repeated)
	}
	download := base + "/" + saved.ID + "/download"
	out := read(download, board.WorkspaceID, 200)
	_, attachment, err := mime.ParseMediaType(out.Header().Get("Content-Disposition"))
	must(t, err)
	if out.Body.String() != content || out.Header().Get("X-Artifact-SHA256") != saved.SHA256 ||
		out.Header().Get("Content-Type") != "application/octet-stream" || out.Header().Get("Content-Length") != fmt.Sprint(len(content)) ||
		attachment["filename"] != "版本 manifest.json" {
		t.Fatalf("invalid download: %s, %q", out.Header(), out.Body.String())
	}
	// HA-AC08: a live object that vanishes on a verified root is reported and
	// recorded for review, on download and again when cleanup expires it.
	var vanished string
	must(t, pool.QueryRow(ctx, `SELECT object_key::text FROM deployment_artifacts WHERE id = $1`, saved.ID).Scan(&vanished))
	data, err = os.ReadFile(filepath.Join(dir, vanished))
	must(t, err)
	must(t, os.Remove(filepath.Join(dir, vanished)))
	read(download, board.WorkspaceID, 503)
	must(t, os.WriteFile(filepath.Join(dir, vanished), data, 0600))
	var key string
	must(t, pool.QueryRow(ctx, `UPDATE deployment_artifacts
		SET received_at = clock_timestamp() - interval '2 days', expires_at = clock_timestamp() - interval '1 day'
		WHERE id = $1 RETURNING object_key::text`, saved.ID).Scan(&key))
	read(download, board.WorkspaceID, 410)
	must(t, os.Remove(filepath.Join(dir, key)))
	must(t, s.cleanup(ctx))
	var anomalies string
	must(t, pool.QueryRow(ctx, `SELECT string_agg(kind, ',' ORDER BY kind) FROM deployment_artifact_anomalies WHERE object_key = $1`, key).Scan(&anomalies))
	if anomalies != "missing_on_cleanup,missing_on_download" {
		t.Fatalf("anomalies %q", anomalies)
	}
	must(t, s.cleanup(ctx))
	read(download, board.WorkspaceID, 410)
	if _, _, err = objects.Open(ctx, key); !os.IsNotExist(err) {
		t.Fatalf("expired object still present: %v", err)
	}
	must(t, json.Unmarshal(put("deployment", fixturePath, content, 1, 200, "").Body.Bytes(), &repeated))
	if repeated.State != "expired" || repeated.ID != saved.ID || repeated.SHA256 != saved.SHA256 {
		t.Fatalf("expired receipt not retained: %+v", repeated)
	}

	// A release may share the source run while holding its own operation, target,
	// job and pipeline. Before confirmation the pipeline is on the release job.
	if !snapshotColumn {
		_, err = pool.Exec(ctx, `ALTER TABLE orchestration_dispatches ADD COLUMN target_config jsonb`)
		must(t, err)
	}
	op = "cc08-publication"
	formal := job
	formal.PipelineID, formal.JobID, formal.Ref, formal.Environment = "1717", "915", "refs/heads/main", "production"
	runner.jobs["publication"] = formal
	_, err = pool.Exec(ctx, `INSERT INTO orchestration_dispatches (operation_id, board_id, run_id, candidate_ref, candidate_sha, environment,
		target_environment, dispatch_started_at, publication, target_config)
		VALUES ($1, $2, $3, $4, $5, 'PROD', $6, clock_timestamp(), true, jsonb_build_object('targetId', 'prod', 'environment', $6::text,
		'ci', jsonb_build_object('deploymentJob', $7::text, 'artifactPaths', jsonb_build_array($8::text))))`,
		op, board.ID, runs[0], formal.Ref, formal.SHA, formal.Environment, fixtureJob, fixturePath)
	must(t, err)
	put("publication", fixturePath, content, 1, 409, "artifact_operation_pending")
	_, err = pool.Exec(ctx, `WITH approval AS (
		INSERT INTO release_approvals (board_id, list_id, release_key, run_id, candidate_sha, artifact_id, actor_id, uat_deployment)
		SELECT board_id, list_id, 'fixture', id::text, candidate_sha, artifact_id, 'fixture', '{}' FROM orchestration_runs WHERE id = $1
		RETURNING id, board_id, list_id, run_id, candidate_sha, artifact_id
	)
	INSERT INTO release_publish_jobs (board_id, list_id, approval_id, run_id, artifact_id, requested_by, candidate, deployments, phase, main_sha)
	SELECT board_id, list_id, id, run_id, artifact_id, 'fixture', '{}', jsonb_build_array(jsonb_build_object('operationId', $2::text,
		'pipeline', jsonb_build_object('id', $3::text))), 'deploying', candidate_sha FROM approval`, runs[0], op, formal.PipelineID)
	must(t, err)
	result := put("publication", fixturePath, content, 1, 201, "")
	var published Artifact
	must(t, json.Unmarshal(result.Body.Bytes(), &published))
	if published.ID == saved.ID || published.OperationID != op || published.TargetID != "prod" || published.PipelineID != formal.PipelineID ||
		published.RunID != saved.RunID || published.DeploymentArtifactID != "" {
		t.Fatalf("incorrect publication receipt: %+v", published)
	}
	must(t, json.Unmarshal(read(base+"?targetId=prod", board.WorkspaceID, 200).Body.Bytes(), &tail))
	if len(tail.Items) != 1 || tail.Items[0].ID != published.ID {
		t.Fatalf("publication filter returned %+v", tail)
	}
}

func checkResponse(t *testing.T, srv http.Handler, r *http.Request, want int) *httptest.ResponseRecorder {
	t.Helper()
	out := httptest.NewRecorder()
	srv.ServeHTTP(out, r)
	if out.Code != want {
		t.Fatalf("%s %s: HTTP %d, want %d (%s)", r.Method, r.URL, out.Code, want, out.Body)
	}
	return out
}
