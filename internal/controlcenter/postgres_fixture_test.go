package controlcenter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"husky/internal/board"
	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

type acceptanceFixture struct {
	Workspaces []struct {
		ID, Name string
		Boards   []fixtureBoard
	}
	Expected struct {
		Overview struct {
			SixTicketCell struct {
				BoardID, TargetID, SnapshotRunID string
				Total                            int
				Preview                          []string
				Pages                            []struct{ Items []string }
			}
			LocalCell struct {
				BoardID string
				Total   int
				Preview []string
			}
			UnknownCell struct{ BoardID, TargetID, LastSuccessfulRunID string }
			Warning     struct{ BoardID, CardID, RunID, TargetID string }
		}
		Progress []struct {
			WorkspaceID, TicketKey string
			Different              bool
			Services               []struct {
				BoardID, TargetID, Environment string
				CardIDs                        []string
			}
		}
	}
}

type fixtureBoard struct {
	store.Board
	Cards   []struct{ ID, TicketKey, BranchRef, PlannedStage string }
	Targets []struct {
		ID, Environment         string
		Current, LastSuccessful *fixtureVersion
		LatestRun               *struct {
			ID     string
			Status domain.RunStatus
			Steps  []domain.MergeStep
		}
	}
}

type fixtureVersion struct {
	domain.DeploymentEvidence
	RunID   string
	CardIDs []string
}

type postgresFixture struct {
	acceptanceFixture
	db                       *store.Store
	policy                   *fixturePolicy
	workspaces, boards, runs map[string]string
	cards                    map[string]domain.CardSnapshot
}

func openMatrixDatabase(t *testing.T) *store.Store {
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
	schema := fmt.Sprintf("control_center_test_%d", time.Now().UnixNano())
	name := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+name+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema+",public")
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

type fixtureIdentity struct{}

func (fixtureIdentity) Authenticate(r *http.Request) (domain.Subject, error) {
	return domain.Subject{ID: r.Header.Get("X-Test-Actor"), NamedUser: true}, nil
}

type fixturePolicy struct {
	primary string
	hide    string
}

func (p *fixturePolicy) IsWorkspaceMember(_ context.Context, subject domain.Subject, workspace string) (bool, error) {
	return subject.ID != "commerce-only" || workspace == p.primary, nil
}

func (p *fixturePolicy) CanReadRepository(_ context.Context, subject domain.Subject, _ string, repo domain.RepositoryID) (bool, error) {
	return subject.ID != "empty" && (subject.ID != "restricted" || repo.ProjectID != "101") && repo.ProjectID != p.hide, nil
}

func (*fixturePolicy) CanMoveCard(context.Context, domain.Subject, provider.CardMoveScope) (bool, error) {
	return true, nil
}

func (f postgresFixture) api(t *testing.T, pool *pgxpool.Pool) http.Handler {
	t.Helper()
	api, err := server.New(f.db, server.Options{Identity: fixtureIdentity{}, Authorization: f.policy})
	if err != nil {
		t.Fatal(err)
	}
	board.Register(api, f.db)
	handler{api, pool}.registerRoutes()
	return api
}

func seedMatrixDatabase(t *testing.T) postgresFixture {
	t.Helper()
	db := openMatrixDatabase(t)
	f := postgresFixture{db: db, workspaces: make(map[string]string), boards: make(map[string]string),
		cards: make(map[string]domain.CardSnapshot), runs: make(map[string]string)}
	data, err := os.ReadFile("../../docs/api/control-center-cc01.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &f.acceptanceFixture); err != nil {
		t.Fatal(err)
	}
	for _, input := range f.Workspaces {
		workspace, err := db.CreateWorkspace(t.Context(), input.Name)
		if err != nil {
			t.Fatal(err)
		}
		f.workspaces[input.ID] = workspace.ID
		for _, definition := range input.Boards {
			b, err := db.CreateBoard(t.Context(), workspace.ID, definition.Name, store.GitLabBinding{
				BaseURL: definition.Repository.Instance, ProjectID: definition.Repository.ProjectID, ProjectPath: definition.Repository.Path,
				CredentialRef: "env:HUSKY_CC03_FIXTURE_CREDENTIAL",
			}, store.SettingsPatch{})
			if err != nil {
				t.Fatal(err)
			}
			f.boards[definition.ID] = b.ID
			f.seedBoard(t, b, definition)
		}
	}
	f.policy = &fixturePolicy{primary: f.workspaces["commerce"]}
	return f
}

