package controlcenter

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"husky/internal/domain"
	"husky/internal/message"
	"husky/internal/orchestration"
	"husky/internal/provider"
)

func TestPostgresControlCenterWorkspace(t *testing.T) {
	f := seedMatrixDatabase(t)
	api := f.api(t, f.db.Pool())
	commerce, identity := f.workspacePath("commerce"), f.workspacePath("identity")
	overview := matrixGET[Overview](t, api, commerce+"/overview", "full", 200)
	if overview.Totals != (Totals{Boards: 3, Tickets: 8}) || len(overview.Rows) != 3 ||
		overview.ExpiresAt.Sub(overview.AsOf) != 15*time.Minute {
		t.Fatalf("commerce overview: %+v", overview)
	}
	six := f.Expected.Overview.SixTicketCell
	staff := f.boards[six.BoardID]
	dev := requireCell(t, overview, staff, "role:DEV")
	if dev.Coverage != "complete" || dev.TotalTickets == nil || *dev.TotalTickets != six.Total ||
		!slices.Equal(refKeys(dev.Preview), six.Preview) || dev.Targets[0].Current == nil ||
		dev.Targets[0].Current.RunID != f.runs[six.SnapshotRunID] ||
		dev.Targets[0].Current.Pipeline != f.Workspaces[0].Boards[1].Targets[0].Current.Pipeline {
		t.Fatalf("Staff DEV: %+v", dev)
	}
	local := requireCell(t, overview, staff, "local")
	if local.TotalTickets == nil || *local.TotalTickets != f.Expected.Overview.LocalCell.Total ||
		!slices.Equal(refKeys(local.Preview), f.Expected.Overview.LocalCell.Preview) {
		t.Fatalf("Staff LOCAL: %+v", local)
	}
	unknown := requireCell(t, overview, staff, "env:staging/canary")
	if unknown.Coverage != "unknown" || unknown.TotalTickets != nil || len(unknown.Preview) != 0 ||
		unknown.Targets[0].Current != nil || unknown.Targets[0].LastSuccessful.RunID != f.runs[f.Expected.Overview.UnknownCell.LastSuccessfulRunID] {
		t.Fatalf("staging coverage: %+v", unknown)
	}
	unconfigured := requireCell(t, overview, f.boards["commerce-cms"], "env:staging/canary")
	if unconfigured.Coverage != "unconfigured" || unconfigured.TotalTickets != nil || len(unconfigured.Targets) != 0 {
		t.Fatalf("unconfigured: %+v", unconfigured)
	}
	empty := requireCell(t, overview, staff, "role:SIT")
	if empty.Coverage != "complete" || empty.TotalTickets == nil || *empty.TotalTickets != 0 || empty.Targets[0].State != domain.EnvironmentEmpty {
		t.Fatalf("confirmed empty target: %+v", empty)
	}
	warning := f.Expected.Overview.Warning
	if len(overview.Warnings) != 1 || overview.Warnings[0].BoardID != f.boards[warning.BoardID] ||
		overview.Warnings[0].CardID != f.cards[warning.CardID].CardID ||
		overview.Warnings[0].RunID != f.runs[warning.RunID] || overview.Warnings[0].StepOrdinal != 0 ||
		overview.Warnings[0].TargetID != warning.TargetID {
		t.Fatalf("conflict warning: %+v", overview.Warnings)
	}

	progress := matrixGET[TicketPage](t, api, commerce+"/tickets", "full", 200)
	checkProgress(t, f, progress, "commerce")
	checkProgress(t, f, matrixGET[TicketPage](t, api, identity+"/tickets", "full", 200), "identity")
	if page := matrixGET[TicketPage](t, api, commerce+"/tickets?differentOnly=true&limit=1", "full", 200); page.TotalTickets != 1 ||
		len(page.Items) != 1 || page.Items[0].TicketKey != "COM-248" || page.NextCursor != "" {
		t.Fatalf("filtered before page: %+v", page)
	}
	firstIndex := matrixGET[TicketPage](t, api, commerce+"/tickets?limit=2", "full", 200)
	secondIndex := matrixGET[TicketPage](t, api, commerce+"/tickets?"+url.Values{
		"snapshotId": {firstIndex.SnapshotID}, "cursor": {firstIndex.NextCursor}, "limit": {"2"},
	}.Encode(), "full", 200)
	if secondIndex.SnapshotID != firstIndex.SnapshotID || secondIndex.TotalTickets != firstIndex.TotalTickets ||
		secondIndex.Items[0].TicketKey >= firstIndex.Items[1].TicketKey {
		t.Fatalf("ticket index page: %+v", secondIndex)
	}
	if legacy := matrixGET[[]map[string]any](t, api, commerce+"/tickets/COM-248", "full", 200); len(legacy) != 4 {
		t.Fatalf("single-ticket entry point: %+v", legacy)
	}

	cell := commerce + "/overview/boards/" + staff + "/cells/" + url.PathEscape("role:DEV") + "/tickets"
	args := url.Values{"snapshotId": {overview.SnapshotID}, "targetId": {six.TargetID}, "limit": {"5"}}
	first := matrixGET[CellPage](t, api, cell+"?"+args.Encode(), "full", 200)
	if first.TotalTickets != six.Total || first.NextCursor == "" || !slices.Equal(refKeys(first.Items), six.Pages[0].Items) {
		t.Fatalf("first cell page: %+v", first)
	}
	unknownPath := commerce + "/overview/boards/" + staff + "/cells/" + url.PathEscape("env:staging/canary") + "/tickets"
	assertMatrixError(t, api, unknownPath+"?"+url.Values{"snapshotId": {overview.SnapshotID}}.Encode(),
		"full", http.StatusConflict, "evidence_unavailable")
	assertMatrixError(t, api, cell+"?snapshotId=broken", "full", 400, "invalid_snapshot")
	assertMatrixError(t, api, cell+"?"+args.Encode()+"&cursor=wrong", "full", 400, "invalid_cursor")
	assertMatrixError(t, api, cell+"?snapshotId="+overview.SnapshotID+"&limit=101", "full", 400, "invalid_limit")
	assertMatrixError(t, api, cell+"?"+args.Encode(), "other", 404, "not_found")
	assertMatrixError(t, api, cell+"?"+args.Encode(), "", 401, "unauthenticated")
	assertMatrixError(t, api, identity+"/overview", "commerce-only", 404, "not_found")
	assertMatrixError(t, api, strings.Replace(cell, staff, f.boards["identity-cms"], 1)+"?snapshotId=bad&cursor=bad",
		"full", 404, "not_found")
	assertMatrixError(t, api, cell+"?snapshotId="+matrixGET[Overview](t, api, identity+"/overview", "full", 200).SnapshotID,
		"full", 404, "not_found")
	assertMatrixError(t, api, cell+"?snapshotId="+firstIndex.SnapshotID, "full", 404, "not_found")
	restricted := matrixGET[TicketPage](t, api, commerce+"/tickets?differentOnly=true", "restricted", 200)
	if restricted.TotalTickets != 0 || len(restricted.Items) != 0 {
		t.Fatalf("restricted progress: %+v", restricted)
	}
	zero := matrixGET[Overview](t, api, commerce+"/overview", "empty", 200)
	if zero.Totals != (Totals{}) || len(zero.Columns) != 1 || zero.Rows == nil || zero.Warnings == nil {
		t.Fatalf("visible empty workspace: %+v", zero)
	}
	f.policy.hide = "101"
	assertMatrixError(t, api, cell+"?"+args.Encode(), "full", 409, "snapshot_scope_changed")
	f.policy.hide = ""

	// A later publication of DEV does not change the contents or scope of the saved overview.
	at := time.Date(2026, 12, 3, 4, 30, 0, 0, time.UTC)
	run := f.newRun(t, staff, "dev", "DEV", fixtureSnapshot(), strings.Repeat("f", 40), domain.RunSucceeded, at, "")
	f.addAttempt(t, run, "staff-dev-next", domain.DeploymentSucceeded, ccProof("DEV", "next", strings.Repeat("f", 40), at), at)
	args.Set("cursor", first.NextCursor)
	second := matrixGET[CellPage](t, f.api(t, f.db.Pool()), cell+"?"+args.Encode(), "full", 200)
	if second.TotalTickets != first.TotalTickets || second.NextCursor != "" || !slices.Equal(refKeys(second.Items), six.Pages[1].Items) {
		t.Fatalf("stable page after version change: %+v", second)
	}
	args.Set("limit", "4")
	assertMatrixError(t, api, cell+"?"+args.Encode(), "full", 400, "invalid_cursor")
	args.Set("limit", "5")
	args.Del("targetId")
	assertMatrixError(t, api, cell+"?"+args.Encode(), "full", 400, "invalid_cursor")
	now := matrixGET[Overview](t, api, commerce+"/overview", "full", 200)
	if latest := requireCell(t, now, staff, "role:DEV"); latest.TotalTickets == nil || *latest.TotalTickets != 0 || latest.Targets[0].Current.RunID != run {
		t.Fatalf("fresh DEV: %+v", latest)
	}

	var claims snapshotClaims
	_, _, _ = unseal(overview.SnapshotID, &claims)
	ccExec(t, f.db, `UPDATE control_center_read_snapshots SET expires_at = now() - interval '1 second' WHERE id = $1`, claims.ID)
	assertMatrixError(t, api, cell+"?"+args.Encode(), "full", 410, "snapshot_expired")
	key := ccID(t, f.db, `SELECT signing_key FROM control_center_snapshot_signing`)
	claims.Expires = time.Now().Add(-time.Minute).UnixMicro()
	expired := seal(key, (snapshotScope{workspace: f.workspaces["commerce"], subject: "full", endpoint: "overview"}).signatureContext(), claims)
	if err := expireSnapshots(t.Context(), f.db); err != nil {
		t.Fatal(err)
	}
	assertMatrixError(t, api, cell+"?snapshotId="+expired, "full", 410, "snapshot_expired")

	unavailable, err := pgxpool.NewWithConfig(t.Context(), f.db.Pool().Config())
	if err != nil {
		t.Fatal(err)
	}
	unavailable.Close()
	assertMatrixError(t, f.api(t, unavailable), commerce+"/overview", "full", 500, "internal_error")
}

