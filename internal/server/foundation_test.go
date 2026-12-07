package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/secrets"
	"husky/internal/server"
	"husky/internal/store"
)

const adminToken = "t02-test-admin"

type workspaceAccess struct {
	store.Workspace
	CanManageTemplates bool `json:"canManageDeploymentTemplates"`
}

type memberIdentity struct{}

func (memberIdentity) Authenticate(r *http.Request) (domain.Subject, error) {
	switch r.Header.Get("Authorization") {
	case "Bearer member-a":
		return domain.Subject{ID: "member-a"}, nil
	case "Bearer member-b":
		return domain.Subject{ID: "member-b"}, nil
	case "Bearer member-claiming-admin":
		return domain.Subject{ID: "member-a", DevelopmentAdmin: true}, nil
	default:
		return domain.Subject{}, server.ErrUnauthenticated
	}
}

func TestDevelopmentAdminGate(t *testing.T) {
	for _, test := range []struct {
		name    string
		enabled bool
		token   string
		status  int
		admin   bool
	}{
		{"disabled", false, adminToken, 401, false},
		{"missing token", true, "", 401, false},
		{"wrong token", true, "invalid", 401, false},
		{"enabled", true, adminToken, 200, true},
		{"member cannot claim admin", true, "member-claiming-admin", 200, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			srv := newServer(t, nil, server.Options{
				Identity: memberIdentity{}, DevelopmentAdminEnabled: test.enabled, DevelopmentAdminToken: adminToken,
			})
			srv.Handle("GET /test/subject", func(w http.ResponseWriter, r *http.Request) {
				subject, _ := server.SubjectFromContext(r.Context())
				server.WriteJSON(w, http.StatusOK, subject)
			})
			body := request(t, srv, "GET", "/test/subject", test.token, "", test.status)
			if test.status == 200 && decode[domain.Subject](t, body).DevelopmentAdmin != test.admin {
				t.Fatalf("unexpected subject %s", body)
			}
		})
	}
	if _, err := server.New(nil, server.Options{DevelopmentAdminEnabled: true}); err == nil {
		t.Fatal("development admin accepted an empty configured token")
	}
}

