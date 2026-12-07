package release

import (
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/lines"
	"husky/internal/orchestration"
	"husky/internal/store"
)

func TestPostgresCC07PublicationChecksTargetBeforeFastForwardAndPinsItAfterwards(t *testing.T) {
	for _, timing := range []string{"before fast-forward", "after fast-forward"} {
		t.Run(timing, func(t *testing.T) {
			db := releaseDatabase(t)
			git := newReleaseGit(t)
			fixture := seedRelease(t, db, git, "")
			ledger := orchestration.NewStore(db.Pool())
			state := NewStore(db, ledger)
			api := releaseAPI(t, db, state)
			const pinnedJob = "deploy_blue"
			setDefaultReleaseJob(t, db, fixture, pinnedJob)
			approval := callRelease[Approval](t, api, http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
			if approval.Targets == nil || approval.Targets.Production == nil ||
				approval.Targets.Production.Environment != "production/blue" || approval.Targets.Production.CI.JobName() != pinnedJob {
				t.Fatalf("default batch did not pin the configured release stage's target: %+v", approval)
			}
			input := PublishRequest{Selection: fixture.selection, ApprovalID: approval.ID}
			publish := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), input, http.StatusAccepted)
			ci := &releaseCI{guard: ledger, attempts: map[string]domain.DeploymentAttempt{}, succeedOnFirst: true}
			worker := NewWorker(state, git, git.executor, ci, WorkerOptions{})
			path := "/api/v1/publishes/" + publish.ID

			if timing == "before fast-forward" {
				setDefaultReleaseJob(t, db, fixture, "deploy_updated")
				runReleaseStep(t, worker)
				outcome := callRelease[Publish](t, api, http.MethodGet, path, nil, http.StatusOK)
				if outcome.Status != RevalidationRequired || outcome.Code != "candidate_changed" || git.main(t) != git.base || len(ci.requests) != 0 {
					t.Fatalf("queued approval used changed CI settings before fast-forward: %+v", outcome)
				}
				return
			}
			runReleaseStep(t, worker)
			setDefaultReleaseJob(t, db, fixture, "deploy_updated")
			runReleaseStep(t, worker)
			runReleaseStep(t, worker)
			makePublishDue(t, db, publish.ID)
			runReleaseStep(t, worker)
			runReleaseStep(t, worker)
			outcome := callRelease[Publish](t, api, http.MethodGet, path, nil, http.StatusOK)
			if outcome.Status != Succeeded || len(ci.requests) != 1 ||
				!ci.requests[0].TargetConfig.Equal(approval.Targets.Production) || ci.requests[0].Environment != domain.EnvPROD {
				t.Fatalf("publish drifted from pinned production target: %+v, dispatches %+v", outcome, ci.requests)
			}
			runtime, err := ledger.TargetRuntime(t.Context(), fixture.boardID, "prod-blue")
			if err != nil || runtime.Current == nil || runtime.Current.ArchiveID != outcome.ArchiveID {
				t.Fatalf("production target lacks its archive link: %+v, %v", runtime, err)
			}
		})
	}
}

func setDefaultReleaseJob(t *testing.T, db *store.Store, fixture releaseFixture, jobName string) {
	t.Helper()
	ctx := t.Context()
	if err := pgx.BeginFunc(ctx, db.Pool(), func(tx pgx.Tx) error {
		var topology lines.Topology
		var revision domain.Revision
		err := tx.QueryRow(ctx, `SELECT b.lines_revision, c.topology FROM boards b
			JOIN deployment_line_configs c ON (c.board_id, c.revision) = (b.id, b.lines_config_revision)
			WHERE b.id = $1 FOR UPDATE OF b`, fixture.boardID).Scan(&revision, &topology)
		if err != nil {
			return err
		}
		target := lines.Target{ID: "prod-blue", Name: "Production blue", Environment: "production/blue",
			CI: &domain.TargetCI{TriggerMode: domain.TriggerApprovalOnly, DeploymentJob: &jobName, ArtifactPaths: []string{"dist/app"}}}
		if len(topology.Targets) == 3 {
			topology.Targets = append(topology.Targets, target)
			topology.Lines[0].Stages[3].TargetID = target.ID
		} else {
			topology.Targets[3] = target
		}
		_, err = lines.UpdateConfigTx(ctx, tx, store.Board{ID: fixture.boardID, WorkspaceID: fixture.workspaceID}, revision, topology)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