func (f postgresFixture) seedBoard(t *testing.T, b store.Board, definition fixtureBoard) {
	t.Helper()
	var extra domain.DeploymentTopology
	for _, target := range definition.Targets {
		if target.Environment != "DEV" && target.Environment != "SIT" {
			extra.Targets = append(extra.Targets, domain.DeploymentTarget{ID: target.ID, Name: target.Environment, Environment: target.Environment})
			extra.Lines = append(extra.Lines, domain.DeploymentLine{ID: target.ID, Name: target.ID,
				Stages: []domain.DeploymentStage{{ID: target.ID, Name: target.ID, Kind: "deploy", TargetID: target.ID}}})
		}
	}
	if len(extra.Targets) != 0 {
		f.addTopology(t, b.ID, extra)
	}
	ccExec(t, f.db, `
		SELECT control_center_record_observation(board_id, target_environment, 'empty', NULL, now(), 'test', 'infinity')
		  FROM control_center_configured_targets WHERE board_id = $1
	`, b.ID)
	for i, card := range definition.Cards {
		snapshot := domain.CardSnapshot{BranchRef: card.BranchRef, TicketKey: card.TicketKey,
			SHA: strings.Repeat("c", 40), BranchPresent: true}
		snapshot.CardID = ccID(t, f.db, `
			INSERT INTO cards (board_id, list_id, branch_ref, ticket_key, sha, position)
			SELECT board_id, id, $3, $4, $5, $6 FROM board_lists WHERE board_id = $1 AND kind = $2 RETURNING id::text
		`, b.ID, strings.ToLower(card.PlannedStage), snapshot.BranchRef, snapshot.TicketKey, snapshot.SHA, i)
		f.cards[card.ID] = snapshot
	}
	for _, target := range definition.Targets {
		for _, version := range []*fixtureVersion{target.Current, target.LastSuccessful} {
			if version == nil {
				continue
			}
			snapshot := fixtureSnapshot()
			for _, id := range version.CardIDs {
				snapshot.Cards = append(snapshot.Cards, f.cards[id])
			}
			run := f.newRun(t, b.ID, target.ID, target.Environment, snapshot, version.SHA, domain.RunSucceeded, version.DeployedAt, "")
			f.runs[version.RunID] = run
			f.addAttempt(t, run, version.RunID, domain.DeploymentSucceeded, &version.DeploymentEvidence, version.DeployedAt)
		}
		if target.LatestRun == nil {
			continue
		}
		at := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
		snapshot := fixtureSnapshot()
		for _, step := range target.LatestRun.Steps {
			snapshot.Cards = append(snapshot.Cards, f.cards[step.CardID])
		}
		run := f.newRun(t, b.ID, target.ID, target.Environment, snapshot, strings.Repeat("9", 40), target.LatestRun.Status, at, "")
		f.runs[target.LatestRun.ID] = run
		if target.LatestRun.Status == domain.RunAwaitingReconciliation {
			f.addAttempt(t, run, target.LatestRun.ID, domain.DeploymentUnknown, nil, at)
			ccExec(t, f.db, `INSERT INTO orchestration_target_reservations (board_id,target_environment,run_id) VALUES ($1,$2,$3)`,
				b.ID, target.Environment, run)
		}
	}
}

func (f postgresFixture) addTopology(t *testing.T, boardID string, extra domain.DeploymentTopology) {
	t.Helper()
	ccExec(t, f.db, `
		WITH saved AS (
		    INSERT INTO deployment_line_configs (board_id, revision, topology)
		    SELECT c.board_id, c.revision + 1, jsonb_build_object(
		        'targets', topology->'targets' || $2::jsonb, 'lines', topology->'lines' || $3::jsonb)
		      FROM deployment_line_configs c JOIN boards b ON (b.id,b.lines_config_revision)=(c.board_id,c.revision)
		     WHERE c.board_id = $1 RETURNING revision
		)
		UPDATE boards SET lines_config_revision = saved.revision FROM saved WHERE id = $1
	`, boardID, extra.Targets, extra.Lines)
}

func fixtureSnapshot() domain.RunSnapshot {
	return domain.RunSnapshot{ListRevision: 1, BaseSHA: strings.Repeat("1", 40), Cards: []domain.CardSnapshot{}}
}

