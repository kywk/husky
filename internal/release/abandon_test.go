package release

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/store"
)

func TestPostgresAbandonFailedPublication(t *testing.T) {
	db := releaseDatabase(t)
	git := newReleaseGit(t)
	fixture := seedRelease(t, db, git, "production")
	ledger := orchestration.NewStore(db.Pool())
	state := NewStore(db, ledger)
	api := releaseAPI(t, db, state)
	approval := callRelease[Approval](t, api, http.MethodPost, fixture.path("approvals"), fixture.selection, http.StatusCreated)
	request := PublishRequest{Selection: fixture.selection, ApprovalID: approval.ID}
	publish := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted)
	path := "/api/v1/publishes/" + publish.ID
	reason := map[string]string{"reason": " CI 持續失敗，改由下一批修正 "}
	refuse := func() {
		t.Helper()
		got := callRelease[map[string]string](t, api, http.MethodPost, path+"/abandon", reason, http.StatusConflict)
		if got["code"] != "publish_not_abandonable" {
			t.Fatalf("refusal = %+v", got)
		}
	}

	// releaseCI 第一次派送遺失回應：結果未知，直到下一次核對才確定失敗。
	ci := &releaseCI{guard: ledger, attempts: make(map[string]domain.DeploymentAttempt)}
	worker := NewWorker(state, git, git.executor, ci, WorkerOptions{})
	refuse()                  // 尚未快轉 main。
	runReleaseStep(t, worker) // Fast-forward main.
	refuse()                  // main_applied 但仍在排程中。
	runReleaseStep(t, worker) // Persist the operation.
	runReleaseStep(t, worker) // Dispatch; the response is lost.
	refuse()                  // 部署結果未知。
	makePublishDue(t, db, publish.ID)
	runReleaseStep(t, worker) // Evidence mismatch: definitely failed.
	if failed := callRelease[Publish](t, api, http.MethodGet, path, nil, http.StatusOK); !failed.Abandonable {
		t.Fatalf("failed publication is not abandonable: %+v", failed)
	}
	callRelease[map[string]any](t, api, http.MethodPost, path+"/abandon", map[string]string{"reason": "  "}, http.StatusBadRequest)

	abandoned := callRelease[Publish](t, api, http.MethodPost, path+"/abandon", reason, http.StatusOK)
	if abandoned.Status != Abandoned || abandoned.Abandonable || abandoned.MainSHA != git.candidate ||
		abandoned.Code != "production_evidence_mismatch" || abandoned.ArchiveID != "" {
		t.Fatalf("abandoned = %+v", abandoned)
	}
	refuse()
	runReleaseStep(t, worker) // 清除暫存分支。
	if _, found, err := git.LookupRef(t.Context(), domain.RepositoryID{}, "refs/heads/preview/production/"+publish.ID); err != nil || found {
		t.Fatalf("production pin remains: found=%v, %v", found, err)
	}
	var scheduled, listActive, rebuild bool
	var archives, cards int
	var recordedReason string
	err := db.Pool().QueryRow(t.Context(), `SELECT
		(SELECT next_attempt_at IS NOT NULL FROM release_publish_jobs WHERE id=$1),
		(SELECT archived_at IS NULL FROM board_lists WHERE id=$2),
		EXISTS (SELECT 1 FROM rebuild_intents WHERE list_id=$2),
		(SELECT count(*) FROM release_archives),
		(SELECT count(*) FROM cards WHERE list_id=$2 AND archived_at IS NULL),
		(SELECT detail->>'reason' FROM governance_events WHERE action='release.publish_abandoned')`,
		publish.ID, fixture.listID).Scan(&scheduled, &listActive, &rebuild, &archives, &cards, &recordedReason)
	if err != nil || scheduled || !listActive || !rebuild || archives != 0 || cards != 2 || recordedReason != "CI 持續失敗，改由下一批修正" {
		t.Fatalf("scheduled=%v active=%v rebuild=%v archives=%d cards=%d reason=%q err=%v",
			scheduled, listActive, rebuild, archives, cards, recordedReason, err)
	}
	if again := callRelease[Publish](t, api, http.MethodPost, fixture.path("publish"), request, http.StatusAccepted); again.Status != Abandoned {
		t.Fatalf("abandoned candidate was resumed: %+v", again)
	}

	// 看板不再被佔用：同一列表以新基底組版、驗收並核准後可以發版完成。
	next := seedRecomposedRun(t, db, fixture, git)
	nextApproval := callRelease[Approval](t, api, http.MethodPost, next.path("approvals"), next.selection, http.StatusCreated)
	followUp := callRelease[Publish](t, api, http.MethodPost, next.path("publish"),
		PublishRequest{Selection: next.selection, ApprovalID: nextApproval.ID}, http.StatusAccepted)
	for range 3 {
		runReleaseStep(t, worker)
	}
	makePublishDue(t, db, followUp.ID)
	runReleaseStep(t, worker)
	runReleaseStep(t, worker)
	followUp = callRelease[Publish](t, api, http.MethodGet, "/api/v1/publishes/"+followUp.ID, nil, http.StatusOK)
	if followUp.Status != Succeeded || followUp.MainSHA != git.next {
		t.Fatalf("follow-up publish = %+v", followUp)
	}
}

// seedRecomposedRun 模擬放棄後的重新組版與 UAT 部署：同一列表與卡片，基底為已快轉的 main。
func seedRecomposedRun(t *testing.T, db *store.Store, previous releaseFixture, git releaseGit) releaseFixture {
	t.Helper()
	next := previous
	next.selection = Selection{ArtifactID: "sha256:" + strings.Repeat("c", 64)}
	const operation, ref = "recomposed-uat", "refs/heads/preview/release/r1/recomposed"
	evidence := domain.DeploymentEvidence{Environment: domain.EnvUAT, SHA: git.next, ArtifactID: next.selection.ArtifactID,
		Pipeline: domain.Pipeline{ID: "uat-3", URL: "https://gitlab.example/1/-/pipelines/uat-3"}, DeploymentID: operation, DeployedAt: time.Now().UTC()}
	err := pgx.BeginFunc(t.Context(), db.Pool(), func(tx pgx.Tx) error {
		snapshot := domain.RunSnapshot{BaseSHA: git.candidate, Cards: previous.cards}
		if err := tx.QueryRow(t.Context(), `SELECT revision FROM board_lists WHERE id=$1`, next.listID).Scan(&snapshot.ListRevision); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO orchestration_runs
			(board_id,list_id,release_key,environment,created_at,snapshot,base_ref,preview_ref,candidate_sha,status)
			VALUES ($1,$2,'r1','UAT',clock_timestamp(),$3,'refs/heads/main',$4,$5,'succeeded') RETURNING id`,
			next.boardID, next.listID, snapshot, ref, git.next).Scan(&next.selection.RunID); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO orchestration_dispatches
			(operation_id,board_id,run_id,candidate_ref,candidate_sha,environment,target_environment)
			VALUES ($1,$2,$3,$4,$5,'UAT','UAT')`, operation, next.boardID, next.selection.RunID, ref, git.next); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO orchestration_deployments
			(operation_id,status,started_at,pipeline_id,pipeline_url,deployment_id,evidence)
			VALUES ($1,'succeeded',clock_timestamp(),$2,$3,$4,$5)`,
			operation, evidence.Pipeline.ID, evidence.Pipeline.URL, evidence.DeploymentID, evidence); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `UPDATE orchestration_environments
			SET current_operation_id=$2, last_success_operation_id=$2 WHERE board_id=$1 AND environment='UAT'`, next.boardID, operation)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return next
}