func TestPostgresRepeatedBranchEvidence(t *testing.T) {
	f := seedMatrixDatabase(t)
	staff := f.boards["commerce-staff"]
	card := f.cards["staff-241"]
	input := fixtureSnapshot()
	input.Cards = []domain.CardSnapshot{card}
	sha := strings.Repeat("b", 40)
	at := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	for _, id := range []string{"first", "again"} {
		run := f.newRun(t, staff, "dev", "DEV", input, sha, domain.RunSucceeded, at, "")
		f.addAttempt(t, run, id, domain.DeploymentSucceeded, ccProof("DEV", id, sha, at), at)
		at = at.Add(time.Minute)
	}
	failed := f.newRun(t, staff, "dev", "DEV", input, sha, domain.RunFailed, at, "")
	f.addAttempt(t, failed, "uncertain", domain.DeploymentFailed, nil, at)
	// A successful attempt with a mismatched merge step proves nothing about this card.
	mismatch := f.newRun(t, staff, "sit", "SIT", input, sha, domain.RunSucceeded, at, "")
	ccExec(t, f.db, "UPDATE orchestration_merge_steps SET input_sha = repeat('e',40) WHERE run_id = $1", mismatch)
	f.addAttempt(t, mismatch, "mismatch", domain.DeploymentSucceeded, ccProof("SIT", "mismatch", sha, at), at)
	ccExec(t, f.db, "UPDATE cards SET ticket_key = 'REKEY-241' WHERE id = $1", card.CardID)

	records, err := readBranches(t.Context(), f.db.Pool(), []string{staff})
	if err != nil {
		t.Fatal(err)
	}
	var matches int
	for _, branch := range records {
		if branch.cardID != card.CardID {
			continue
		}
		matches++
		if !branch.active || branch.ticketKey != "REKEY-241" || !slices.Equal(branch.deployed, []string{"DEV"}) ||
			!slices.Equal(branch.possible, []string{"DEV"}) {
			t.Fatalf("repeated evidence: %+v", branch)
		}
	}
	if matches != 1 {
		t.Fatalf("got %d rows for one active branch", matches)
	}
}

