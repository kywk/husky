package release

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/orchestration"
	"husky/internal/provider"
	"husky/internal/webhooks"
)

type rollbackJob struct {
	id, boardID, runID, environment, target, targetID string
	sha, artifactID                                   string
	targetConfig                                      *domain.TargetConfig
	status                                            RollbackStatus
	code, reason                                      string
	attempts                                          int
	operationID                                       string
	nextAttempt                                       *time.Time
	generation                                        int64
}

func (j rollbackJob) pinRef() string { return "refs/heads/preview/production/rollback-" + j.id }

func (j rollbackJob) request() provider.DeploymentRequest {
	return provider.DeploymentRequest{
		OperationID: j.operationID, RunID: j.runID, CandidateRef: j.pinRef(), CandidateSHA: j.sha,
		Environment: domain.Environment(j.environment), TargetEnvironment: j.target, ArtifactID: j.artifactID,
		TargetConfig: j.targetConfig, Intent: provider.IntentRollback,
	}
}

func (s *Store) claimRollback(ctx context.Context, lease time.Duration) (*rollbackJob, error) {
	var j rollbackJob
	err := s.db.Pool().QueryRow(ctx, `UPDATE release_rollbacks
		SET generation=generation+1, lease_until=clock_timestamp()+make_interval(secs => $1)
		WHERE id=(SELECT id FROM release_rollbacks
			WHERE next_attempt_at <= clock_timestamp() AND (lease_until IS NULL OR lease_until <= clock_timestamp())
			ORDER BY next_attempt_at,id FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING id::text,board_id::text,run_id::text,environment,target_environment,target_id,sha,artifact_id,
			target_config,phase,code,reason,attempts,COALESCE(operation_id,''),next_attempt_at,generation`, lease.Seconds()).
		Scan(&j.id, &j.boardID, &j.runID, &j.environment, &j.target, &j.targetID, &j.sha, &j.artifactID,
			&j.targetConfig, &j.status, &j.code, &j.reason, &j.attempts, &j.operationID, &j.nextAttempt, &j.generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &j, err
}

func saveRollback(ctx context.Context, db execution, j rollbackJob) error {
	tag, err := db.Exec(ctx, `UPDATE release_rollbacks
		SET phase=$3, code=$4, reason=$5, attempts=$6, operation_id=NULLIF($7,''), next_attempt_at=$8, lease_until=NULL
		WHERE id=$1 AND generation=$2 AND lease_until>clock_timestamp()`,
		j.id, j.generation, j.status, j.code, j.reason, j.attempts, j.operationID, j.nextAttempt)
	return checkLease(tag.RowsAffected(), err)
}

// registerRollback 在同一交易建立派送、取得正式目標席位並寫入 pending 嘗試。
func (s *Store) registerRollback(ctx context.Context, j rollbackJob) error {
	now := time.Now()
	j.status, j.code, j.reason, j.nextAttempt = RollbackDeploying, "", "", &now
	return pgx.BeginFunc(ctx, s.db.Pool(), func(tx pgx.Tx) error {
		if err := s.ledger.RegisterDispatch(ctx, tx, j.boardID, j.request()); err != nil {
			return err
		}
		pending := domain.DeploymentAttempt{OperationID: j.operationID, Status: domain.DeploymentPending, StartedAt: now}
		if err := s.ledger.RecordPublicationAttempt(ctx, tx, j.boardID, pending); err != nil {
			return err
		}
		return saveRollback(ctx, tx, j)
	})
}

// saveRollbackAttempt 保存嘗試現況。結果確定時一併結案派送、更新現行版本、
// 建立退版保留並發出通知。
func (s *Store) saveRollbackAttempt(ctx context.Context, j rollbackJob, attempt domain.DeploymentAttempt) error {
	terminal := j.status == RollbackSucceeded || j.status == RollbackFailed
	return pgx.BeginFunc(ctx, s.db.Pool(), func(tx pgx.Tx) error {
		if terminal {
			if err := s.ledger.CloseDispatch(ctx, tx, j.boardID, j.operationID); err != nil {
				return err
			}
		}
		if attempt.Status == domain.DeploymentSucceeded {
			if err := s.ledger.RecordPublicationEvidence(ctx, tx, j.boardID, attempt); err != nil {
				return err
			}
			attempt.FinishedAt, attempt.DeploymentID = &attempt.Evidence.DeployedAt, attempt.Evidence.DeploymentID
			attempt.Pipeline = &attempt.Evidence.Pipeline
		} else if err := s.ledger.RecordPublicationAttempt(ctx, tx, j.boardID, attempt); err != nil {
			return err
		}
		if terminal {
			// CI 在部署前就失敗時環境未變動，不建立保留。
			if attempt.Status == domain.DeploymentSucceeded || attempt.Status == domain.DeploymentFailed {
				if err := holdProduction(ctx, tx, j); err != nil {
					return err
				}
			}
			if err := webhooks.RecordDeployment(ctx, tx, attempt, j.targetID); err != nil {
				return err
			}
		}
		return saveRollback(ctx, tx, j)
	})
}

// holdProduction 以本次退版取代目標上原有的保留，使先前的核准一併失效。
func holdProduction(ctx context.Context, tx pgx.Tx, j rollbackJob) error {
	if _, err := tx.Exec(ctx, `UPDATE release_rollback_holds SET released_at=clock_timestamp()
		WHERE board_id=$1 AND target_environment=$2 AND released_at IS NULL`, j.boardID, j.target); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO release_rollback_holds (board_id,rollback_id,target_environment) VALUES ($1,$2,$3)`,
		j.boardID, j.id, j.target)
	return err
}

func (w *Worker) advanceRollback(ctx context.Context, j rollbackJob) error {
	target, err := w.state.target(ctx, j.boardID)
	if err != nil {
		return err
	}
	switch j.status {
	case RollbackQueued, RollbackPreparing:
		return w.prepareRollback(ctx, target.repo, j)
	case RollbackDeploying, RollbackUnknown:
		return w.deployRollback(ctx, target.repo, j)
	default:
		return w.cleanRollback(ctx, target.repo, j)
	}
}

var errRollbackRefChanged = errors.New("rollback candidate branch changed")

func (w *Worker) pinRollback(ctx context.Context, repo domain.RepositoryID, j rollbackJob) error {
	sha, found, err := w.refs.LookupRef(ctx, repo, j.pinRef())
	switch {
	case err != nil:
		return err
	case found && sha != j.sha:
		return errRollbackRefChanged
	case found:
		return nil
	}
	return w.git.CompareAndSwapRef(ctx, repo, provider.RefUpdate{Ref: j.pinRef(), NewSHA: j.sha})
}

func (w *Worker) prepareRollback(ctx context.Context, repo domain.RepositoryID, j rollbackJob) error {
	j.status = RollbackPreparing
	if !w.state.rollbackEnabled {
		return w.stopRollback(ctx, j, errRollbackDisabled.Code, errRollbackDisabled.Reason)
	}
	err := w.pinRollback(ctx, repo, j)
	if errors.Is(err, errRollbackRefChanged) {
		return w.stopRollback(ctx, j, "production_ref_changed", "退版的候選分支已變更，請修正分支後重試。")
	}
	if err != nil {
		return w.waitRollback(ctx, j, "production_ref_pending", "等待建立退版的候選分支。")
	}
	next := j
	next.attempts++
	next.operationID = fmt.Sprintf("rollback-%s-%d", j.id, next.attempts)
	err = w.state.registerRollback(ctx, next)
	if errors.Is(err, orchestration.ErrTargetBusy) {
		return w.waitRollback(ctx, j, errRollbackTargetBusy.Code, "等待正式部署目標上的工作完成。")
	}
	return err
}

// stopRollback 結束尚未派送的退版。
func (w *Worker) stopRollback(ctx context.Context, j rollbackJob, code, reason string) error {
	now := time.Now()
	j.status, j.code, j.reason, j.nextAttempt = RollbackFailed, code, reason, &now
	return saveRollback(ctx, w.state.db.Pool(), j)
}

func (w *Worker) waitRollback(ctx context.Context, j rollbackJob, code, reason string) error {
	next := time.Now().Add(pollDelay)
	j.code, j.reason, j.nextAttempt = code, reason, &next
	return saveRollback(ctx, w.state.db.Pool(), j)
}

func (w *Worker) deployRollback(ctx context.Context, repo domain.RepositoryID, j rollbackJob) error {
	last, err := w.state.rollbackAttempt(ctx, j.operationID)
	if err != nil {
		return err
	}
	attempt, found, err := w.ci.LookupDeployment(ctx, repo, j.operationID)
	if err != nil {
		return w.rollbackDispatchOutcome(ctx, j, last, err, "等待查詢退版部署結果。")
	}
	if !found {
		if last.Pipeline != nil || last.DeploymentID != "" {
			return w.rollbackDispatchOutcome(ctx, j, last, nil, "等待核對已啟動的退版部署。")
		}
		if !w.state.rollbackEnabled {
			last.Status, last.Reason = domain.DeploymentCIFailed, errRollbackDisabled.Reason
			return w.finishRollback(ctx, j, last, errRollbackDisabled.Code, errRollbackDisabled.Reason)
		}
		// 重試與前次清理可能交錯，派送前再確認候選分支。
		if err := w.pinRollback(ctx, repo, j); err != nil {
			return w.waitRollback(ctx, j, "production_ref_pending", "等待核對退版的候選分支。")
		}
		pipeline, err := w.ci.StartDeployment(ctx, repo, j.request())
		if err != nil || pipeline.ID == "" {
			return w.rollbackDispatchOutcome(ctx, j, last, err, "等待核對 GitLab 是否已建立退版 pipeline。")
		}
		last.Status, last.Pipeline, last.Reason = domain.DeploymentDeploying, &pipeline, ""
		return w.pollRollback(ctx, j, last)
	}
	if attempt.OperationID != last.OperationID ||
		(last.Pipeline != nil && attempt.Pipeline != nil && last.Pipeline.ID != attempt.Pipeline.ID) ||
		(last.DeploymentID != "" && attempt.DeploymentID != "" && last.DeploymentID != attempt.DeploymentID) {
		return w.rollbackDispatchOutcome(ctx, j, last, nil, "GitLab 回報的操作或部署識別不符，等待核對退版部署。")
	}
	if attempt.Pipeline == nil {
		attempt.Pipeline = last.Pipeline
	}
	if attempt.DeploymentID == "" {
		attempt.DeploymentID = last.DeploymentID
	}
	attempt.StartedAt = last.StartedAt
	switch attempt.Status {
	case domain.DeploymentSucceeded:
		if !matchesEvidence(attempt.Evidence, domain.Environment(j.environment), j.sha, j.artifactID) ||
			(attempt.Pipeline != nil && attempt.Pipeline.ID != attempt.Evidence.Pipeline.ID) ||
			(attempt.DeploymentID != "" && attempt.DeploymentID != attempt.Evidence.DeploymentID) {
			const reason = "退版部署的版本或產物不符，請核對正式環境後再重試。"
			attempt.Status, attempt.Evidence, attempt.Reason = domain.DeploymentFailed, nil, reason
			return w.finishRollback(ctx, j, attempt, "production_evidence_mismatch", reason)
		}
		now := time.Now()
		j.status, j.code, j.reason, j.nextAttempt = RollbackSucceeded, "", "", &now
		return w.state.saveRollbackAttempt(ctx, j, attempt)
	case domain.DeploymentCIFailed, domain.DeploymentFailed:
		return w.finishRollback(ctx, j, attempt, "production_failed", "退版部署失敗，請處理 pipeline 問題後重試。")
	case domain.DeploymentPending, domain.DeploymentDeploying:
		attempt.Evidence = nil
		return w.pollRollback(ctx, j, attempt)
	default:
		last.Pipeline, last.DeploymentID = attempt.Pipeline, attempt.DeploymentID
		return w.rollbackDispatchOutcome(ctx, j, last, nil, "等待核對退版部署的環境、版本與產物。")
	}
}

func (w *Worker) pollRollback(ctx context.Context, j rollbackJob, attempt domain.DeploymentAttempt) error {
	next := time.Now().Add(pollDelay)
	j.status, j.code, j.reason, j.nextAttempt = RollbackDeploying, "", "", &next
	return w.state.saveRollbackAttempt(ctx, j, attempt)
}

func (w *Worker) finishRollback(ctx context.Context, j rollbackJob, attempt domain.DeploymentAttempt, code, reason string) error {
	now := time.Now()
	if attempt.FinishedAt == nil {
		attempt.FinishedAt = &now
	}
	if attempt.Reason == "" {
		attempt.Reason = reason
	}
	j.status, j.code, j.reason, j.nextAttempt = RollbackFailed, code, reason, &now
	return w.state.saveRollbackAttempt(ctx, j, attempt)
}

func (w *Worker) rollbackDispatchOutcome(ctx context.Context, j rollbackJob, last domain.DeploymentAttempt, dispatchErr error, pending string) error {
	var rejection provider.DispatchRejection
	if errors.As(dispatchErr, &rejection) && rejection.Valid() && last.Pipeline == nil && last.DeploymentID == "" {
		last.Status, last.Reason = domain.DeploymentCIFailed, rejection.Error()
		return w.finishRollback(ctx, j, last, "production_dispatch_rejected",
			"GitLab 回報："+rejection.Error()+"。請修正 CI 設定後重試。")
	}
	last.Status, last.Reason = domain.DeploymentUnknown, pending
	next := time.Now().Add(pollDelay)
	j.status, j.code, j.reason, j.nextAttempt = RollbackUnknown, "production_lookup_pending", pending, &next
	return w.state.saveRollbackAttempt(ctx, j, last)
}

func (s *Store) rollbackAttempt(ctx context.Context, operationID string) (domain.DeploymentAttempt, error) {
	attempt := domain.DeploymentAttempt{OperationID: operationID}
	var pipeline domain.Pipeline
	err := s.db.Pool().QueryRow(ctx, `SELECT status,started_at,pipeline_id,pipeline_url,deployment_id,reason
		FROM orchestration_deployments WHERE operation_id=$1`, operationID).
		Scan(&attempt.Status, &attempt.StartedAt, &pipeline.ID, &pipeline.URL, &attempt.DeploymentID, &attempt.Reason)
	if pipeline.ID != "" {
		attempt.Pipeline = &pipeline
	}
	return attempt, err
}

// cleanRollback 移除已結案退版的暫存分支；失敗時稍後再試，保留原結果。
func (w *Worker) cleanRollback(ctx context.Context, repo domain.RepositoryID, j rollbackJob) error {
	sha, found, err := w.refs.LookupRef(ctx, repo, j.pinRef())
	if err == nil && found && sha == j.sha {
		err = w.git.CompareAndSwapRef(ctx, repo, provider.RefUpdate{Ref: j.pinRef(), ExpectedSHA: sha})
		if errors.Is(err, provider.ErrRefChanged) {
			err = nil
		}
	}
	j.nextAttempt = nil
	if err != nil {
		next := time.Now().Add(abandonedCleanupDelay)
		j.nextAttempt = &next
	}
	return errors.Join(saveRollback(ctx, w.state.db.Pool(), j), err)
}
