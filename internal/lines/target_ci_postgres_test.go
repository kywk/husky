package lines_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/lines"
	"husky/internal/server"
	"husky/internal/store"
)

func TestPostgresCC07TargetCIRevisionAndManualQueue(t *testing.T) {
	ctx, db := lineTestStore(t)
	board := newBoard(t, ctx, db, "707")
	const admin = "cc07-test-admin"
	api, err := server.New(db, server.Options{DevelopmentAdminEnabled: true, DevelopmentAdminToken: admin})
	if err != nil {
		t.Fatal(err)
	}
	lines.RegisterRoutes(api, db)
	path := "/api/v1/boards/" + board.ID + "/lines"
	read := func() lines.View {
		return call[lines.View](t, api, http.MethodGet, path, admin, nil, http.StatusOK)
	}
	var devListID string
	err = db.Pool().QueryRow(ctx, `SELECT id::text FROM board_lists WHERE board_id = $1 AND kind = 'dev'`, board.ID).Scan(&devListID)
	if err != nil {
		t.Fatal(err)
	}
	queue := func() {
		t.Helper()
		err := pgx.BeginFunc(ctx, db.Pool(), func(tx pgx.Tx) error {
			now := time.Now()
			if err := store.QueueRebuild(ctx, tx, board.ID, devListID, now); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `SELECT queue_deployment_line_rebuild($1, 'default', 'dev', NULL, $2)`, board.ID, now)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	checkQueue := func(wantLegacy, wantLine int) {
		t.Helper()
		var legacy, line int
		err := db.Pool().QueryRow(ctx, `SELECT
			(SELECT count(*) FROM rebuild_intents WHERE list_id = $1),
			(SELECT count(*) FROM deployment_line_rebuild_intents WHERE board_id = $2 AND stage_id = 'dev')`,
			devListID, board.ID).Scan(&legacy, &line)
		if err != nil || legacy != wantLegacy || line != wantLine {
			t.Fatalf("manual target intents legacy=%d configured=%d, want %d/%d (%v)", legacy, line, wantLegacy, wantLine, err)
		}
	}
	queue()
	checkQueue(1, 1)

	initial := read()
	request := configUpdate{ExpectedRevision: initial.Revision, Topology: initial.Topology}
	devIndex := slices.IndexFunc(request.Targets, func(target lines.Target) bool { return target.ID == "dev" })
	if devIndex < 0 {
		t.Fatal("default DEV target is missing")
	}
	for _, invalid := range []string{
		`null`, `{"triggerMode":"manual","deploymentJob":null}`,
		`{"triggerMode":"approval_only","deploymentJob":null,"artifactPaths":[]}`,
	} {
		targets := make([]json.RawMessage, len(request.Targets))
		for i, target := range request.Targets {
			wire, err := json.Marshal(target)
			if err != nil {
				t.Fatal(err)
			}
			if i == devIndex {
				wire = append(wire[:len(wire)-1], []byte(`,"ci":`+invalid+`}`)...)
			}
			targets[i] = wire
		}
		response := call[conflict](t, api, http.MethodPut, path, admin, map[string]any{
			"expectedRevision": request.ExpectedRevision, "lines": request.Lines, "targets": targets,
		}, http.StatusBadRequest)
		if response.Code != "invalid_request" {
			t.Fatalf("invalid CI response: %+v", response)
		}
	}
	job := "deploy: dev"
	request.Targets[devIndex].CI = &domain.TargetCI{
		TriggerMode: domain.TriggerManual, DeploymentJob: &job, ArtifactPaths: []string{"dist/release.json", "dist/release.json"},
	}
	saved := call[lines.View](t, api, http.MethodPut, path, admin, request, http.StatusOK)
	ci := saved.Targets[devIndex].CI
	if saved.Revision != initial.Revision+1 || saved.ConfigRevision != initial.ConfigRevision+1 ||
		ci == nil || ci.TriggerMode != domain.TriggerManual || ci.JobName() != job ||
		!slices.Equal(ci.ArtifactPaths, []string{"dist/release.json"}) {
		t.Fatalf("CI settings were not normalized or versioned: %+v", saved)
	}
	stale := call[conflict](t, api, http.MethodPut, path, admin, request, http.StatusConflict)
	if stale.Code != "revision_conflict" || stale.CurrentRevision != saved.Revision {
		t.Fatalf("missing settings CAS conflict: %+v", stale)
	}
	checkQueue(0, 0)
	queue()
	checkQueue(0, 0)

	compat := configUpdate{ExpectedRevision: saved.Revision, Topology: saved.Topology}
	compat.Targets[devIndex].CI = nil
	preserved := call[lines.View](t, api, http.MethodPut, path, admin, compat, http.StatusOK)
	if preserved.ConfigRevision != saved.ConfigRevision || preserved.Targets[devIndex].CI == nil {
		t.Fatalf("old topology client lost stored settings: %+v", preserved)
	}
	var patch store.SettingsPatch
	environment := "dev/renamed"
	patch.Environments.DEV = &environment
	if _, err := db.UpdateBoardSettings(ctx, board.ID, patch); err != nil {
		t.Fatal(err)
	}
	mapped := read()
	if mapped.ConfigRevision != saved.ConfigRevision+1 || mapped.Targets[devIndex].Environment != environment ||
		mapped.Targets[devIndex].CI == nil || !mapped.Targets[devIndex].CI.Matches(*ci) {
		t.Fatalf("legacy mapping rewrite lost the same target's settings: %+v", mapped.Targets)
	}
	mapped.Targets[devIndex].CI = &domain.TargetCI{TriggerMode: domain.TriggerAfterMerge, ArtifactPaths: []string{}}
	reset := call[lines.View](t, api, http.MethodPut, path, admin,
		configUpdate{ExpectedRevision: mapped.Revision, Topology: mapped.Topology}, http.StatusOK)
	if reset.Targets[devIndex].CI == nil || reset.Targets[devIndex].CI.DeploymentJob != nil ||
		len(reset.Targets[devIndex].CI.ArtifactPaths) != 0 {
		t.Fatalf("explicit CI reset did not clear the job and paths: %+v", reset.Targets)
	}
	queue()
	checkQueue(1, 1)
}
