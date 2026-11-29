package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"husky/internal/application"
	"husky/internal/domain"
	"husky/internal/lines"
	"husky/internal/server"
	"husky/internal/store"
	"husky/internal/templates"
)

func TestNamedGlobalAdminOptions(t *testing.T) {
	for _, options := range []server.Options{
		{NamedUsersAreGlobalAdmins: true},
		{NamedUsersAreGlobalAdmins: true, Identity: memberIdentity{}, DevelopmentAdminEnabled: true, DevelopmentAdminToken: adminToken},
	} {
		if _, err := server.New(nil, options); err == nil {
			t.Fatal("accepted invalid named global admin configuration")
		}
	}
	srv := newServer(t, nil, server.Options{
		NamedUsersAreGlobalAdmins: true, Identity: memberIdentity{}, DevelopmentAdminToken: adminToken,
	})
	for _, token := range []string{"", adminToken} {
		request(t, srv, http.MethodPost, "/api/v1/workspaces", token, `{"name":"Denied"}`, http.StatusUnauthorized)
	}
	srv.Handle("GET /test/subject", func(w http.ResponseWriter, r *http.Request) {
		if err := srv.RequireGlobalAdmin(r.Context()); err != nil {
			server.WriteError(w, err)
			return
		}
		subject, _ := server.SubjectFromContext(r.Context())
		server.WriteJSON(w, http.StatusOK, subject)
	})
	for _, token := range []string{"member-a", "member-b"} {
		subject := decode[domain.Subject](t, request(t, srv, http.MethodGet, "/test/subject", token, "", http.StatusOK))
		if subject.ID != token || subject.DevelopmentAdmin {
			t.Fatalf("unexpected named subject: %+v", subject)
		}
	}
}

