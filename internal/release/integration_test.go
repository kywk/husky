package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/board"
	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/provider"
	"husky/internal/server"
	"husky/internal/store"
)

func TestPostgresDefaultBatchUsesAssignmentOrderAndMembership(t *testing.T) {
	db := releaseDatabase(t)
	f := seedRelease(t, db, newReleaseGit(t), "production")
	ctx := t.Context()
	tx, err := db.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	// Keep the source list unchanged so a physical-list fallback is observable.
	if _, err := tx.Exec(ctx, `UPDATE deployment_line_assignments SET position=1-position
		WHERE board_id=$1 AND release_list_id=$2`, f.boardID, f.listID); err != nil {
		t.Fatal(err)
	}
	list, _, err := readList(ctx, tx, f.boardID, f.listID)
	if err != nil || list.binding != nil || len(list.Cards) != 2 || list.Cards[0].ID != f.cards[1].CardID {
		t.Fatalf("default batch order: %+v (%v)", list, err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM deployment_line_assignments WHERE board_id=$1 AND release_list_id=$2`,
		f.boardID, f.listID); err != nil {
		t.Fatal(err)
	}
	list, _, err = readList(ctx, tx, f.boardID, f.listID)
	if err != nil || len(list.Cards) != 0 {
		t.Fatalf("empty batch: %+v (%v)", list, err)
	}
}

func TestPublishRecoversAfterMainFastForward(t *testing.T) {
	db := releaseDatabase(t)
	g := newReleaseGit(t)
	const production = "production"
	fixture := seedRelease(t, db, g, production)
	ledger := orchestration.NewStore(db.Pool())
	state := NewStore(db, ledger)
	api := releaseAPI(t, db, state)
	approval := callRelease[Approval](t, api, http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
	request := PublishRequest{Selection: fixture.selection, ApprovalID: approval.ID}
	started := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	if started.Status != Queued || started.ApprovalID != approval.ID || started.RequestedBy != "development-admin" {
		t.Fatalf("publish accepted as %+v", started)
	}

	ci := &releaseCI{guard: ledger, attempts: make(map[string]domain.DeploymentAttempt)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	crashingGit := interruptAfterPush{Git: g.executor, cancel: cancel}
	firstWorker := NewWorker(state, g, crashingGit, ci, WorkerOptions{})
	if err := firstWorker.RunOnce(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted worker returned %v", err)
	}
	if got := g.main(t); got != g.candidate {
		t.Fatalf("main after interruption = %s, want %s", got, g.candidate)
	}
	var persistedPhase phase
	if err := db.Pool().QueryRow(t.Context(), `SELECT phase FROM release_publish_jobs WHERE id=$1`, started.ID).Scan(&persistedPhase); err != nil || persistedPhase != phaseApplyingMain {
		t.Fatalf("persisted phase = %s, %v", persistedPhase, err)
	}
	var localID string
	if err := db.Pool().QueryRow(t.Context(), `SELECT id FROM board_lists WHERE board_id=$1 AND kind='local'`, fixture.boardID).Scan(&localID); err != nil {
		t.Fatal(err)
	}
	if locked := callRelease[map[string]string](t, api, http.MethodPatch,
		"/api/v1/boards/"+fixture.boardID+"/cards/"+fixture.cards[0].CardID,
		domain.MoveCard{ExpectedRevision: 1, DestinationListID: localID}, http.StatusConflict); locked["code"] != "release_publishing" {
		t.Fatalf("changed a release after its main update was reserved: %+v", locked)
	}
	g.advanceMain(t)
	if _, err := db.Pool().Exec(t.Context(), `UPDATE release_publish_jobs
		SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, started.ID); err != nil {
		t.Fatal(err)
	}

	state = NewStore(db, orchestration.NewStore(db.Pool()))
	resumed := NewWorker(state, g, g.executor, ci, WorkerOptions{})
	runReleaseStep(t, resumed)
	if after, err := state.readPublish(t.Context(), started.ID); err != nil || after.MainSHA != g.candidate {
		t.Fatalf("recovered main result = %+v, %v", after, err)
	}
	runReleaseStep(t, resumed) // Pin the SHA and persist the dispatch operation.
	runReleaseStep(t, resumed) // The pipeline starts, but the worker loses its response.
	if len(ci.requests) != 1 {
		t.Fatalf("expected one dispatched production operation, got %d", len(ci.requests))
	}
	competing := ci.requests[0]
	competing.OperationID += "-competing"
	competing.TargetEnvironment = production
	err := pgx.BeginFunc(t.Context(), db.Pool(), func(tx pgx.Tx) error {
		return ledger.RegisterDispatch(t.Context(), tx, fixture.boardID, competing)
	})
	if !errors.Is(err, orchestration.ErrTargetBusy) {
		t.Fatalf("production target was not reserved during reconciliation: %v", err)
	}
	makePublishDue(t, db, started.ID)
	runReleaseStep(t, resumed) // Reconcile the same operation. A mismatched artifact pauses the job.
	retryable := callRelease[Publish](t, api, http.MethodGet, "/api/v1/publishes/"+started.ID, nil, http.StatusOK)
	if retryable.Status != Retryable || retryable.MainSHA != g.candidate || retryable.Code != "production_evidence_mismatch" || len(ci.requests) != 1 {
		t.Fatalf("expected preserved main and retryable deployment, got %+v with %d starts", retryable, len(ci.requests))
	}
	var closed, recorded bool
	err = db.Pool().QueryRow(t.Context(), `SELECT closed_at IS NOT NULL,
		EXISTS (SELECT 1 FROM orchestration_deployments WHERE operation_id=d.operation_id)
		FROM orchestration_dispatches d WHERE operation_id=$1`, ci.requests[0].OperationID).Scan(&closed, &recorded)
	if err != nil || !closed || recorded {
		t.Fatalf("rejected production operation: closed=%v recorded=%v err=%v", closed, recorded, err)
	}
	if locked := callRelease[map[string]any](t, api, http.MethodPatch, "/api/v1/boards/"+fixture.boardID+"/settings",
		map[string]string{"productionEnvironment": "another-environment"}, http.StatusConflict); locked["code"] != "release_publishing" {
		t.Fatalf("changed the deployment target of an active release: %+v", locked)
	}
	if got := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted); got.ID != started.ID || got.Status != Publishing {
		t.Fatalf("retry did not resume the same publish: %+v", got)
	}

	// The branch moved after main advanced. It must remain active for a later release.
	gitCommand(t, g.remote, "update-ref", fixture.cards[1].BranchRef, g.next, g.candidate)
	if _, err := db.Pool().Exec(t.Context(), `UPDATE cards SET sha=$2 WHERE id=$1`, fixture.cards[1].CardID, g.next); err != nil {
		t.Fatal(err)
	}
	runReleaseStep(t, resumed)
	runReleaseStep(t, resumed)
	makePublishDue(t, db, started.ID)
	runReleaseStep(t, resumed)
	runReleaseStep(t, resumed)
	if got := g.main(t); got != g.next {
		t.Fatalf("worker rewrote main after recovery: %q", got)
	}
	if len(ci.requests) != 2 || ci.requests[0].OperationID == ci.requests[1].OperationID {
		t.Fatalf("dispatch attempt identities: %+v", ci.requests)
	}
	var currentOperation string
	err = db.Pool().QueryRow(t.Context(), `SELECT operation_id FROM orchestration_physical_versions
		WHERE board_id=$1 AND target_environment=$2`, fixture.boardID, production).Scan(&currentOperation)
	if err != nil || currentOperation != ci.requests[1].OperationID {
		t.Fatalf("production target version is %q, %v", currentOperation, err)
	}
	for _, req := range ci.requests {
		if req.CandidateRef != "refs/heads/preview/production/"+started.ID || req.CandidateSHA != g.candidate ||
			req.ArtifactID != approval.ArtifactID || req.RunID != approval.RunID || req.Environment != domain.EnvPROD {
			t.Fatalf("production request escaped the approval: %+v", req)
		}
	}
	if _, found, err := g.LookupRef(t.Context(), g.repo, ci.requests[1].CandidateRef); err != nil || found {
		t.Fatalf("production preview was not cleaned up: %v, %v", found, err)
	}

	completed := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	if completed.ID != started.ID || completed.Status != Succeeded || completed.ArchiveID != started.ID {
		t.Fatalf("idempotent publish response = %+v", completed)
	}
	gitCommand(t, g.remote, "update-ref", "-d", fixture.cards[0].BranchRef)
	gitCommand(t, g.remote, "update-ref", "refs/heads/husky/release/r1", g.next)
	archivePath := "/api/v1/boards/" + fixture.boardID + "/archives"
	archives := callRelease[[]Archive](t, api, http.MethodGet, archivePath, nil, http.StatusOK)
	if len(archives) != 1 {
		t.Fatalf("expected one archive, got %+v", archives)
	}
	archived := archives[0]
	if archived.ProductionDeployment == nil || archived.MainSHA != g.candidate || archived.CandidateSHA != g.candidate ||
		archived.ArtifactID != approval.ArtifactID || archived.ProductionDeployment.ArtifactID != approval.ArtifactID ||
		archived.UATDeployment.DeploymentID != "uat-deployed" || archived.Approval.ID != approval.ID ||
		len(archived.Cards) != 2 || archived.Cards[0] != fixture.cards[0] || archived.Cards[1] != fixture.cards[1] {
		t.Fatalf("immutable release archive = %+v", archived)
	}
	ticketPath := "/api/v1/workspaces/" + fixture.workspaceID + "/tickets/" + fixture.cards[0].TicketKey
	tickets := callRelease[[]struct {
		Archives []Archive `json:"archives"`
	}](t, api, http.MethodGet, ticketPath, nil, http.StatusOK)
	if len(tickets) != 1 || len(tickets[0].Archives) != 1 || tickets[0].Archives[0].ID != archived.ID {
		t.Fatalf("ticket summary did not link the release archive: %+v", tickets)
	}
	var newerList domain.ListKind
	var stillActive bool
	err = db.Pool().QueryRow(t.Context(), `SELECT l.kind, c.archived_at IS NULL FROM cards c JOIN board_lists l ON l.id=c.list_id WHERE c.id=$1`,
		fixture.cards[1].CardID).Scan(&newerList, &stillActive)
	if err != nil || newerList != domain.ListLocal || !stillActive {
		t.Fatalf("newer commit is no longer available: %s, %v, %v", newerList, stillActive, err)
	}

	callReleaseAs(t, api, "repo-reader", http.MethodGet, "/api/v1/publishes/"+started.ID, nil, http.StatusOK)
	callReleaseAs(t, api, "repo-reader", http.MethodPost, fixture.path("publish"), request, http.StatusForbidden)
	callReleaseAs(t, api, "workspace-only", http.MethodGet, "/api/v1/publishes/"+started.ID, nil, http.StatusNotFound)
	callReleaseAs(t, api, "other-workspace", http.MethodGet, "/api/v1/publishes/"+started.ID, nil, http.StatusNotFound)
	callReleaseAs(t, api, "other-workspace", http.MethodGet, archivePath, nil, http.StatusNotFound)
	callReleaseAs(t, api, "other-workspace", http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusNotFound)
}

