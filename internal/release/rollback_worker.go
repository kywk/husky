package release

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/message"
	"husky/internal/orchestration"
	"husky/internal/provider"
	"husky/internal/webhooks"
)

type rollbackJob struct {
	id, boardID, runID, environment, target, targetID string
	sha, artifactID                                   string
	targetConfig                                      *domain.TargetConfig
	status                                            RollbackStatus
	code                                              string
	message.Message
	attempts    int
	operationID string
	nextAttempt *time.Time
	generation  int64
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
			target_config,phase,code,reason_fields(reason,reason_message),attempts,COALESCE(operation_id,''),next_attempt_at,generation`, lease.Seconds()).
		Scan(&j.id, &j.boardID, &j.runID, &j.environment, &j.target, &j.targetID, &j.sha, &j.artifactID,
			&j.targetConfig, &j.status, &j.code, &j.Message, &j.attempts, &j.operationID, &j.nextAttempt, &j.generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &j, err
}

func saveRollback(ctx context.Context, db execution, j rollbackJob) error {
	tag, err := db.Exec(ctx, `UPDATE release_rollbacks
		SET phase=$3, code=$4, reason=$5, reason_message=$9, attempts=$6, operation_id=NULLIF($7,''), next_attempt_at=$8, lease_until=NULL
		WHERE id=$1 AND generation=$2 AND lease_until>clock_timestamp()`,
		j.id, j.generation, j.status, j.code, j.Reason, j.attempts, j.operationID, j.nextAttempt, j.Message)
	return checkLease(tag.RowsAffected(), err)
}

// registerRollback 在同一交易建立派送、取得正式目標席位並寫入 pending 嘗試。
func (s *Store) registerRollback(ctx context.Context, j rollbackJob) error {
	now := time.Now()
	j.status, j.code, j.Message, j.nextAttempt = RollbackDeploying, "", message.Message{}, &now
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
		return w.stopRollback(ctx, j, errRollbackDisabled.Code, errRollbackDisabled.Message)
	}
	err := w.pinRollback(ctx, repo, j)
	if errors.Is(err, errRollbackRefChanged) {
		return w.stopRollback(ctx, j, "production_ref_changed", message.RollbackRefChanged)
	}
	if err != nil {
		return w.waitRollback(ctx, j, "production_ref_pending", message.RollbackRefCreatePending)
	}
	next := j
	next.attempts++
	next.operationID = fmt.Sprintf("rollback-%s-%d", j.id, next.attempts)
	err = w.state.registerRollback(ctx, next)
	if errors.Is(err, orchestration.ErrTargetBusy) {
		return w.waitRollback(ctx, j, errRollbackTargetBusy.Code, message.ProductionTargetBusy)
	}
	return err
}

// stopRollback 結束尚未派送的退版。
func (w *Worker) stopRollback(ctx context.Context, j rollbackJob, code string, reason message.Message) error {
	now := time.Now()
	j.status, j.code, j.Message, j.nextAttempt = RollbackFailed, code, reason, &now
	return saveRollback(ctx, w.state.db.Pool(), j)
}

func (w *Worker) waitRollback(ctx context.Context, j rollbackJob, code string, reason message.Message) error {
	next := time.Now().Add(pollDelay)
	j.code, j.Message, j.nextAttempt = code, reason, &next
	return saveRollback(ctx, w.state.db.Pool(), j)
}

func (w *Worker) deployRollback(ctx context.Context, repo domain.RepositoryID, j rollbackJob) error {
	last, err := w.state.rollbackAttempt(ctx, j.operationID)
	if err != nil {
		return err
	}
	attempt, found, err := w.ci.LookupDeployment(ctx, repo, j.operationID)
	if err != nil {
		return w.rollbackDispatchOutcome(ctx, j, last, err, message.RollbackResultPending)
	}
	if !found {
		if last.Pipeline != nil || last.DeploymentID != "" {
			return w.rollbackDispatchOutcome(ctx, j, last, nil, message.RollbackStartedPending)
		}
		if !w.state.rollbackEnabled {
			last.Status, last.Message = domain.DeploymentCIFailed, errRollbackDisabled.Message
			return w.finishRollback(ctx, j, last, errRollbackDisabled.Code, errRollbackDisabled.Message)
		}
		// 重試與前次清理可能交錯，派送前再確認候選分支。
		if err := w.pinRollback(ctx, repo, j); err != nil {
			return w.waitRollback(ctx, j, "production_ref_pending", message.RollbackRefCheckPending)
		}
		pipeline, err := w.ci.StartDeployment(ctx, repo, j.request())
		if err != nil || pipeline.ID == "" {
			return w.rollbackDispatchOutcome(ctx, j, last, err, message.RollbackPipelinePending)
		}
		last.Status, last.Pipeline, last.Message = domain.DeploymentDeploying, &pipeline, message.Message{}
		return w.pollRollback(ctx, j, last)
	}
	if attempt.OperationID != last.OperationID ||
		(last.Pipeline != nil && attempt.Pipeline != nil && last.Pipeline.ID != attempt.Pipeline.ID) ||
		(last.DeploymentID != "" && attempt.DeploymentID != "" && last.DeploymentID != attempt.DeploymentID) {
		return w.rollbackDispatchOutcome(ctx, j, last, nil, message.RollbackOperationMismatch)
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
			reason := message.RollbackEvidenceMismatch
			attempt.Status, attempt.Evidence, attempt.Message = domain.DeploymentFailed, nil, reason
			return w.finishRollback(ctx, j, attempt, "production_evidence_mismatch", reason)
		}
		now := time.Now()
		j.status, j.code, j.Message, j.nextAttempt = RollbackSucceeded, "", message.Message{}, &now
		return w.state.saveRollbackAttempt(ctx, j, attempt)
	case domain.DeploymentCIFailed, domain.DeploymentFailed:
		return w.finishRollback(ctx, j, attempt, "production_failed", message.RollbackFailed)
	case domain.DeploymentPending, domain.DeploymentDeploying:
		attempt.Evidence = nil
		return w.pollRollback(ctx, j, attempt)
	default:
		last.Pipeline, last.DeploymentID = attempt.Pipeline, attempt.DeploymentID
		return w.rollbackDispatchOutcome(ctx, j, last, nil, message.RollbackEvidencePending)
	}
}

func (w *Worker) pollRollback(ctx context.Context, j rollbackJob, attempt domain.DeploymentAttempt) error {
	next := time.Now().Add(pollDelay)
	j.status, j.code, j.Message, j.nextAttempt = RollbackDeploying, "", message.Message{}, &next
	return w.state.saveRollbackAttempt(ctx, j, attempt)
}

func (w *Worker) finishRollback(ctx context.Context, j rollbackJob, attempt domain.DeploymentAttempt, code string, reason message.Message) error {
	now := time.Now()
	if attempt.FinishedAt == nil {
		attempt.FinishedAt = &now
	}
	if attempt.Reason == "" {
		attempt.Message = reason
	}
	j.status, j.code, j.Message, j.nextAttempt = RollbackFailed, code, reason, &now
	return w.state.saveRollbackAttempt(ctx, j, attempt)
}

func (w *Worker) rollbackDispatchOutcome(ctx context.Context, j rollbackJob, last domain.DeploymentAttempt, dispatchErr error, pending message.Message) error {
	var rejection provider.DispatchRejection
	if errors.As(dispatchErr, &rejection) && rejection.Valid() && last.Pipeline == nil && last.DeploymentID == "" {
		last.Status, last.Message = domain.DeploymentCIFailed, rejection.Message()
		return w.finishRollback(ctx, j, last, "production_dispatch_rejected",
			rejected(rejection, message.RollbackWorkflowFiltered, message.RollbackJobsFiltered))
	}
	last.Status, last.Message = domain.DeploymentUnknown, pending
	next := time.Now().Add(pollDelay)
	j.status, j.code, j.Message, j.nextAttempt = RollbackUnknown, "production_lookup_pending", pending, &next
	return w.state.saveRollbackAttempt(ctx, j, last)
}

func (s *Store) rollbackAttempt(ctx context.Context, operationID string) (domain.DeploymentAttempt, error) {
	attempt := domain.DeploymentAttempt{OperationID: operationID}
	var pipeline domain.Pipeline
	err := s.db.Pool().QueryRow(ctx, `SELECT status,started_at,pipeline_id,pipeline_url,deployment_id,reason_fields(reason,reason_message)
		FROM orchestration_deployments WHERE operation_id=$1`, operationID).
		Scan(&attempt.Status, &attempt.StartedAt, &pipeline.ID, &pipeline.URL, &attempt.DeploymentID, &attempt.Message)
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