func TestPostgresNamedGlobalAdministration(t *testing.T) {
	ctx, db := postgresStore(t)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	srv := newServer(t, db, server.Options{Identity: memberIdentity{}, NamedUsersAreGlobalAdmins: true})
	t.Setenv("HUSKY_RUNNER_TOKEN_REFS", "")
	if err := application.RegisterRoutes(srv, db); err != nil {
		t.Fatal(err)
	}
	const (
		workspacesPath = "/api/v1/workspaces"
		alice          = "member-a"
		bob            = "member-b"
	)
	alpha := namedCall[workspaceAccess](t, srv, http.MethodPost, workspacesPath, alice, map[string]string{"name": "Alpha"}, 201)
	beta := namedCall[workspaceAccess](t, srv, http.MethodPost, workspacesPath, bob, map[string]string{"name": "Beta"}, 201)
	if !alpha.CanManageTemplates || !beta.CanManageTemplates {
		t.Fatalf("workspace creation permissions: %+v, %+v", alpha, beta)
	}
	alphaPath, betaPath := workspacesPath+"/"+alpha.ID, workspacesPath+"/"+beta.ID
	boardsPath := "/api/v1/boards/"
	templatePath := alphaPath + "/deployment-templates"
	draft := templates.Draft{Name: "Formal", Configuration: templates.Configuration{
		BaseBranch: "main", TicketBranchPattern: "ticket/*",
		Topology: lines.Topology{
			Lines: []lines.Line{{ID: "formal", Name: "Formal", Stages: []lines.Stage{
				{ID: "verify", Name: "Verification", Kind: "deploy", TargetID: "uat"},
				{ID: "ship", Name: "Publication", Kind: "release"},
			}}},
			Targets: []lines.Target{{ID: "uat", Name: "UAT", Environment: "test-uat"}},
		},
	}}
	version := namedCall[templates.Version](t, srv, http.MethodPost, templatePath, alice, draft, 201)
	templatePath += "/" + version.TemplateID
	draft.Name = "Formal v2"
	update := struct {
		ExpectedVersion int64 `json:"expectedVersion"`
		templates.Draft
	}{version.Version, draft}
	namedCall[templates.Version](t, srv, http.MethodPut, templatePath, bob, update, 200)
	history := namedCall[[]templates.Version](t, srv, http.MethodGet, templatePath+"/versions", alice, nil, 200)
	if len(history) != 2 || history[0].CreatedBy != bob || history[1].CreatedBy != alice {
		t.Fatalf("template history: %+v", history)
	}

	configured := connectNamedBoard(t, srv, alphaPath, "101", bob, false)
	legacy := connectNamedBoard(t, srv, alphaPath, "102", alice, true)
	outside := connectNamedBoard(t, srv, betaPath, "103", alice, false)
	configuredPath, legacyPath := boardsPath+configured.ID, boardsPath+legacy.ID
	type templateSource struct {
		Source struct {
			TemplateID string `json:"templateId"`
			AppliedBy  string `json:"appliedBy"`
		} `json:"source"`
	}
	source := namedCall[templateSource](t, srv, http.MethodGet, configuredPath+"/deployment-template", alice, nil, 200)
	if source.Source.TemplateID != version.TemplateID || source.Source.AppliedBy != bob {
		t.Fatalf("template application: %+v", source)
	}
	outsidePath := boardsPath + outside.ID
	namedCall[store.Settings](t, srv, http.MethodPatch, outsidePath+"/settings", bob, map[string]int{"scanIntervalSeconds": 45}, 200)
	if settings := namedCall[store.Settings](t, srv, http.MethodGet, outsidePath+"/settings", alice, nil, 200); settings.ScanIntervalSeconds != 45 {
		t.Fatalf("board settings: %+v", settings)
	}
	request(t, srv, http.MethodPost, outsidePath+"/deployment-template", alice,
		`{"templateId":"`+version.TemplateID+`","version":1,"expectedRevision":1}`, http.StatusNotFound)

	_, configuredCard := seedNamedTicket(t, ctx, db, srv, configuredPath)
	legacyBoard, legacyCard := seedNamedTicket(t, ctx, db, srv, legacyPath)
	outsideBoard, _ := seedNamedTicket(t, ctx, db, srv, outsidePath)
	for _, actor := range []string{alice, bob} {
		workspaces := namedCall[[]workspaceAccess](t, srv, http.MethodGet, workspacesPath, actor, nil, 200)
		if !slices.Equal(workspaces, []workspaceAccess{alpha, beta}) {
			t.Fatalf("%s workspace permissions: %+v", actor, workspaces)
		}
		boards := namedCall[[]store.Board](t, srv, http.MethodGet, alphaPath+"/boards", actor, nil, 200)
		if len(boards) != 2 || boards[0].ID != configured.ID || boards[1].ID != legacy.ID {
			t.Fatalf("%s visible boards: %+v", actor, boards)
		}
		tickets := namedCall[[]struct {
			BoardID string `json:"boardId"`
		}](t, srv, http.MethodGet, alphaPath+"/tickets/ID-4", actor, nil, 200)
		if len(tickets) != 2 || tickets[0].BoardID != configured.ID || tickets[1].BoardID != legacy.ID {
			t.Fatalf("%s ticket summary: %+v", actor, tickets)
		}
	}

	view := namedCall[lines.View](t, srv, http.MethodGet, configuredPath+"/lines", bob, nil, 200)
	batch := namedCall[domain.Board](t, srv, http.MethodPost, configuredPath+"/releases", alice, map[string]any{
		"releaseKey": "scoped", "lineId": "formal", "stageId": "verify", "releaseStageId": "ship",
		"expectedRevision": view.Revision,
	}, 201)
	batchList := batch.Lists[len(batch.Lists)-1]
	if batchList.ReleaseKey != "scoped" || batchList.ReleaseScope == nil || batchList.ReleaseScope.LineID != "formal" {
		t.Fatalf("configured release batch: %+v", batchList)
	}
	view = namedCall[lines.View](t, srv, http.MethodGet, configuredPath+"/lines", alice, nil, 200)
	assignment := namedCall[lines.View](t, srv, http.MethodPatch, configuredPath+"/lines/assignments", bob, map[string]any{
		"expectedRevision": view.Revision, "operation": "add", "cardId": configuredCard,
		"destinations": []lines.Destination{{LineID: "formal", StageID: "verify", ReleaseListID: batchList.ID}},
	}, 200)
	if len(assignment.Assignments) != 1 || assignment.Assignments[0].CardID != configuredCard {
		t.Fatalf("configured assignment: %+v", assignment.Assignments)
	}
	var assignedBy string
	err := db.Pool().QueryRow(ctx, `SELECT actor_id FROM deployment_line_assignment_changes WHERE board_id=$1 AND card_id=$2`,
		configured.ID, configuredCard).Scan(&assignedBy)
	if err != nil || assignedBy != bob {
		t.Fatalf("assignment audit: %q, %v", assignedBy, err)
	}

	movePath := legacyPath + "/cards/" + legacyCard
	first := domain.MoveCard{ExpectedRevision: legacyBoard.Revision, DestinationListID: legacyBoard.Lists[1].ID}
	moved := namedCall[domain.Board](t, srv, http.MethodPatch, movePath, alice, first, 200)
	namedCall[map[string]any](t, srv, http.MethodPatch, movePath, bob, first, 409)
	crossWorkspace := domain.MoveCard{ExpectedRevision: moved.Revision, DestinationListID: outsideBoard.Lists[1].ID}
	namedCall[map[string]any](t, srv, http.MethodPatch, movePath, bob, crossWorkspace, 404)
	namedCall[domain.Board](t, srv, http.MethodPatch, movePath, bob,
		domain.MoveCard{ExpectedRevision: moved.Revision, DestinationListID: legacyBoard.Lists[2].ID}, 200)
	rows, err := db.Pool().Query(ctx, `SELECT actor_id FROM card_moves WHERE board_id=$1 AND card_id=$2 ORDER BY board_revision`,
		legacy.ID, legacyCard)
	if err != nil {
		t.Fatal(err)
	}
	actors, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || !slices.Equal(actors, []string{alice, bob}) {
		t.Fatalf("card move audit: %v, %v", actors, err)
	}
	request(t, srv, http.MethodPost, configuredPath+"/environments/UAT/reconcile", bob, "", http.StatusAccepted)
}

