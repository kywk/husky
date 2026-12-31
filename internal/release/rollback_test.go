package release

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/gitlab"
	"husky/internal/orchestration"
	"husky/internal/store"
)

func TestRollbackAbandonReason(t *testing.T) {
	for _, value := range []string{"", " \t\n", "a\x00", strings.Repeat("字", 501)} {
		request := abandonRequest{Reason: value}
		if !errors.Is(request.validate(), store.ErrInvalid) {
			t.Errorf("accepted %q", value)
		}
	}
	for _, value := range []string{"核", strings.Repeat("🧪", 500)} {
		request := abandonRequest{Reason: " " + value + " "}
		if err := request.validate(); err != nil || request.Reason != value {
			t.Errorf("reason = %q, err = %v", request.Reason, err)
		}
	}
}

func TestPostgresRollback(t *testing.T) {
	db := releaseDatabase(t)
	git := newReleaseGit(t)
	first := seedRelease(t, db, git, "production")
	ledger := orchestration.NewStore(db.Pool())
	state := NewStore(db, ledger)
	api := releaseAPI(t, db, state)
	ci := &releaseCI{guard: ledger, attempts: make(map[string]domain.DeploymentAttempt), succeedOnFirst: true}
	worker := NewWorker(state, git, git.executor, ci, WorkerOptions{})
	boardPath := "/api/v1/boards/" + first.boardID

	approve := func(f releaseFixture) PublishRequest {
		t.Helper()
		approval := callRelease[Approval](t, api, http.MethodPost, f.path("approvals"), f.selection, http.StatusCreated)
		return PublishRequest{Selection: f.selection, ApprovalID: approval.ID}
	}
	// publish 推進到派送完成；呼叫者可在 outcome 改寫 CI 回報。
	publish := func(f releaseFixture, request PublishRequest, outcome domain.DeploymentStatus) Publish {
		t.Helper()
		started := callRelease[Publish](t, api, http.MethodPost, f.path("publish"), request, http.StatusAccepted)
		for range 3 {
			runReleaseStep(t, worker)
		}
		if outcome != domain.DeploymentSucceeded {
			setOutcome(ci, outcome)
		}
		makePublishDue(t, db, started.ID)
		runReleaseStep(t, worker)
		if outcome == domain.DeploymentSucceeded {
			runReleaseStep(t, worker)
		}
		return callRelease[Publish](t, api, http.MethodGet, "/api/v1/publishes/"+started.ID, nil, http.StatusOK)
	}
	r1 := publish(first, approve(first), domain.DeploymentSucceeded)
	second := seedNextVerifiedBatch(t, db, first, git)
	r2 := publish(second, approve(second), domain.DeploymentSucceeded)
	if r1.Status != Succeeded || r2.Status != Succeeded || git.main(t) != git.next {
		t.Fatalf("setup publishes: %+v %+v", r1, r2)
	}

	versions := callRelease[RollbackVersions](t, api, http.MethodGet, boardPath+"/rollback-versions", nil, http.StatusOK)
	if versions.Enabled || versions.Current == nil || versions.Current.ReleaseKey != "r2" ||
		len(versions.Items) != 1 || versions.Items[0].ArchiveID != r1.ArchiveID {
		t.Fatalf("versions = %+v", versions)
	}
	request := RollbackRequest{ArchiveID: r1.ArchiveID, Reason: "付款失敗", DataCompatibilityAcknowledged: true}
	refused := func(path string, body any, code string) map[string]any {
		t.Helper()
		got := callRelease[map[string]any](t, api, http.MethodPost, path, body, http.StatusConflict)
		if got["code"] != code {
			t.Fatalf("POST %s = %+v, want %s", path, got, code)
		}
		return got
	}
	refused(boardPath+"/rollbacks", request, "rollback_disabled")
	state.EnableRollback(true)
	unconfirmed := request
	unconfirmed.DataCompatibilityAcknowledged = false
	callRelease[map[string]any](t, api, http.MethodPost, boardPath+"/rollbacks", unconfirmed, http.StatusBadRequest)
	current := request
	current.ArchiveID = r2.ArchiveID
	refused(boardPath+"/rollbacks", current, "rollback_version_unavailable")

	// 凍結期與雙人規則不限制退版。
	execSQL(t, db, `INSERT INTO release_freezes (workspace_id,starts_at,ends_at,reason,created_by)
		VALUES ($1,now()-interval '1 hour',now()+interval '1 hour','凍結','tester')`, first.workspaceID)
	execSQL(t, db, `UPDATE boards SET require_second_approver=true WHERE id=$1`, first.boardID)
	rollback := callRelease[Rollback](t, api, http.MethodPost, boardPath+"/rollbacks", request, http.StatusAccepted)
	execSQL(t, db, `DELETE FROM release_freezes`)
	execSQL(t, db, `UPDATE boards SET require_second_approver=false WHERE id=$1`, first.boardID)
	path := boardPath + "/rollbacks/" + rollback.ID
	refused(boardPath+"/rollbacks", request, "rollback_in_progress")
	third := seedBatch(t, db, first.boardID, "r3", git.next)
	thirdRequest := approve(third)
	refused(third.path("publish"), thirdRequest, "rollback_in_progress")

	// attempt 推進一次退版嘗試；每一步換一個 worker 模擬重啟，同一嘗試只派送一次。
	attempt := func(outcome domain.DeploymentStatus) Rollback {
		t.Helper()
		restart := func() { runReleaseStep(t, NewWorker(state, git, git.executor, ci, WorkerOptions{})) }
		dispatched := len(ci.requests)
		restart() // 建立暫存分支並保存派送。
		restart() // 派送。
		execSQL(t, db, `UPDATE release_rollbacks SET next_attempt_at=clock_timestamp() WHERE id=$1`, rollback.ID)
		if outcome != domain.DeploymentSucceeded {
			setOutcome(ci, outcome)
		}
		restart() // 核對結果。
		restart() // 清除暫存分支。
		if len(ci.requests) != dispatched+1 {
			t.Fatalf("dispatched %d times", len(ci.requests)-dispatched)
		}
		return callRelease[Rollback](t, api, http.MethodGet, path, nil, http.StatusOK)
	}
	holds := func() int {
		t.Helper()
		return count(t, db, `SELECT count(*) FROM release_rollback_holds WHERE released_at IS NULL`)
	}

	reason := abandonRequest{Reason: "已核對正式環境"}
	refuseAbandon := func(id string) {
		t.Helper()
		refused("/api/v1/rollbacks/"+id+"/abandon", reason, "rollback_not_abandonable")
	}
	refuseAbandon(rollback.ID)
	failed := attempt(domain.DeploymentCIFailed)
	refuseAbandon(rollback.ID)
	if failed.Status != RollbackFailed || !failed.Retryable || failed.Pipeline == nil || holds() != 0 {
		t.Fatalf("CI failure = %+v, holds %d", failed, holds())
	}
	callRelease[Rollback](t, api, http.MethodPost, path+"/retry", nil, http.StatusAccepted)
	failed = attempt(domain.DeploymentFailed)
	if failed.Status != RollbackFailed || holds() != 1 || failed.Code != "production_failed" ||
		failed.ReasonCode != "rollback_failed" || failed.Reason != "退版部署失敗，請處理 pipeline 問題後重試。" {
		t.Fatalf("deployment failure = %+v, holds %d", failed, holds())
	}
	if got := count(t, db, `SELECT count(*) FROM control_center_deployment_attempts
		WHERE publication AND status IN ('ci_failed','deployment_failed') AND operation_id LIKE 'rollback-%'`); got != 2 {
		t.Fatalf("visible rollback failures = %d", got)
	}
	callRelease[Rollback](t, api, http.MethodPost, path+"/retry", nil, http.StatusAccepted)
	done := attempt(domain.DeploymentSucceeded)
	refuseAbandon(rollback.ID)
	sent := ci.requests[len(ci.requests)-1]
	if done.Status != RollbackSucceeded || done.Retryable || holds() != 1 || git.main(t) != git.next ||
		sent.Intent != "rollback" || sent.CandidateSHA != git.candidate || sent.ArtifactID != first.selection.ArtifactID ||
		sent.TargetEnvironment != "production" || !strings.HasSuffix(sent.OperationID, "-3") {
		t.Fatalf("success = %+v, request %+v", done, sent)
	}
	refused(path+"/retry", nil, "rollback_not_retryable")
	if _, found, err := git.LookupRef(t.Context(), domain.RepositoryID{}, sent.CandidateRef); err != nil || found {
		t.Fatalf("rollback pin remains: %v %v", found, err)
	}
	versions = callRelease[RollbackVersions](t, api, http.MethodGet, boardPath+"/rollback-versions", nil, http.StatusOK)
	if versions.Current == nil || versions.Current.ReleaseKey != "r1" || len(versions.Items) != 1 || versions.Items[0].ArchiveID != r2.ArchiveID {
		t.Fatalf("versions after rollback = %+v", versions)
	}
	if got := count(t, db, `SELECT count(*) FROM deployment_webhook_events WHERE payload->>'intent'='rollback'`); got != 3 {
		t.Fatalf("rollback notifications = %d", got)
	}
	history := callRelease[RollbackPage](t, api, http.MethodGet, boardPath+"/rollbacks", nil, http.StatusOK)
	policy := callRelease[struct {
		RollbackHold *struct{ ID, ArchiveID string }
	}](t, api, http.MethodGet, boardPath+"/governance", nil, http.StatusOK)
	if len(history.Items) != 1 || policy.RollbackHold == nil || policy.RollbackHold.ArchiveID != r1.ArchiveID {
		t.Fatalf("history = %+v, policy = %+v", history, policy)
	}

	// 保留前的核准失效；確認保留並重新核准後才可發版。
	blocked := refused(third.path("publish"), thirdRequest, "rollback_acknowledgement_required")
	if blocked["details"].(map[string]any)["holdId"] != policy.RollbackHold.ID {
		t.Fatalf("details = %+v", blocked)
	}
	ack := &RollbackAcknowledgement{HoldID: policy.RollbackHold.ID, Note: "本批包含修正"}
	thirdRequest.RollbackAcknowledgement = ack
	refused(third.path("publish"), thirdRequest, "approval_predates_rollback")
	thirdRequest = approve(third)
	thirdRequest.RollbackAcknowledgement = ack
	stuck := publish(third, thirdRequest, domain.DeploymentFailed)
	if !stuck.Abandonable || holds() != 1 || stuck.Policy.RollbackAcknowledgement == nil {
		t.Fatalf("third publish = %+v, holds %d", stuck, holds())
	}

	// 放棄卡住的發版與退版在同一交易完成；這次經由 GitLab adapter 核對 CI 變數往返。
	platform := &productionGitLab{git: git, visible: true, evidenceAvailable: true}
	client := gitlab.New(&http.Client{Transport: platform}, func(context.Context, domain.RepositoryID) (gitlab.Connection, error) {
		return gitlab.Connection{BaseURL: "https://gitlab.example", AllowAnonymous: true,
			Environments: map[domain.Environment]string{domain.EnvPROD: "production"}}, nil
	}, nil)
	adapter := NewWorker(state, git, git.executor, gitlab.NewCI(client, ledger), WorkerOptions{})
	recovery := request
	recovery.AbandonPublishID = stuck.ID
	recovered := callRelease[Rollback](t, api, http.MethodPost, boardPath+"/rollbacks", recovery, http.StatusAccepted)
	if got := callRelease[Publish](t, api, http.MethodGet, "/api/v1/publishes/"+stuck.ID, nil, http.StatusOK); got.Status != Abandoned {
		t.Fatalf("stuck publish = %+v", got)
	}
	for range 6 {
		execSQL(t, db, `UPDATE release_rollbacks SET next_attempt_at=clock_timestamp() WHERE id=$1 AND next_attempt_at IS NOT NULL`, recovered.ID)
		runReleaseStep(t, adapter)
	}
	recovered = callRelease[Rollback](t, api, http.MethodGet, boardPath+"/rollbacks/"+recovered.ID, nil, http.StatusOK)
	intent := slices.ContainsFunc(platform.variables, func(v struct{ Key, Value string }) bool {
		return v.Key == "HUSKY_DEPLOY_INTENT" && v.Value == "rollback"
	})
	if recovered.Status != RollbackSucceeded || len(platform.posts) != 1 || !intent {
		t.Fatalf("adapter rollback = %+v, posts %d, intent %v", recovered, len(platform.posts), intent)
	}

	// 後續正式部署成功即解除保留。
	runReleaseStep(t, worker) // 清除放棄工作的暫存分支。
	fourth := seedBatch(t, db, first.boardID, "r4", git.next)
	fourthRequest := approve(fourth)
	held := refused(fourth.path("publish"), fourthRequest, "rollback_acknowledgement_required")
	fourthRequest.RollbackAcknowledgement = &RollbackAcknowledgement{HoldID: held["details"].(map[string]any)["holdId"].(string), Note: "已修正"}
	if got := publish(fourth, fourthRequest, domain.DeploymentSucceeded); got.Status != Succeeded || holds() != 0 {
		t.Fatalf("fourth publish = %+v, holds %d", got, holds())
	}

	// TW-AC13：模擬重啟後仍查不到結果，放棄後舊 worker 即使收到成功回報也不能覆寫。
	currentProduction := func() string {
		t.Helper()
		var operationID string
		if err := db.Pool().QueryRow(t.Context(), `SELECT current_operation_id FROM control_center_target_observations
			WHERE board_id=$1 AND target_environment='production'`, first.boardID).Scan(&operationID); err != nil {
			t.Fatal(err)
		}
		return operationID
	}
	before := currentProduction()
	fifth := seedBatch(t, db, first.boardID, "r5", git.next)
	fifthRequest := approve(fifth)
	pending := callRelease[Rollback](t, api, http.MethodPost, boardPath+"/rollbacks", request, http.StatusAccepted)
	abandonPath := "/api/v1/rollbacks/" + pending.ID + "/abandon"
	restart := func() { runReleaseStep(t, NewWorker(state, git, git.executor, ci, WorkerOptions{})) }
	restart()
	refuseAbandon(pending.ID)
	restart()
	dispatched := len(ci.requests)
	operation := ci.requests[dispatched-1].OperationID
	success := ci.attempts[operation]
	setOutcome(ci, domain.DeploymentUnknown)
	due := func() {
		execSQL(t, db, `UPDATE release_rollbacks SET next_attempt_at=clock_timestamp() WHERE id=$1`, pending.ID)
	}
	for range 2 {
		due()
		restart()
	}
	pending = callRelease[Rollback](t, api, http.MethodGet, boardPath+"/rollbacks/"+pending.ID, nil, http.StatusOK)
	if pending.Status != RollbackUnknown {
		t.Fatalf("pending = %+v", pending)
	}
	refused(fifth.path("publish"), fifthRequest, "rollback_in_progress")
	callReleaseAs(t, api, "repo-reader", http.MethodPost, abandonPath, reason, http.StatusForbidden)
	for _, value := range []string{"  ", strings.Repeat("字", 501)} {
		callReleaseAs(t, api, "", http.MethodPost, abandonPath, abandonRequest{Reason: value}, http.StatusBadRequest)
	}
	due()
	stale, err := state.claimRollback(t.Context(), time.Minute)
	if err != nil || stale == nil || stale.id != pending.ID {
		t.Fatalf("claim = %+v, %v", stale, err)
	}
	abandoned := callRelease[Rollback](t, api, http.MethodPost, abandonPath, reason, http.StatusOK)
	if abandoned.Status != RollbackAbandoned || abandoned.AbandonedAt == nil || abandoned.AbandonedBy == "" || abandoned.AbandonedReason != reason.Reason || abandoned.RequestReason != request.Reason || abandoned.Retryable {
		t.Fatalf("abandoned = %+v", abandoned)
	}
	refuseAbandon(pending.ID)
	ci.attempts[operation] = success
	if err := worker.advanceRollback(t.Context(), *stale); !errors.Is(err, errLeaseLost) {
		t.Fatalf("late success = %v", err)
	}
	restart()
	if count(t, db, `SELECT count(*) FROM governance_events e JOIN release_rollbacks r ON r.id::text=e.subject_id
		WHERE e.action='rollback.abandoned' AND e.actor_id=r.abandoned_by AND e.detail->>'reason'=r.abandoned_reason AND r.phase='abandoned'`) != 1 {
		t.Fatal("missing or duplicate abandonment audit")
	}
	if currentProduction() != before || len(ci.requests) != dispatched || git.main(t) != git.next || holds() != 0 ||
		count(t, db, `SELECT count(*) FROM orchestration_target_reservations WHERE operation_id LIKE 'rollback-%'`) != 0 ||
		count(t, db, `SELECT count(*) FROM orchestration_deployments WHERE operation_id LIKE 'rollback-%' AND status='unknown' AND evidence IS NULL`) != 1 {
		t.Fatal("abandonment changed evidence, main, dispatch count or target occupancy")
	}
	if got := publish(fifth, approve(fifth), domain.DeploymentSucceeded); got.Status != Succeeded {
		t.Fatalf("publish after abandonment = %+v", got)
	}
}