func (f postgresFixture) newRun(t *testing.T, boardID, targetID, environment string, snapshot domain.RunSnapshot,
	sha string, status domain.RunStatus, at time.Time, candidateID string) string {
	t.Helper()
	var list, line, stage, pinnedTarget, artifact string
	var configRevision *int64
	if candidateID == "" && (environment == "DEV" || environment == "SIT") {
		list = ccID(t, f.db, `SELECT id::text FROM board_lists WHERE board_id = $1 AND kind = $2`, boardID, strings.ToLower(environment))
	} else {
		line, stage, pinnedTarget = targetID, targetID, targetID
		if err := f.db.Pool().QueryRow(t.Context(), `SELECT lines_config_revision FROM boards WHERE id = $1`, boardID).Scan(&configRevision); err != nil {
			t.Fatal(err)
		}
		if candidateID != "" {
			artifact = ccID(t, f.db, `SELECT artifact_id FROM control_center_verified_deployments WHERE run_id = $1 LIMIT 1`, candidateID)
		}
	}
	run := ccID(t, f.db, `
		INSERT INTO orchestration_runs (
		    board_id, list_id, environment, target_environment, created_at, snapshot, base_ref, preview_ref, candidate_sha,
		    status, line_id, stage_id, target_id, config_revision, candidate_run_id, artifact_id
		) VALUES (
		    $1,NULLIF($2,'')::uuid,$3,$3,$4,$5,'refs/heads/main','refs/heads/test/' || gen_random_uuid(),$6,
		    $7,NULLIF($8,''),NULLIF($9,''),NULLIF($10,''),$11,NULLIF($12,'')::uuid,$13
		) RETURNING id::text
	`, boardID, list, environment, at, snapshot, sha, status, line, stage, pinnedTarget, configRevision, candidateID, artifact)
	ordinal := 0
	if snapshot.Upstream != nil {
		ccExec(t, f.db, `INSERT INTO orchestration_merge_steps (run_id,ordinal,kind,input_sha,status) VALUES ($1,0,'upstream',$2,'merged')`, run, snapshot.Upstream.SHA)
		ordinal++
	}
	for _, card := range snapshot.Cards {
		step, files := "merged", []string{}
		if status == domain.RunBlocked {
			step, files = "conflict", []string{"src/returns.ts"}
		}
		ccExec(t, f.db, `
			INSERT INTO orchestration_merge_steps (run_id,ordinal,kind,card_id,input_sha,status,conflict_files)
			VALUES ($1,$2,'card',$3,$4,$5,$6)
		`, run, ordinal, card.CardID, card.SHA, step, files)
		ordinal++
	}
	return run
}

func (f postgresFixture) addAttempt(t *testing.T, run, operation string, status domain.DeploymentStatus, proof *domain.DeploymentEvidence, at time.Time) {
	t.Helper()
	var pipeline, deployment string
	if proof != nil {
		pipeline, deployment = proof.Pipeline.ID, proof.DeploymentID
	}
	ccExec(t, f.db, `
		WITH dispatch AS (
		    INSERT INTO orchestration_dispatches (operation_id,board_id,run_id,candidate_ref,candidate_sha,environment,
		        target_environment,artifact_id,explicit_target,dispatch_started_at,closed_at)
		    SELECT $2,board_id,id,preview_ref,candidate_sha,environment,target_environment,artifact_id,line_id IS NOT NULL,$3::timestamptz - interval '1 minute',
		           CASE WHEN $4 IN ('succeeded','ci_failed','deployment_failed') THEN $3 END
		      FROM orchestration_runs WHERE id = $1 RETURNING operation_id
		)
		INSERT INTO orchestration_deployments (operation_id,status,started_at,finished_at,pipeline_id,deployment_id,evidence)
		SELECT operation_id,$4,$3::timestamptz - interval '1 minute',
		       CASE WHEN $4 IN ('succeeded','ci_failed','deployment_failed') THEN $3 END,$5,$6,$7 FROM dispatch
	`, run, operation, at, status, pipeline, deployment, proof)
}

func ccExec(t *testing.T, db *store.Store, query string, args ...any) {
	t.Helper()
	if _, err := db.Pool().Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func ccID(t *testing.T, db *store.Store, query string, args ...any) string {
	t.Helper()
	var id string
	if err := db.Pool().QueryRow(t.Context(), query, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f postgresFixture) workspacePath(alias string) string {
	return "/api/v1/workspaces/" + f.workspaces[alias]
}

func matrixResponse(ctx context.Context, api http.Handler, path, actor string) *httptest.ResponseRecorder {
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	request.Header.Set("X-Test-Actor", actor)
	response := httptest.NewRecorder()
	api.ServeHTTP(response, request)
	return response
}

func matrixGET[T any](t *testing.T, api http.Handler, path, actor string, status int) T {
	t.Helper()
	response := matrixResponse(t.Context(), api, path, actor)
	if response.Code != status {
		t.Fatalf("%s (%s) returned %d, want %d: %s", path, actor, response.Code, status, response.Body)
	}
	var body T
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}