func connectNamedBoard(t *testing.T, srv *server.Server, workspacePath, projectID, actor string, skipTemplate bool) store.Board {
	t.Helper()
	return namedCall[store.Board](t, srv, http.MethodPost, workspacePath+"/boards", actor, map[string]any{
		"name": "Repo " + projectID, "skipWorkspaceTemplate": skipTemplate,
		"gitlab": store.GitLabBinding{BaseURL: "https://gitlab.example.test", ProjectID: projectID,
			ProjectPath: "test/repo-" + projectID, CredentialRef: "env:HUSKY_TEST_GITLAB_TOKEN"},
	}, 201)
}

func seedNamedTicket(t *testing.T, ctx context.Context, db *store.Store, srv *server.Server, path string) (domain.Board, string) {
	t.Helper()
	board := namedCall[domain.Board](t, srv, http.MethodGet, path, "member-a", nil, 200)
	var cardID string
	err := db.Pool().QueryRow(ctx, `INSERT INTO cards (board_id,list_id,branch_ref,ticket_key,sha,position)
		VALUES ($1,$2,'refs/heads/ticket/ID-4','ID-4',$3,0) RETURNING id`,
		board.ID, board.Lists[0].ID, strings.Repeat("a", 40)).Scan(&cardID)
	if err != nil {
		t.Fatal(err)
	}
	return namedCall[domain.Board](t, srv, http.MethodGet, path, "member-b", nil, 200), cardID
}

func namedCall[T any](t *testing.T, srv *server.Server, method, path, actor string, body any, status int) T {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return decode[T](t, request(t, srv, method, path, actor, string(payload), status))
}