// setOutcome 改寫最後一次派送的 CI 回報。
func setOutcome(ci *releaseCI, status domain.DeploymentStatus) {
	id := ci.requests[len(ci.requests)-1].OperationID
	attempt := ci.attempts[id]
	attempt.Status, attempt.Evidence = status, nil
	ci.attempts[id] = attempt
}

func execSQL(t *testing.T, db *store.Store, query string, args ...any) {
	t.Helper()
	if _, err := db.Pool().Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, db *store.Store, query string) (n int) {
	t.Helper()
	if err := db.Pool().QueryRow(t.Context(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seedBatch 建立一個已在 UAT 驗收、基底與候選都是目前 main 的批次。
func seedBatch(t *testing.T, db *store.Store, boardID, key, sha string) releaseFixture {
	t.Helper()
	number, _ := strconv.Atoi(strings.TrimPrefix(key, "r"))
	next := releaseFixture{boardID: boardID, selection: Selection{ArtifactID: "sha256:" + strings.Repeat(strconv.Itoa(number), 64)}}
	operation, ref := key+"-uat", "refs/heads/preview/release/"+key+"/confirmed"
	evidence := domain.DeploymentEvidence{Environment: domain.EnvUAT, SHA: sha, ArtifactID: next.selection.ArtifactID,
		Pipeline: domain.Pipeline{ID: operation, URL: "https://gitlab.example/1/-/pipelines/" + operation}, DeploymentID: operation, DeployedAt: time.Now().UTC()}
	err := pgx.BeginFunc(t.Context(), db.Pool(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), `INSERT INTO board_lists (board_id,kind,position,release_key)
			VALUES ($1,'release',(SELECT max(position)+1 FROM board_lists WHERE board_id=$1),$2) RETURNING id`,
			boardID, key).Scan(&next.listID); err != nil {
			return err
		}
		snapshot := domain.RunSnapshot{ListRevision: 1, BaseSHA: sha, Cards: []domain.CardSnapshot{}}
		if err := tx.QueryRow(t.Context(), `INSERT INTO orchestration_runs
			(board_id,list_id,release_key,environment,created_at,snapshot,base_ref,preview_ref,candidate_sha,status)
			VALUES ($1,$2,$3,'UAT',clock_timestamp(),$4,'refs/heads/main',$5,$6,'succeeded') RETURNING id`,
			boardID, next.listID, key, snapshot, ref, sha).Scan(&next.selection.RunID); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO orchestration_dispatches
			(operation_id,board_id,run_id,candidate_ref,candidate_sha,environment,target_environment)
			VALUES ($1,$2,$3,$4,$5,'UAT','UAT')`, operation, boardID, next.selection.RunID, ref, sha); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO orchestration_deployments
			(operation_id,status,started_at,pipeline_id,pipeline_url,deployment_id,evidence)
			VALUES ($1,'succeeded',clock_timestamp(),$2,$3,$4,$5)`,
			operation, evidence.Pipeline.ID, evidence.Pipeline.URL, evidence.DeploymentID, evidence); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `UPDATE orchestration_environments
			SET current_operation_id=$2, last_success_operation_id=$2 WHERE board_id=$1 AND environment='UAT'`, boardID, operation)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return next
}