func TestPublishRequiresRevalidationAfterDrift(t *testing.T) {
	db := releaseDatabase(t)
	g := newReleaseGit(t)
	fixture := seedRelease(t, db, g, "")
	state := NewStore(db, nil)
	api := releaseAPI(t, db, state)
	wrong := fixture.selection
	wrong.ArtifactID = "different-immutable-artifact"
	if result := callRelease[map[string]string](t, api, http.MethodPost, fixture.path("approvals"), wrong, http.StatusConflict); result["code"] != "uat_not_current" {
		t.Fatalf("unexpected wrong artifact response: %+v", result)
	}
	approval := callRelease[Approval](t, api, http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
	request := PublishRequest{Selection: fixture.selection}
	started := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	gitCommand(t, g.remote, "update-ref", "refs/heads/main", g.unrelated, g.base)
	runReleaseStep(t, NewWorker(state, g, g.executor, nil, WorkerOptions{}))
	result := callRelease[Publish](t, api, http.MethodGet, "/api/v1/publishes/"+started.ID, nil, http.StatusOK)
	if result.Status != RevalidationRequired || result.Code != "main_changed" || g.main(t) != g.unrelated || result.MainSHA != "" {
		t.Fatalf("main drift result = %+v", result)
	}
	var requeued, approvalPreserved bool
	err := db.Pool().QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM rebuild_intents WHERE list_id=$1),
		EXISTS (SELECT 1 FROM release_approvals WHERE id=$2)`, fixture.listID, approval.ID).Scan(&requeued, &approvalPreserved)
	if err != nil || !requeued || !approvalPreserved {
		t.Fatalf("drift should enqueue a new candidate and retain the approval: %v, %v, %v", requeued, approvalPreserved, err)
	}
	if got := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted); got.Status != RevalidationRequired || got.ID != started.ID {
		t.Fatalf("stale candidate was queued again: %+v", got)
	}
}

func TestPostgresNamedReleaseAudit(t *testing.T) {
	for _, actors := range []struct{ approver, publisher string }{
		{"member-a", "member-b"},
		{"member-b", "member-a"},
	} {
		t.Run(actors.approver, func(t *testing.T) {
			db := releaseDatabase(t)
			g := newReleaseGit(t)
			fixture := seedRelease(t, db, g, "")
			state := NewStore(db, nil)
			api, err := server.New(db, server.Options{Identity: releaseIdentity{}, NamedUsersAreGlobalAdmins: true})
			if err != nil {
				t.Fatal(err)
			}
			RegisterRoutes(api, state)
			board.Register(api, db)

			callReleaseAs(t, api, actors.approver, http.MethodGet, fixture.path("legacy-candidates"), nil, http.StatusOK)
			approved := callReleaseForSubject[Approval](t, api, actors.approver, http.MethodPost, fixture.path("approvals"),
				fixture.selection, http.StatusCreated)
			if approved.ActorID != actors.approver {
				t.Fatalf("approval actor: %+v", approved)
			}
			request := PublishRequest{Selection: fixture.selection, ApprovalID: approved.ID}
			started := callReleaseForSubject[Publish](t, api, actors.publisher, http.MethodPost, fixture.path("publish"),
				request, http.StatusAccepted)
			if started.RequestedBy != actors.publisher || started.ApprovalID != approved.ID {
				t.Fatalf("publish requester: %+v", started)
			}
			worker := NewWorker(state, g, g.executor, nil, WorkerOptions{})
			runReleaseStep(t, worker) // Fast-forward main to the approved candidate.
			runReleaseStep(t, worker) // Archive the exact approved release.
			completed := callReleaseForSubject[Publish](t, api, actors.approver, http.MethodGet,
				"/api/v1/publishes/"+started.ID, nil, http.StatusOK)
			if completed.Status != Succeeded || completed.RequestedBy != actors.publisher {
				t.Fatalf("publish receipt: %+v", completed)
			}
			archives := callReleaseForSubject[[]Archive](t, api, actors.publisher, http.MethodGet,
				"/api/v1/boards/"+fixture.boardID+"/archives", nil, http.StatusOK)
			if len(archives) != 1 || archives[0].Approval.ID != approved.ID || archives[0].Approval.ActorID != actors.approver ||
				archives[0].PublishedBy != actors.publisher || archives[0].MainSHA != approved.SHA {
				t.Fatalf("release archive: %+v", archives)
			}
		})
	}
}

func releaseDatabase(t *testing.T) *store.Store {
	t.Helper()
	baseURL := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL to exercise the release API and worker with PostgreSQL")
	}
	root, err := store.Open(t.Context(), baseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(root.Close)
	schema := fmt.Sprintf("release_test_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := root.Pool().Exec(t.Context(), "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := root.Pool().Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("drop fixture schema: %v", err)
		}
	})
	parsed, err := url.Parse(baseURL)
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

type releaseFixture struct {
	workspaceID, boardID, listID string
	selection                    Selection
	cards                        []domain.CardSnapshot
}

func (f releaseFixture) path(verb string) string { return "/api/v1/releases/" + f.listID + "/" + verb }

func seedRelease(t *testing.T, db *store.Store, g releaseGit, prod string) releaseFixture {
	t.Helper()
	ctx := t.Context()
	workspace, err := db.CreateWorkspace(ctx, "Release test")
	if err != nil {
		t.Fatal(err)
	}
	board, err := db.CreateBoard(ctx, workspace.ID, "Sample", store.GitLabBinding{
		BaseURL: "http://127.0.0.1:9001", ProjectID: g.repo.ProjectID, CredentialRef: "env:HUSKY_RELEASE_FIXTURE_TOKEN",
	}, store.SettingsPatch{ProductionEnvironment: &prod})
	if err != nil {
		t.Fatal(err)
	}
	// operation ID 與 preview ref 在資料庫內唯一；多看板測試以專案區分。
	uatOperation, uatRef := "confirmed-uat", "refs/heads/preview/release/r1/confirmed"
	if g.repo.ProjectID != "1" {
		uatOperation, uatRef = uatOperation+"-"+g.repo.ProjectID, uatRef+"-"+g.repo.ProjectID
	}
	f := releaseFixture{workspaceID: workspace.ID, boardID: board.ID, selection: Selection{ArtifactID: "sha256:" + strings.Repeat("a", 64)}}
	err = pgx.BeginFunc(ctx, db.Pool(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO board_lists (board_id,kind,position,release_key) VALUES ($1,'release',3,'r1') RETURNING id`, board.ID).
			Scan(&f.listID); err != nil {
			return err
		}
		f.cards = []domain.CardSnapshot{
			{BranchRef: "refs/heads/ticket/REL-4", TicketKey: "REL-4", SHA: g.base, BranchPresent: true},
			{BranchRef: "refs/heads/ticket/REL-5", TicketKey: "REL-5", SHA: g.candidate, BranchPresent: true},
		}
		for i := range f.cards {
			card := &f.cards[i]
			if err := tx.QueryRow(ctx, `INSERT INTO cards (board_id,list_id,branch_ref,ticket_key,sha,position)
				VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, board.ID, f.listID, card.BranchRef, card.TicketKey, card.SHA, i).
				Scan(&card.CardID); err != nil {
				return err
			}
		}
		snapshot := domain.RunSnapshot{ListRevision: 1, BaseSHA: g.base, Cards: f.cards}
		if err := tx.QueryRow(ctx, `INSERT INTO orchestration_runs
			(board_id,list_id,release_key,environment,created_at,snapshot,base_ref,preview_ref,candidate_sha,status)
			VALUES ($1,$2,'r1','UAT',clock_timestamp(),$3,'refs/heads/main',$5,$4,'succeeded') RETURNING id`,
			board.ID, f.listID, snapshot, g.candidate, uatRef).Scan(&f.selection.RunID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO orchestration_dispatches
			(operation_id,board_id,run_id,candidate_ref,candidate_sha,environment,target_environment)
			VALUES ($4,$1,$2,$5,$3,'UAT','UAT')`, board.ID, f.selection.RunID, g.candidate, uatOperation, uatRef); err != nil {
			return err
		}
		proof := domain.DeploymentEvidence{Environment: domain.EnvUAT, SHA: g.candidate, ArtifactID: f.selection.ArtifactID,
			DeploymentID: "uat-deployed", Pipeline: domain.Pipeline{ID: "uat-1", URL: "https://gitlab.example/1/-/pipelines/1"}, DeployedAt: time.Now().UTC()}
		if _, err := tx.Exec(ctx, `INSERT INTO orchestration_deployments
			(operation_id,status,started_at,pipeline_id,pipeline_url,deployment_id,evidence)
			VALUES ($5,'succeeded',clock_timestamp(),$1,$2,$3,$4)`, proof.Pipeline.ID, proof.Pipeline.URL, proof.DeploymentID, proof, uatOperation); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO orchestration_environments
			(board_id,environment,state,current_operation_id,last_success_operation_id,observed_target,observation_at)
			VALUES ($1,'UAT','confirmed',$2,$2,'UAT',NULL)`, board.ID, uatOperation); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO workspace_memberships (workspace_id,subject_id) VALUES ($1,'repo-reader'),($1,'workspace-only')`, workspace.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	gitCommand(t, g.remote, "update-ref", f.cards[0].BranchRef, g.base)
	gitCommand(t, g.remote, "update-ref", "refs/heads/husky/release/r1", g.candidate)
	return f
}

