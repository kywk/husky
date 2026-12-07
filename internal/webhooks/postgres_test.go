package webhooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/server"
	"husky/internal/store"
)

type databaseFixture struct {
	db                  *store.Store
	local, foreign, cms store.Board
	target, formal      scope
	ctx                 context.Context
	conflict            string
}

func newDatabaseFixture(t *testing.T) databaseFixture {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL to run the PostgreSQL webhook cases")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	admin, err := store.Open(ctx, dsn)
	must(t, err)
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("husky_cc09_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	_, err = admin.Pool().Exec(ctx, "CREATE SCHEMA "+quoted)
	must(t, err)
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, err := admin.Pool().Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE")
		if err != nil {
			t.Error(err)
		}
	})
	parsed, err := url.Parse(dsn)
	must(t, err)
	values := parsed.Query()
	values.Set("search_path", schema)
	parsed.RawQuery = values.Encode()
	db, err := store.Open(ctx, parsed.String())
	must(t, err)
	t.Cleanup(db.Close)
	must(t, db.Migrate(ctx))
	must(t, db.Migrate(ctx))
	data, err := os.ReadFile("../../docs/api/control-center-cc01.json")
	must(t, err)
	var input struct {
		Workspaces []struct {
			ID, Name string
			Boards   []struct {
				ID, Name   string
				Repository domain.Repository
				Cards      []struct{ ID, BranchRef string }
			}
		}
		Expected struct {
			Overview struct {
				Warning struct{ BoardID, TargetID, CardID string }
			}
			Isolation struct{ BoardID, ForeignBoardID string }
		}
	}
	must(t, json.Unmarshal(data, &input))
	warning, isolation := input.Expected.Overview.Warning, input.Expected.Isolation
	boards := make(map[string]store.Board)
	prod := "production"
	f := databaseFixture{db: db, ctx: ctx}
	for _, workspace := range input.Workspaces {
		created, err := db.CreateWorkspace(ctx, workspace.Name)
		must(t, err)
		for _, board := range workspace.Boards {
			real, err := db.CreateBoard(ctx, created.ID, board.Name, store.GitLabBinding{
				CredentialRef: "env:CC09_TEST_GITLAB", WebhookSecretRef: "env:CC09_TEST_HOOK",
				BaseURL: board.Repository.Instance, ProjectID: board.Repository.ProjectID, ProjectPath: board.Repository.Path,
			}, store.SettingsPatch{ProductionEnvironment: &prod})
			must(t, err)
			boards[board.ID] = real
			if board.ID == warning.BoardID {
				for _, card := range board.Cards {
					if card.ID == warning.CardID {
						f.conflict = card.BranchRef
					}
				}
			}
		}
	}
	f.local, f.foreign, f.cms = boards[warning.BoardID], boards[isolation.ForeignBoardID], boards[isolation.BoardID]
	f.target = scope{f.local.ID, warning.TargetID, f.local.WorkspaceID}
	f.formal = scope{f.local.ID, "prod", f.local.WorkspaceID}
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type readOnlyMember struct{}

func (readOnlyMember) Authenticate(r *http.Request) (domain.Subject, error) {
	if r.Header.Get("Authorization") == "Bearer read-only" {
		return domain.Subject{ID: "read-only"}, nil
	}
	return domain.Subject{}, server.ErrUnauthenticated
}

func webhookRequest(t *testing.T, f databaseFixture, srv *server.Server, method, path, identity, body string, status int, response any) string {
	t.Helper()
	request := httptest.NewRequestWithContext(f.ctx, method, path, strings.NewReader(body))
	if identity != "" {
		request.Header.Set("Authorization", "Bearer "+identity)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, request)
	if rec.Code != status {
		t.Fatalf("%s %s returned %d, want %d: %s", method, path, rec.Code, status, rec.Body)
	}
	if response != nil {
		must(t, json.Unmarshal(rec.Body.Bytes(), response))
	}
	if strings.Contains(rec.Body.String(), fixtureKeyRef) || strings.Contains(rec.Body.String(), "signingKeyRef") {
		t.Fatal("response exposed the signing key reference")
	}
	return rec.Body.String()
}

func webhookPath(target scope) string {
	return "/api/v1/boards/" + target.boardID + "/deployment-lines/targets/" + target.targetID + "/webhooks"
}