func TestFoundationPostgres(t *testing.T) {
	ctx, db := postgresStore(t)
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- db.Migrate(ctx) }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	var migrations int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE name = '0001_foundation.sql'`).Scan(&migrations); err != nil || migrations != 1 {
		t.Fatalf("migration ledger has %d foundation entries, err=%v", migrations, err)
	}

	srv := newServer(t, db, server.Options{
		DevelopmentAdminEnabled: true, DevelopmentAdminToken: adminToken, Identity: memberIdentity{},
		Authorization: server.MembershipAuthorization{
			Store: db,
			ReadRepo: func(_ context.Context, subject domain.Subject, _ string, repo domain.RepositoryID) (bool, error) {
				return (subject.ID == "member-a" && repo.ProjectID == "101") ||
					(subject.ID == "member-b" && repo.ProjectID == "102"), nil
			},
		},
	})
	request(t, srv, "GET", "/healthz", "", "", 200)
	request(t, srv, "GET", "/api/v1/workspaces", "", "", 401)
	request(t, srv, "POST", "/api/v1/workspaces", "member-a", `{"name":"forbidden"}`, 403)
	request(t, srv, "POST", "/api/v1/workspaces", "member-claiming-admin", `{"name":"forbidden"}`, 403)

	createWorkspace := func(name string) store.Workspace {
		body := fmt.Sprintf(`{"name":%q}`, name)
		return decode[store.Workspace](t, request(t, srv, "POST", "/api/v1/workspaces", adminToken, body, 201))
	}
	alpha, beta := createWorkspace("Alpha"), createWorkspace("Beta")
	boardsPath := func(workspace store.Workspace) string { return "/api/v1/workspaces/" + workspace.ID + "/boards" }
	boardBody := func(endpoint, projectID string) string {
		return fmt.Sprintf(`{"name":"Repo %s","gitlab":{"baseUrl":%q,"projectId":%q,"projectPath":"team/service","credentialRef":"env:HUSKY_TEST_GITLAB_TOKEN","webhookSecretRef":"env:HUSKY_TEST_HOOK"}}`, projectID, endpoint, projectID)
	}
	createBoard := func(workspace store.Workspace, endpoint, projectID string) store.Board {
		return decode[store.Board](t, request(t, srv, "POST", boardsPath(workspace), adminToken, boardBody(endpoint, projectID), 201))
	}
	payments := createBoard(alpha, "https://gitlab.example/team/", "101")
	conflict := request(t, srv, "POST", boardsPath(beta), adminToken, boardBody("https://GITLAB.example:443/team", "101"), 409)
	if !strings.Contains(conflict, "repository_already_registered") {
		t.Fatalf("unexpected duplicate response %s", conflict)
	}
	request(t, srv, "POST", boardsPath(beta), adminToken, strings.Replace(boardBody("https://gitlab.example", "103"), "env:HUSKY_TEST_GITLAB_TOKEN", "glpat-inline-secret", 1), 400)
	private := createBoard(alpha, "https://gitlab.example/team", "102")
	outside := createBoard(beta, "https://other-gitlab.example/team", "101")
	if payments.Repository.Instance != private.Repository.Instance || payments.Repository.Instance == outside.Repository.Instance {
		t.Fatalf("repository instance identity mismatch: %+v, %+v, %+v", payments.Repository, private.Repository, outside.Repository)
	}
	var connections int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM connections`).Scan(&connections); err != nil || connections != 3 {
		t.Fatalf("created %d connections, err=%v", connections, err)
	}
	if _, err := db.Pool().Exec(ctx, `UPDATE boards SET workspace_id = $1 WHERE id = $2`, beta.ID, payments.ID); !hasSQLState(err, "23503") {
		t.Fatalf("cross-workspace repository FK: %v", err)
	}
	checkBoardStorage(t, ctx, db, payments, outside)
	checkSettings(t, ctx, db, srv, payments)

	for _, subject := range []string{"member-a", "member-b"} {
		if _, err := db.Pool().Exec(ctx, `INSERT INTO workspace_memberships (workspace_id, subject_id) VALUES ($1, $2)`, alpha.ID, subject); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		token string
		board store.Board
	}{
		{"member-a", payments}, {"member-b", private},
	} {
		spaces := decode[[]workspaceAccess](t, request(t, srv, "GET", "/api/v1/workspaces", test.token, "", 200))
		if len(spaces) != 1 || spaces[0].Workspace != alpha || spaces[0].CanManageTemplates {
			t.Fatalf("%s workspaces = %+v", test.token, spaces)
		}
		boards := decode[[]store.Board](t, request(t, srv, "GET", boardsPath(alpha), test.token, "", 200))
		if len(boards) != 1 || boards[0] != test.board {
			t.Fatalf("%s boards = %+v", test.token, boards)
		}
		request(t, srv, "GET", boardsPath(beta), test.token, "", 404)
	}
	// 模擬業務明細與移卡，直接呼叫註冊點共用的授權檢查。
	srv.Handle("GET /api/v1/boards/{id}", func(w http.ResponseWriter, r *http.Request) {
		board, err := srv.Board(r.Context(), r.PathValue("id"))
		if err != nil {
			server.WriteError(w, err)
			return
		}
		server.WriteJSON(w, http.StatusOK, board)
	})
	srv.Handle("PATCH /test/card", func(w http.ResponseWriter, r *http.Request) {
		err := srv.AuthorizeCardMove(r.Context(), provider.CardMoveScope{
			WorkspaceID: alpha.ID, BoardID: payments.ID, CardID: "test-card", FromListID: "local", ToListID: "dev",
		})
		if err != nil {
			server.WriteError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	for _, boardID := range []string{private.ID, outside.ID, "missing"} {
		request(t, srv, "GET", "/api/v1/boards/"+boardID, "member-a", "", 404)
	}
	request(t, srv, "GET", "/api/v1/boards/"+payments.ID, "member-a", "", 200)
	request(t, srv, "GET", "/api/v1/boards/"+payments.ID+"/settings", "member-a", "", 403)
	request(t, srv, "PATCH", "/test/card", "member-a", "", 403)
	request(t, srv, "PATCH", "/test/card", adminToken, "", 204)
}

func checkBoardStorage(t *testing.T, ctx context.Context, db *store.Store, board, other store.Board) {
	t.Helper()
	rows, err := db.Pool().Query(ctx, `SELECT kind FROM board_lists WHERE board_id = $1 ORDER BY position`, board.ID)
	if err != nil {
		t.Fatal(err)
	}
	kinds, err := pgx.CollectRows(rows, pgx.RowTo[domain.ListKind])
	if err != nil || !slices.Equal(kinds, []domain.ListKind{domain.ListLocal, domain.ListDEV, domain.ListSIT}) {
		t.Fatalf("initial lists = %v, err=%v", kinds, err)
	}
	var local, dev, outside string
	for _, list := range []struct {
		boardID string
		kind    domain.ListKind
		id      *string
	}{
		{board.ID, domain.ListLocal, &local}, {board.ID, domain.ListDEV, &dev}, {other.ID, domain.ListLocal, &outside},
	} {
		if err := db.Pool().QueryRow(ctx, `SELECT id FROM board_lists WHERE board_id = $1 AND kind = $2`, list.boardID, list.kind).Scan(list.id); err != nil {
			t.Fatal(err)
		}
	}
	const insertCard = `INSERT INTO cards (board_id, list_id, branch_ref, sha, position) VALUES ($1, $2, 'refs/heads/ticket/PAY-123-test', 'abc', 0)`
	if _, err := db.Pool().Exec(ctx, insertCard, board.ID, outside); !hasSQLState(err, "23503") {
		t.Fatalf("cross-board card FK: %v", err)
	}
	if _, err := db.Pool().Exec(ctx, insertCard, board.ID, local); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().Exec(ctx, insertCard, board.ID, dev); !hasSQLState(err, "23505") {
		t.Fatalf("active branch uniqueness: %v", err)
	}
	checkRebuilds(t, ctx, db, board.ID, local, dev)
}

func checkRebuilds(t *testing.T, ctx context.Context, db *store.Store, boardID, localID, devID string) {
	t.Helper()
	first := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	queue := func(at time.Time, list string, finalErr error) error {
		return pgx.BeginFunc(ctx, db.Pool(), func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT id FROM boards WHERE id = $1 FOR UPDATE`, boardID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE board_lists SET revision = revision + 1 WHERE id = $1`, list); err != nil {
				return err
			}
			if err := store.QueueRebuild(ctx, tx, boardID, list, at); err != nil {
				return err
			}
			return finalErr
		})
	}
	if err := queue(first, localID, nil); err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("force rollback")
	if err := queue(first, devID, rollback); !errors.Is(err, rollback) {
		t.Fatalf("rollback returned %v", err)
	}
	var pending int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM rebuild_intents WHERE board_id = $1`, boardID).Scan(&pending); err != nil || pending != 0 {
		t.Fatalf("found %d pending rebuilds after rollback and local update, err=%v", pending, err)
	}
	for i, test := range []struct{ change, ready time.Duration }{
		{0, 10 * time.Second}, {8 * time.Second, 18 * time.Second}, {55 * time.Second, time.Minute},
	} {
		if err := queue(first.Add(test.change), devID, nil); err != nil {
			t.Fatal(err)
		}
		var revision int
		var ready time.Time
		err := db.Pool().QueryRow(ctx, `SELECT target_revision, ready_at FROM rebuild_intents WHERE list_id = $1`, devID).Scan(&revision, &ready)
		if err != nil || revision != 2+i || !ready.Equal(first.Add(test.ready)) {
			t.Fatalf("intent revision=%d ready=%s, err=%v", revision, ready, err)
		}
	}
}

func checkSettings(t *testing.T, ctx context.Context, db *store.Store, srv *server.Server, board store.Board) {
	t.Helper()
	endpoint := "/api/v1/boards/" + board.ID + "/settings"
	initial := request(t, srv, "GET", endpoint, adminToken, "", 200)
	settings := decode[store.Settings](t, initial)
	if settings.BaseBranch != "main" || settings.TicketBranchPattern != "ticket/*" || settings.ScanIntervalSeconds != 300 ||
		settings.Environments != (store.EnvironmentTargets{DEV: "DEV", SIT: "SIT", UAT: "UAT"}) {
		t.Fatalf("unexpected initial settings %+v", settings)
	}
	t.Setenv("HUSKY_TEST_GITLAB_TOKEN", "test-token-value")
	binding, err := db.BindingByRepository(ctx, board.Repository.RepositoryID)
	if err != nil || binding.Board.ID != board.ID || binding.Connection.CredentialRef != "env:HUSKY_TEST_GITLAB_TOKEN" {
		t.Fatalf("lookup binding %+v, err=%v", binding, err)
	}
	secret, err := secrets.Resolve(binding.Connection.CredentialRef)
	if err != nil || secret != "test-token-value" || strings.Contains(initial, secret) {
		t.Fatalf("secret resolution or response redaction failed, err=%v", err)
	}
	if _, err := db.BindingByConnection(ctx, binding.Connection.ID, "102"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unbound project found: %v", err)
	}
	request(t, srv, "PATCH", endpoint, adminToken, `{"baseBranch":"staging","ticketKeyPattern":"["}`, 400)
	if afterInvalid := request(t, srv, "GET", endpoint, adminToken, "", 200); afterInvalid != initial {
		t.Fatalf("invalid update persisted %s", afterInvalid)
	}
	patched := request(t, srv, "PATCH", endpoint, adminToken, `{"baseBranch":"release/main","scanIntervalSeconds":45,"environments":{"SIT":"integration","UAT":"staging"}}`, 200)
	settings = decode[store.Settings](t, patched)
	if settings.BaseBranch != "release/main" || settings.ScanIntervalSeconds != 45 ||
		settings.Environments != (store.EnvironmentTargets{DEV: "DEV", SIT: "integration", UAT: "staging"}) {
		t.Fatalf("unexpected patched settings %+v", settings)
	}
	if persisted := request(t, srv, "GET", endpoint, adminToken, "", 200); persisted != patched {
		t.Fatalf("settings did not persist %s", persisted)
	}
}

func postgresStore(t *testing.T) (context.Context, *store.Store) {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	admin, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("husky_t02_%d", time.Now().UnixNano())
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Pool().Exec(ctx, `CREATE SCHEMA `+identifier); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Pool().Exec(cleanup, `DROP SCHEMA `+identifier+` CASCADE`); err != nil {
			t.Error(err)
		}
	})
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Host == "" {
		t.Fatal("HUSKY_TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := store.Open(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return ctx, db
}

func newServer(t *testing.T, db *store.Store, options server.Options) *server.Server {
	t.Helper()
	srv, err := server.New(db, options)
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func request(t *testing.T, handler http.Handler, method, path, token, body string, status int) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("%s %s = %d want %d, %s", method, path, w.Code, status, w.Body)
	}
	return w.Body.String()
}

func decode[T any](t *testing.T, body string) T {
	t.Helper()
	var result T
	if err := json.Unmarshal([]byte(body), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func hasSQLState(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}