type interruptAfterPush struct {
	Git
	cancel context.CancelFunc
}

func (g interruptAfterPush) CompareAndSwapRef(ctx context.Context, repo domain.RepositoryID, update provider.RefUpdate) error {
	if err := g.Git.CompareAndSwapRef(ctx, repo, update); err != nil {
		return err
	}
	g.cancel()
	return context.Canceled
}

func (g releaseGit) LookupRef(ctx context.Context, _ domain.RepositoryID, ref string) (string, bool, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", g.remote, "show-ref", "--verify", "--hash", ref).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 128 {
		return "", false, nil
	}
	return strings.TrimSpace(string(out)), err == nil, err
}

type releaseCI struct {
	guard interface {
		ClaimDispatch(context.Context, domain.RepositoryID, provider.DeploymentRequest) (bool, error)
	}
	requests       []provider.DeploymentRequest
	attempts       map[string]domain.DeploymentAttempt
	succeedOnFirst bool
}

func (c *releaseCI) StartDeployment(ctx context.Context, repo domain.RepositoryID, req provider.DeploymentRequest) (domain.Pipeline, error) {
	claimed, err := c.guard.ClaimDispatch(ctx, repo, req)
	if err != nil || !claimed {
		return domain.Pipeline{}, fmt.Errorf("dispatch not granted: %v", err)
	}
	c.requests = append(c.requests, req)
	number := len(c.requests)
	pipeline := domain.Pipeline{ID: fmt.Sprint(number), URL: fmt.Sprintf("https://gitlab.example/1/-/pipelines/%d", number)}
	proof := domain.DeploymentEvidence{Environment: req.Environment, SHA: req.CandidateSHA, ArtifactID: req.ArtifactID,
		DeployedAt: time.Now().UTC(), DeploymentID: fmt.Sprintf("prod-%d", number), Pipeline: pipeline}
	if number == 1 && !c.succeedOnFirst {
		proof.ArtifactID = "sha256:" + strings.Repeat("b", 64)
	}
	c.attempts[req.OperationID] = domain.DeploymentAttempt{OperationID: req.OperationID, Pipeline: &pipeline,
		Status: domain.DeploymentSucceeded, Evidence: &proof}
	if number == 1 && !c.succeedOnFirst {
		return domain.Pipeline{}, errors.New("lost pipeline response")
	}
	return pipeline, nil
}