func TestPostgresControlCenterFailureAndRollback(t *testing.T) {
	f := seedMatrixDatabase(t)
	api := f.api(t, f.db.Pool())
	path, staff := f.workspacePath("commerce")+"/overview", f.boards["commerce-staff"]
	at := time.Date(2026, 12, 3, 4, 30, 0, 0, time.UTC)
	input := fixtureSnapshot()
	input.Cards = []domain.CardSnapshot{f.cards["staff-241"]}
	sha := strings.Repeat("b", 40)
	next := f.newRun(t, staff, "dev", "DEV", input, sha, domain.RunDeploying, at, "")
	f.addAttempt(t, next, "staff-next", domain.DeploymentDeploying, nil, at)
	ccExec(t, f.db, `INSERT INTO orchestration_target_reservations (board_id,target_environment,run_id) VALUES ($1,'DEV',$2)`, staff, next)
	getTarget := func() Target {
		return requireCell(t, matrixGET[Overview](t, api, path, "full", 200), staff, "role:DEV").Targets[0]
	}
	assertCurrent := func(state domain.EnvironmentState, current, last string) {
		t.Helper()
		target := getTarget()
		if target.State != state || versionOperation(target.Current) != current || versionOperation(target.LastSuccessful) != last {
			t.Fatalf("DEV state %+v", target)
		}
	}
	assertCurrent(domain.EnvironmentDeploying, "staff-dev-01", "staff-dev-01")
	ccExec(t, f.db, `UPDATE orchestration_deployments SET status = 'unknown' WHERE operation_id = 'staff-next'`)
	assertCurrent(domain.EnvironmentUnknown, "", "staff-dev-01")
	ccExec(t, f.db, `UPDATE orchestration_deployments SET status = 'ci_failed', reason = $2, reason_message = $3, finished_at = $1
		WHERE operation_id = 'staff-next'`, at, message.CIFailed.Reason, message.CIFailed)
	assertCurrent(domain.EnvironmentConfirmed, "staff-dev-01", "staff-dev-01")
	if failure := getTarget().LatestFailure; failure == nil || failure.OperationID != "staff-next" || failure.Status != domain.DeploymentCIFailed {
		t.Fatalf("latest failure: %+v", failure)
	}
	if failure := getTarget().LatestFailure; !reflect.DeepEqual(failure.Message, message.CIFailed) {
		t.Fatalf("latest failure reason: %+v", failure.Message)
	}
	// 舊版程式只更新文字欄，保存的代碼不再相符，只顯示原句。
	ccExec(t, f.db, `UPDATE orchestration_deployments SET reason = 'CI 未執行部署' WHERE operation_id = 'staff-next'`)
	if failure := getTarget().LatestFailure; !reflect.DeepEqual(failure.Message, message.Message{Reason: "CI 未執行部署"}) {
		t.Fatalf("outdated failure code: %+v", failure.Message)
	}
	ccExec(t, f.db, `DELETE FROM orchestration_target_reservations WHERE run_id = $1`, next)
	at = at.Add(time.Minute)
	b := f.newRun(t, staff, "dev", "DEV", input, sha, domain.RunSucceeded, at, "")
	f.addAttempt(t, b, "new-confirmed", domain.DeploymentSucceeded, ccProof("DEV", "new-confirmed", sha, at), at)
	assertCurrent(domain.EnvironmentConfirmed, "new-confirmed", "new-confirmed")
	failed := f.newRun(t, staff, "dev", "DEV", input, sha, domain.RunFailed, at.Add(time.Minute), "")
	f.addAttempt(t, failed, "possibly-changed", domain.DeploymentFailed, nil, at.Add(time.Minute))
	assertCurrent(domain.EnvironmentUnknown, "", "new-confirmed")

	original := f.Workspaces[0].Boards[1].Targets[0].Current
	if original.RunID != "staff-dev-01" {
		t.Fatal("expected Staff DEV fixture")
	}
	ccExec(t, f.db, `UPDATE control_center_target_observations SET next_observation_at = 'infinity'
		WHERE (board_id,target_environment) <> ($1,'DEV')`, staff)
	worker := orchestration.NewWorker(orchestration.NewStore(f.db.Pool()), nil, nil, observedTarget{observe: func(environment string) (*domain.DeploymentEvidence, error) {
		if environment != "DEV" {
			return nil, errors.New("test has unexpected target")
		}
		return &original.DeploymentEvidence, nil
	}}, orchestration.WorkerOptions{})
	if err := worker.ObservePhysicalTarget(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertCurrent(domain.EnvironmentConfirmed, "staff-dev-01", "new-confirmed")
	ccExec(t, f.db, `UPDATE orchestration_deployments SET status='succeeded' WHERE operation_id='new-confirmed'`)
	assertCurrent(domain.EnvironmentConfirmed, "staff-dev-01", "new-confirmed")

	// A worker's in-flight observation must not replace a later confirmation.
	ccExec(t, f.db, `UPDATE control_center_target_observations SET next_observation_at = '-infinity' WHERE board_id=$1 AND target_environment='DEV'`, staff)
	worker = orchestration.NewWorker(orchestration.NewStore(f.db.Pool()), nil, nil, observedTarget{observe: func(string) (*domain.DeploymentEvidence, error) {
		at = at.Add(2 * time.Minute)
		run := f.newRun(t, staff, "dev", "DEV", input, sha, domain.RunSucceeded, at, "")
		f.addAttempt(t, run, "later-confirmed", domain.DeploymentSucceeded, ccProof("DEV", "later-confirmed", sha, at), at)
		return &original.DeploymentEvidence, nil
	}}, orchestration.WorkerOptions{})
	if err := worker.ObservePhysicalTarget(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertCurrent(domain.EnvironmentConfirmed, "later-confirmed", "later-confirmed")
}

type observedTarget struct {
	provider.CI
	observe func(string) (*domain.DeploymentEvidence, error)
}

func (o observedTarget) ObserveTarget(_ context.Context, _ domain.RepositoryID, env string) (*domain.DeploymentEvidence, error) {
	return o.observe(env)
}

func assertMatrixError(t *testing.T, api http.Handler, path, actor string, status int, code string) {
	t.Helper()
	result := matrixGET[map[string]string](t, api, path, actor, status)
	if result["code"] != code {
		t.Fatalf("error = %q, want %q", result["code"], code)
	}
}

func checkProgress(t *testing.T, f postgresFixture, page TicketPage, workspace string) {
	t.Helper()
	for _, expected := range f.Expected.Progress {
		if expected.WorkspaceID != workspace {
			continue
		}
		index := slices.IndexFunc(page.Items, func(row TicketRow) bool { return row.TicketKey == expected.TicketKey })
		if index < 0 {
			t.Fatalf("missing %s in %s", expected.TicketKey, workspace)
		}
		got := page.Items[index]
		if got.Different != expected.Different || len(got.Services) != len(expected.Services) {
			t.Fatalf("progress: %+v", got)
		}
		for _, service := range expected.Services {
			index := slices.IndexFunc(got.Services, func(item ServiceProgress) bool { return item.BoardID == f.boards[service.BoardID] })
			if index < 0 {
				t.Fatalf("missing service %s: %+v", service.BoardID, got)
			}
			branches := got.Services[index].Branches
			if len(branches) != len(service.CardIDs) {
				t.Fatalf("branches: %+v", branches)
			}
			for _, id := range service.CardIDs {
				if !slices.ContainsFunc(branches, func(branch BranchProgress) bool {
					return branch.CardID == f.cards[id].CardID && branch.State == "confirmed" &&
						len(branch.Positions) == 1 && branch.Positions[0].TargetID == service.TargetID &&
						branch.Positions[0].ColumnID == "role:"+service.Environment
				}) {
					t.Fatalf("expected branch %s at %s: %+v", id, service.Environment, branches)
				}
			}
		}
	}
}

func requireCell(t *testing.T, overview Overview, boardID, columnID string) Cell {
	t.Helper()
	for _, row := range overview.Rows {
		if row.BoardID == boardID {
			for _, cell := range row.Cells {
				if cell.ColumnID == columnID {
					return cell
				}
			}
		}
	}
	t.Fatalf("missing %s/%s in %+v", boardID, columnID, overview.Columns)
	return Cell{}
}

func refKeys(tickets []TicketRef) []string {
	keys := make([]string, 0, len(tickets))
	for _, ticket := range tickets {
		keys = append(keys, ticket.TicketKey)
	}
	return keys
}

func versionOperation(version *Version) string {
	if version == nil {
		return ""
	}
	return version.OperationID
}

func ccProof(env, id, sha string, at time.Time) *domain.DeploymentEvidence {
	return &domain.DeploymentEvidence{Environment: domain.Environment(env), SHA: sha, ArtifactID: "artifact-" + id,
		DeploymentID: "deployment-" + id, Pipeline: domain.Pipeline{ID: "pipeline-" + id}, DeployedAt: at}
}

func recordPublication(t *testing.T, f postgresFixture, boardID, runID, target string, proof *domain.DeploymentEvidence) {
	t.Helper()
	ledger := orchestration.NewStore(f.db.Pool())
	operation := "publish-" + proof.DeploymentID
	err := pgx.BeginFunc(t.Context(), f.db.Pool(), func(tx pgx.Tx) error {
		request := provider.DeploymentRequest{OperationID: operation, RunID: runID,
			CandidateRef: "refs/heads/test/production", CandidateSHA: proof.SHA, ArtifactID: proof.ArtifactID,
			Environment: domain.Environment(target), TargetEnvironment: target}
		if err := ledger.RegisterDispatch(t.Context(), tx, boardID, request); err != nil {
			return err
		}
		if err := ledger.CloseDispatch(t.Context(), tx, boardID, operation); err != nil {
			return err
		}
		return ledger.RecordPublicationEvidence(t.Context(), tx, boardID, domain.DeploymentAttempt{
			OperationID: operation, Status: domain.DeploymentSucceeded, Evidence: proof, StartedAt: proof.DeployedAt.Add(-time.Minute),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPostgresControlCenterDynamicTargets(t *testing.T) {
	f := seedMatrixDatabase(t)
	api := f.api(t, f.db.Pool())
	workspace, cms := f.workspacePath("commerce"), f.boards["commerce-cms"]
	var extra domain.DeploymentTopology
	for _, item := range []struct{ target, env, kind string }{
		{"canary", "staging/canary", "deploy"},
		{"other-case", "Staging/canary", "deploy"},
		{"prod-a", "production/a", "release"},
		{"prod-b", "production/b", "release"},
	} {
		extra.Targets = append(extra.Targets, domain.DeploymentTarget{ID: item.target, Name: item.target, Environment: item.env})
		extra.Lines = append(extra.Lines, domain.DeploymentLine{ID: item.target, Name: item.target,
			Stages: []domain.DeploymentStage{{ID: item.target, Name: item.target, Kind: item.kind, TargetID: item.target}}})
	}
	f.addTopology(t, cms, extra)
	at := time.Date(2026, 12, 3, 4, 30, 0, 0, time.UTC)
	original := f.Workspaces[0].Boards[0].Targets[1].Current
	candidate := f.runs[original.RunID]
	upstream := fixtureSnapshot()
	upstream.Upstream = &domain.UpstreamSnapshot{RunID: candidate, SHA: original.SHA, DeploymentID: original.DeploymentID}
	inherited := f.newRun(t, cms, "dev", "DEV", upstream, original.SHA, domain.RunSucceeded, at, "")
	f.addAttempt(t, inherited, "inherited", domain.DeploymentSucceeded, ccProof("DEV", "inherited", original.SHA, at), at)

	fanoutProof := ccProof("staging/canary", "fanout", original.SHA, at)
	fanoutProof.ArtifactID = original.ArtifactID
	fanout := f.newRun(t, cms, "canary", "staging/canary", fixtureSnapshot(), original.SHA, domain.RunSucceeded, at, candidate)
	f.addAttempt(t, fanout, "fanout", domain.DeploymentSucceeded, fanoutProof, at)

	ordinary := f.newRun(t, cms, "prod-b", "production/b", fixtureSnapshot(), original.SHA, domain.RunSucceeded, at, "")
	f.addAttempt(t, ordinary, "old-non-publication", domain.DeploymentSucceeded, ccProof("production/b", "ordinary", original.SHA, at), at)
	recordPublication(t, f, cms, candidate, "production/a", ccProof("production/a", "official-a", original.SHA, at))
	overview := matrixGET[Overview](t, api, workspace+"/overview", "full", 200)
	if cell := requireCell(t, overview, cms, "role:DEV"); !slices.Equal(refKeys(cell.Preview), []string{"COM-248"}) {
		t.Fatalf("inherited members: %+v", cell)
	}
	if cell := requireCell(t, overview, cms, "env:staging/canary"); !slices.Equal(refKeys(cell.Preview), []string{"COM-248"}) ||
		cell.Targets[0].Current.CandidateID != candidate || cell.Targets[0].Current.RunID != fanout {
		t.Fatalf("fanout: %+v", cell)
	}
	if cell := requireCell(t, overview, cms, "env:Staging/canary"); cell.Targets[0].TargetID != "other-case" {
		t.Fatalf("case sensitive target: %+v", cell)
	}
	production := requireCell(t, overview, cms, "role:PROD")
	if production.Coverage != "partial" || production.TotalTickets != nil || len(production.Targets) != 2 ||
		production.Targets[0].Current == nil || production.Targets[1].Current != nil || production.Targets[1].LastSuccessful != nil {
		t.Fatalf("publication proof and slots: %+v", production)
	}
	prefix := workspace + "/overview/boards/" + cms + "/cells/role:PROD/tickets"
	params := url.Values{"snapshotId": {overview.SnapshotID}}
	assertMatrixError(t, api, prefix+"?"+params.Encode(), "full", 409, "evidence_unavailable")
	params.Set("targetId", "prod-a")
	if page := matrixGET[CellPage](t, api, prefix+"?"+params.Encode(), "full", 200); page.TotalTickets != 1 || page.Items[0].TicketKey != "COM-248" {
		t.Fatalf("known slot in partial cell: %+v", page)
	}
	params.Set("targetId", "dev")
	assertMatrixError(t, api, prefix+"?"+params.Encode()+"&cursor=bad", "full", 404, "not_found")

	recordPublication(t, f, cms, candidate, "production/b", ccProof("production/b", "official-b", original.SHA, at.Add(time.Second)))
	production = requireCell(t, matrixGET[Overview](t, api, workspace+"/overview", "full", 200), cms, "role:PROD")
	if production.TotalTickets == nil || *production.TotalTickets != 1 || len(production.Targets) != 2 {
		t.Fatalf("deduplicated production: %+v", production)
	}

	upstream.Upstream.DeploymentID = "orphan"
	partial := f.newRun(t, cms, "dev", "DEV", upstream, original.SHA, domain.RunSucceeded, at.Add(time.Minute), "")
	f.addAttempt(t, partial, "partial", domain.DeploymentSucceeded,
		ccProof("DEV", "partial", original.SHA, at.Add(time.Minute)), at.Add(time.Minute))
	if cell := requireCell(t, matrixGET[Overview](t, api, workspace+"/overview", "full", 200), cms, "role:DEV"); cell.Coverage != "partial" ||
		cell.TotalTickets != nil || cell.Targets[0].Current.RunID != partial {
		t.Fatalf("incomplete lineage: %+v", cell)
	}
	seedArchiveOnly(t, f, cms, candidate)
	progress := matrixGET[TicketPage](t, api, workspace+"/tickets", "full", 200)
	home := matrixGET[Overview](t, api, workspace+"/overview", "full", 200)
	if progress.TotalTickets != home.Totals.Tickets+1 {
		t.Fatalf("overview totals=%+v, index=%d (includes archive-only)", home.Totals, progress.TotalTickets)
	}
	var archive, parallel bool
	for _, row := range progress.Items {
		switch row.TicketKey {
		case "COM-970":
			branch := row.Services[0].Branches[0]
			archive = !row.Different && branch.State == "not_current" && len(branch.Positions) == 0
		case "COM-248":
			for _, service := range row.Services {
				if service.BoardID != cms {
					continue
				}
				var slots []string
				for _, position := range service.Branches[0].Positions {
					if position.ColumnID == "role:PROD" {
						slots = append(slots, position.TargetID)
					}
				}
				parallel = slices.Equal(slots, []string{"prod-a", "prod-b"})
			}
		}
	}
	if !archive || !parallel {
		t.Fatalf("archive or parallel positions missing: %+v", progress.Items)
	}
}

func seedArchiveOnly(t *testing.T, f postgresFixture, boardID, runID string) {
	t.Helper()
	ccExec(t, f.db, `
		WITH batch AS (
		    INSERT INTO board_lists (board_id,kind,position,release_key)
		    VALUES ($1,'release',3,'20261203') RETURNING id, board_id
		), approval AS (
		    INSERT INTO release_approvals (board_id,list_id,release_key,run_id,candidate_sha,artifact_id,actor_id,uat_deployment)
		    SELECT board_id,id,'20261203',$2,'sha','artifact','approver','{}'::jsonb FROM batch RETURNING *
		), published AS (
		    INSERT INTO release_publish_jobs (board_id,list_id,approval_id,run_id,artifact_id,requested_by,candidate,phase,main_sha)
		    SELECT board_id,list_id,id,run_id,artifact_id,'publisher','{}'::jsonb,'complete','sha' FROM approval RETURNING *
		)
		INSERT INTO release_archives (id,board_id,list_id,published_at,snapshot)
		SELECT id,board_id,list_id,now(),
		    '{"releaseKey":"20261203","deploymentId":"124","pipeline":{"id":"uat"},
		      "cards":[{"ticketKey":"COM-970","branchRef":"refs/heads/ticket/COM-970","sha":"legacy-sha"}]}'::jsonb
		  FROM published
	`, boardID, runID)
}