func endpointsOf(t *testing.T, f databaseFixture, endpointID string) []delivery {
	t.Helper()
	page, err := (registry{pool: f.db.Pool()}).deliveries(f.ctx, f.target, endpointID, "cc09-admin", "100", "")
	must(t, err)
	return page.Items
}

func makeConflict(t *testing.T, f databaseFixture) string {
	t.Helper()
	var runID, cardID string
	ctx := f.ctx
	must(t, pgx.BeginFunc(ctx, f.db.Pool(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO orchestration_runs (board_id, list_id, environment, target_environment,
			created_at, snapshot, base_ref, preview_ref, status)
			SELECT $1, id, 'DEV', 'DEV', statement_timestamp(), '{}', 'refs/heads/main',
			       'refs/heads/preview/' || gen_random_uuid(), 'blocked'
			FROM board_lists WHERE board_id = $1 AND kind = 'dev' RETURNING id`, f.local.ID).Scan(&runID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO cards (board_id, list_id, branch_ref, sha, position)
			SELECT $1, id, $2, 'card-sha', 0 FROM board_lists WHERE board_id = $1 AND kind = 'dev'
			RETURNING id`, f.local.ID, f.conflict).Scan(&cardID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO orchestration_merge_steps
			(run_id, ordinal, kind, card_id, input_sha, status)
			VALUES ($1, 1, 'card', $2, 'card-sha', 'conflict')`, runID, cardID); err != nil {
			return err
		}
		if err := RecordMergeFailure(ctx, tx, runID, time.Now()); err != nil {
			return err
		}
		return RecordMergeFailure(ctx, tx, runID, time.Now())
	}))
	return runID
}

func recordAttempt(t *testing.T, f databaseFixture, runID, operation, target string, status domain.DeploymentStatus, publication, claimed bool) {
	t.Helper()
	must(t, pgx.BeginFunc(f.ctx, f.db.Pool(), func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, `INSERT INTO orchestration_dispatches
			(operation_id, board_id, run_id, candidate_ref, candidate_sha, environment, target_environment,
			 publication, dispatch_started_at, closed_at)
			VALUES ($1, $2, $3, 'refs/heads/main', 'confirmed-sha', $4, $4, $5,
			        CASE WHEN $6 THEN statement_timestamp() END, statement_timestamp())`,
			operation, f.local.ID, runID, target, publication, claimed)
		if err != nil {
			return err
		}
		attempt := domain.DeploymentAttempt{OperationID: operation, Status: status,
			Pipeline: &domain.Pipeline{ID: "501"}, DeploymentID: "601"}
		var pinned string
		if publication {
			pinned = f.formal.targetID
		}
		if err := RecordDeployment(f.ctx, tx, attempt, pinned); err != nil {
			return err
		}
		return RecordDeployment(f.ctx, tx, attempt, pinned)
	}))
}

func TestPostgresWebhookEndpointsAndConditionalOutbox(t *testing.T) {
	f := newDatabaseFixture(t)
	policy, _ := fixturePolicy(t)
	h := handler{ledger: registry{f.db.Pool()}, policy: policy}
	auth := server.MembershipAuthorization{Store: f.db,
		ReadRepo: func(context.Context, domain.Subject, string, domain.RepositoryID) (bool, error) { return true, nil }}
	srv, err := server.New(f.db, server.Options{Identity: readOnlyMember{}, Authorization: auth,
		DevelopmentAdminEnabled: true, DevelopmentAdminToken: "cc09-admin"})
	must(t, err)
	h.mount(srv)
	_, err = f.db.Pool().Exec(f.ctx, `INSERT INTO workspace_memberships (workspace_id, subject_id) VALUES ($1, 'read-only')`, f.local.WorkspaceID)
	must(t, err)
	const admin = "cc09-admin"
	path := webhookPath(f.target)
	api := func(method, path, body string, code int, response any) string {
		t.Helper()
		return webhookRequest(t, f, srv, method, path, admin, body, code, response)
	}
	webhookRequest(t, f, srv, "GET", path, "", "", 401, nil)
	webhookRequest(t, f, srv, "GET", path, "read-only", "", 403, nil)
	webhookRequest(t, f, srv, "GET", webhookPath(scope{boardID: f.foreign.ID, targetID: f.target.targetID}), "read-only", "", 404, nil)
	api("GET", webhookPath(scope{boardID: f.local.ID, targetID: "local"}), "", 404, nil)
	if body := api("GET", path, "", 200, nil); !strings.Contains(body, `"items":[]`) {
		t.Fatalf("old board did not start with an empty webhook list: %s", body)
	}
	body := func(name, destination string, enabled bool, subscribed ...string) string {
		payload, err := json.Marshal(map[string]any{
			"name": name, "url": "https://" + fixtureHost + destination, "events": subscribed,
			"enabled": enabled, "signingKeyRef": fixtureKeyRef,
		})
		must(t, err)
		return string(payload)
	}
	api("POST", path, body("duplicate", "/invalid", true, "merge_failed", "merge_failed"), 400, nil)
	api("POST", path, body("empty", "/invalid", true), 400, nil)
	api("POST", path, strings.Replace(body("unknown host", "/invalid", true, "merge_failed"), fixtureHost, "new.example.test", 1), 400, nil)
	var merged, failed, success, off, prod endpoint
	api("POST", path, body("merge and success", "/merge", true, "merge_failed", "deploy_succeeded"), 201, &merged)
	api("POST", path, body("failures", "/failed", true, "deploy_failed"), 201, &failed)
	api("POST", path, body("success", "/success", true, "deploy_succeeded"), 201, &success)
	api("POST", path, body("paused", "/disabled", false, "merge_failed", "deploy_failed", "deploy_succeeded"), 201, &off)
	api("POST", webhookPath(f.formal), body("production", "/production", true, "deploy_succeeded", "deploy_failed"), 201, &prod)
	if !merged.SigningConfigured || merged.Revision != 1 || success.Revision != 1 {
		t.Fatalf("bad endpoint response: %+v %+v", merged, success)
	}
	runID := makeConflict(t, f)
	recordAttempt(t, f, runID, "match-deploy", "DEV", domain.DeploymentSucceeded, false, true)
	recordAttempt(t, f, runID, "known-failure", "DEV", domain.DeploymentCIFailed, false, true)
	recordAttempt(t, f, runID, "unknown", "DEV", domain.DeploymentUnknown, false, true)
	recordAttempt(t, f, runID, "unstarted", "DEV", domain.DeploymentCIFailed, false, false)
	recordAttempt(t, f, runID, "formal-failure", "production", domain.DeploymentFailed, true, true)
	recordAttempt(t, f, runID, "formal-ok", "production", domain.DeploymentSucceeded, true, true)
	byEndpoint := map[string][]string{
		merged.ID: {"deploy_succeeded", "merge_failed"}, success.ID: {"deploy_succeeded"},
		failed.ID: {"deploy_failed"}, off.ID: {},
	}
	for endpointID, want := range byEndpoint {
		got := []string{}
		for _, row := range endpointsOf(t, f, endpointID) {
			got = append(got, row.Type)
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("endpoint %s received %v, want %v", endpointID, got, want)
		}
	}
	production, err := h.ledger.deliveries(f.ctx, f.formal, prod.ID, admin, "25", "")
	must(t, err)
	if len(production.Items) != 2 || production.Items[0].Type != "deploy_succeeded" || production.Items[1].Type != "deploy_failed" {
		t.Fatalf("incorrect formal routing: %+v", production)
	}
	var payload map[string]any
	must(t, f.db.Pool().QueryRow(f.ctx, `SELECT payload FROM deployment_webhook_events WHERE run_id=$1 AND type='merge_failed'`, runID).
		Scan(&payload))
	if payload["cardId"] == nil || payload["stepOrdinal"] != float64(1) || payload["workspaceId"] != f.local.WorkspaceID ||
		payload["boardId"] != f.local.ID || payload["targetId"] != f.target.targetID || payload["runId"] != runID {
		t.Fatalf("incorrect event attribution: %+v", payload)
	}
	var page deliveryPage
	audit := "/" + merged.ID + "/deliveries"
	api("GET", path+audit+"?limit=1", "", 200, &page)
	if len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("delivery history must be paginated: %+v", page)
	}
	itemID, cursor := page.Items[0].ID, page.NextCursor
	page = deliveryPage{}
	api("GET", path+audit+"?limit=1&cursor="+cursor, "", 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID == itemID || page.NextCursor != "" {
		t.Fatalf("delivery history pagination repeated or omitted a row: %+v", page)
	}
	for _, query := range []string{"?limit=2&cursor=" + cursor, "?limit=1&cursor=" + cursor + "invalid"} {
		if body := api("GET", path+audit+query, "", 400, nil); !strings.Contains(body, "invalid_cursor") {
			t.Fatalf("incorrect cursor failure: %s", body)
		}
	}
	if body := api("GET", path+audit+"?limit=101", "", 400, nil); !strings.Contains(body, "invalid_limit") {
		t.Fatalf("incorrect limit failure: %s", body)
	}
	if _, err := h.ledger.deliveries(f.ctx, f.target, merged.ID, "another-admin", "1", cursor); !errors.Is(err, errInvalidCursor) {
		t.Fatalf("cursor accepted from another administrator: %v", err)
	}
	api("GET", path+"/"+failed.ID+"/deliveries?limit=1&cursor="+cursor, "", 400, nil)
	api("GET", webhookPath(scope{boardID: f.cms.ID, targetID: f.target.targetID})+audit+"?cursor=invalid", "", 404, nil)
	api("GET", webhookPath(scope{boardID: f.foreign.ID, targetID: f.target.targetID})+audit, "", 404, nil)
	api("GET", webhookPath(f.formal)+audit, "", 404, nil)
	update := fmt.Sprintf(`{"name":"updated","url":%q,"events":["merge_failed"],"enabled":true,"expectedRevision":1}`, merged.URL)
	var updated endpoint
	api("PUT", path+"/"+merged.ID, update, 200, &updated)
	if updated.Revision != 2 || !updated.SigningConfigured || endpointsOf(t, f, merged.ID)[0].State != "pending" {
		t.Fatalf("event-only edit changed the existing route or key: %+v", updated)
	}
	if body := api("PUT", path+"/"+merged.ID, update, 409, nil); !strings.Contains(body, `"currentRevision":2`) {
		t.Fatalf("missing current revision: %s", body)
	}
	api("DELETE", path+"/"+merged.ID+"?expectedRevision=1", "", 409, nil)
	api("PUT", path+"/"+merged.ID, strings.NewReplacer("/merge", "/new-route", `"expectedRevision":1`, `"expectedRevision":2`).Replace(update), 200, &updated)
	for _, item := range endpointsOf(t, f, merged.ID) {
		if item.State != "cancelled" || item.EndpointRevision != 1 {
			t.Fatalf("routing edit failed to cancel a pending snapshot: %+v", item)
		}
	}
	api("DELETE", path+"/"+merged.ID+"?expectedRevision=3", "", 204, nil)
	if body := api("GET", path, "", 200, nil); strings.Contains(body, merged.ID) {
		t.Fatal("deleted endpoint in active list")
	}
	if body := api("GET", path+"?includeDeleted=true", "", 200, nil); !strings.Contains(body, merged.ID) || !strings.Contains(body, "deletedAt") {
		t.Fatal("could not discover deleted endpoint's delivery history")
	}
	api("GET", path+audit, "", 200, nil)
	api("POST", path+audit+"/"+itemID+"/retry", "", 409, nil)
	api("DELETE", path+"/"+success.ID+"?expectedRevision=1", "", 204, nil)
	if item := endpointsOf(t, f, success.ID)[0]; item.State != "cancelled" {
		t.Fatalf("deleting an endpoint left a pending delivery: %+v", item)
	}
}

func TestPostgresWebhookDeliveryLeasesAndManualRetry(t *testing.T) {
	f := newDatabaseFixture(t)
	policy, _ := fixturePolicy(t)
	ledger := registry{f.db.Pool()}
	create := func(name string) endpoint {
		t.Helper()
		item, err := ledger.create(f.ctx, f.target, endpointVersion{endpoint: endpoint{
			Name: name, Format: formatHusky, URL: "https://" + fixtureHost + "/" + name, Enabled: true, Events: []string{"merge_failed"},
		}, keyRef: fixtureKeyRef})
		must(t, err)
		return item
	}
	flaky, healthy := create("flaky"), create("healthy")
	makeConflict(t, f)
	first := endpointsOf(t, f, flaky.ID)[0]
	setTime := func(statement string, id string) {
		t.Helper()
		_, err := f.db.Pool().Exec(f.ctx, statement, id)
		must(t, err)
	}
	due := func() {
		setTime(`UPDATE deployment_webhook_deliveries SET next_attempt_at = statement_timestamp() - interval '1 second' WHERE id = $1`, first.ID)
	}
	// Leave the first attempt in flight, then process the healthy sibling.
	due()
	orphan, worked, err := ledger.claim(f.ctx)
	must(t, err)
	if !worked || orphan == nil || orphan.id != first.ID {
		t.Fatalf("unable to claim first delivery: %+v", orphan)
	}
	already, err := ledger.retry(f.ctx, f.target, flaky.ID, first.ID)
	must(t, err)
	if already.State != "sending" || already.AttemptCount != 1 {
		t.Fatalf("retry of an active delivery issued another attempt: %+v", already)
	}
	failedCount := 0
	var firstBody []byte
	restarted := worker{ledger, policy, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/healthy" {
			return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
		}
		data, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		if req.Header.Get("X-Husky-Delivery-Id") != first.ID || req.Header.Get("X-Husky-Event-Id") != first.EventID ||
			(firstBody != nil && !bytes.Equal(firstBody, data)) {
			t.Error("retry changed the event identifier, delivery identifier or persisted body")
		}
		firstBody = data
		failedCount++
		if failedCount == 1 {
			return nil, context.DeadlineExceeded
		}
		status := 503
		if failedCount == 6 {
			status = 204
		}
		return &http.Response{StatusCode: status, Body: http.NoBody}, nil
	})}
	step := func() {
		t.Helper()
		worked, err := restarted.step(f.ctx)
		must(t, err)
		if !worked {
			t.Fatal("worker did not pick up due work")
		}
	}
	step()
	if got := endpointsOf(t, f, healthy.ID)[0]; got.State != "delivered" || got.AttemptCount != 1 {
		t.Fatalf("healthy subscriber was blocked by another endpoint: %+v", got)
	}
	setTime(`UPDATE deployment_webhook_deliveries SET lease_until = statement_timestamp() - interval '2 minutes' WHERE id = $1`, first.ID)
	step()
	step()
	must(t, ledger.finish(f.ctx, *orphan, outcome{}))
	got := endpointsOf(t, f, flaky.ID)[0]
	if got.State != "retrying" || got.AttemptCount != 2 || got.LastErrorCode == nil || *got.LastErrorCode != "timeout" ||
		got.NextAttemptAt.Sub(*got.LastAttemptAt) < 5*time.Minute {
		t.Fatalf("early result overwrote the recovered lease or incorrect retry: %+v", got)
	}
	for range 4 {
		due()
		step()
	}
	got = endpointsOf(t, f, flaky.ID)[0]
	if got.State != "failed" || got.AttemptCount != 6 || got.NextAttemptAt != nil || got.LastHTTPStatus == nil || *got.LastHTTPStatus != 503 {
		t.Fatalf("incorrect terminal delivery outcome: %+v", got)
	}
	retried, err := ledger.retry(f.ctx, f.target, flaky.ID, got.ID)
	must(t, err)
	repeated, err := ledger.retry(f.ctx, f.target, flaky.ID, got.ID)
	must(t, err)
	if retried.State != "pending" || retried.ID != got.ID || repeated.AttemptCount != 6 || repeated.State != "pending" {
		t.Fatalf("manual retry lost its identity or counters: %+v %+v", retried, repeated)
	}
	step()
	got = endpointsOf(t, f, flaky.ID)[0]
	if got.State != "delivered" || got.AttemptCount != 7 {
		t.Fatalf("manual retry did not complete the same delivery: %+v", got)
	}
	_, err = ledger.retry(f.ctx, f.target, flaky.ID, got.ID)
	if !errors.Is(err, errNotRetryable) {
		t.Fatalf("delivered row is retryable: %v", err)
	}
	var attempts, recovered int
	must(t, f.db.Pool().QueryRow(f.ctx, `SELECT count(*), count(*) FILTER (WHERE error_code='lease_expired')
		FROM deployment_webhook_attempts WHERE delivery_id = $1 AND finished_at IS NOT NULL`, got.ID).Scan(&attempts, &recovered))
	if attempts != 7 || recovered != 1 {
		t.Fatalf("incorrect persisted audit: %d attempts, %d recovered leases", attempts, recovered)
	}
}