func (c *releaseCI) LookupDeployment(_ context.Context, _ domain.RepositoryID, operationID string) (domain.DeploymentAttempt, bool, error) {
	attempt, found := c.attempts[operationID]
	return attempt, found, nil
}

func (c *releaseCI) ObserveEnvironment(context.Context, domain.RepositoryID, domain.Environment) (*domain.DeploymentEvidence, error) {
	return nil, errors.New("release worker must use operation-specific evidence")
}

type releaseIdentity struct{}

func (releaseIdentity) Authenticate(r *http.Request) (domain.Subject, error) {
	return domain.Subject{ID: r.Header.Get("X-Release-Test-Subject")}, nil
}

func releaseAPI(t *testing.T, db *store.Store, state *Store) *server.Server {
	t.Helper()
	srv, err := server.New(db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: "release-test-admin",
		Identity: releaseIdentity{}, Authorization: server.MembershipAuthorization{Store: db,
			ReadRepo: func(_ context.Context, s domain.Subject, _ string, _ domain.RepositoryID) (bool, error) {
				return s.ID == "repo-reader" || s.ID == "other-workspace", nil
			}},
	})
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(srv, state)
	board.Register(srv, db)
	return srv
}

func callRelease[T any](t *testing.T, api http.Handler, method, path string, body any, status int) T {
	t.Helper()
	return callReleaseForSubject[T](t, api, "", method, path, body, status)
}

func callReleaseForSubject[T any](t *testing.T, api http.Handler, actor, method, path string, body any, status int) T {
	t.Helper()
	response := callReleaseAs(t, api, actor, method, path, body, status)
	var result T
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func callReleaseAs(t *testing.T, api http.Handler, actor, method, path string, body any, status int) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(string(payload)))
	if actor == "" {
		req.Header.Set("Authorization", "Bearer release-test-admin")
	} else {
		req.Header.Set("X-Release-Test-Subject", actor)
	}
	res := httptest.NewRecorder()
	api.ServeHTTP(res, req)
	if res.Code != status {
		t.Fatalf("%s %s returned %d, want %d, body %s", method, path, res.Code, status, res.Body)
	}
	return res
}

func runReleaseStep(t *testing.T, worker *Worker) {
	t.Helper()
	if err := worker.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func makePublishDue(t *testing.T, db *store.Store, id string) {
	t.Helper()
	if _, err := db.Pool().Exec(t.Context(), `UPDATE release_publish_jobs SET next_attempt_at=clock_timestamp() WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
}
