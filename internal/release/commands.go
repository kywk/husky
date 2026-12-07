package release

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/governance"
	"husky/internal/orchestration"
	"husky/internal/store"
)

const approvalFields = `id, board_id, list_id, release_key, run_id, candidate_sha, artifact_id, actor_id, approved_at, uat_deployment, target_configs`

func scanApproval(row pgx.Row) (Approval, domain.DeploymentEvidence, error) {
	var approval Approval
	var evidence domain.DeploymentEvidence
	err := row.Scan(&approval.ID, &approval.BoardID, &approval.ReleaseListID, &approval.ReleaseKey, &approval.RunID,
		&approval.SHA, &approval.ArtifactID, &approval.ActorID, &approval.ApprovedAt, &evidence, &approval.Targets)
	return approval, evidence, err
}

func (s *Store) approve(ctx context.Context, boardID, listID, actor string, selection Selection) (Approval, error) {
	var approval Approval
	err := s.withBoard(ctx, boardID, func(tx pgx.Tx) error {
		list, archived, err := readList(ctx, tx, boardID, listID)
		if err != nil {
			return err
		}
		if archived {
			return errArchived
		}
		run, binding, err := readCandidateRun(ctx, tx, boardID, list, selection.RunID)
		if err != nil {
			return err
		}
		environment, err := verificationTarget(ctx, tx, boardID, list)
		if err != nil {
			return err
		}
		evidence, err := currentEvidence(run, selection.ArtifactID, list.verificationEnvironment(), environment)
		if err != nil {
			return err
		}
		_, targets, err := readApprovalTargets(ctx, tx, boardID, list, run.ID)
		if err != nil {
			return err
		}
		if !matchesVerificationConfig(run, targets.Verification) {
			return errCandidateChanged
		}
		if run.TargetConfig != nil {
			targets.Verification = run.TargetConfig
		}
		approval, _, err = scanApproval(tx.QueryRow(ctx, `INSERT INTO release_approvals (
			board_id,list_id,release_key,run_id,candidate_sha,artifact_id,actor_id,uat_deployment,target_configs
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (list_id,run_id,artifact_id,actor_id) DO NOTHING
		RETURNING `+approvalFields, boardID, list.ID, list.ReleaseKey, run.ID, run.CandidateSHA, selection.ArtifactID, actor, evidence, targets))
		created := err == nil
		if errors.Is(err, pgx.ErrNoRows) {
			approval, _, err = scanApproval(tx.QueryRow(ctx, `SELECT `+approvalFields+` FROM release_approvals
				WHERE board_id=$1 AND list_id=$2 AND run_id=$3 AND artifact_id=$4 AND actor_id=$5`,
				boardID, list.ID, run.ID, selection.ArtifactID, actor))
		}
		if err == nil && !approval.Targets.compatible(targets) {
			return errCandidateChanged
		}
		approval.Batch = binding
		if err != nil || !created {
			return err
		}
		return governance.Record(ctx, tx, governance.Event{BoardID: boardID, ActorID: actor,
			Action: governance.ReleaseApproved, SubjectID: approval.ID, Detail: releaseDetail(approval)})
	})
	return approval, err
}

func (s *Store) publish(ctx context.Context, boardID, listID, actor string, request PublishRequest) (Publish, error) {
	var published job
	err := s.withBoard(ctx, boardID, func(tx pgx.Tx) error {
		existing, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobFields+` FROM release_publish_jobs
			WHERE board_id=$1 AND list_id=$2 AND run_id=$3 AND artifact_id=$4`, boardID, listID, request.RunID, request.ArtifactID))
		if err == nil {
			published, err = resumePublish(ctx, tx, existing, actor, request.ApprovalID)
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		published, err = newPublish(ctx, tx, boardID, listID, actor, request)
		if err != nil {
			return err
		}
		return recordPublish(ctx, tx, published, actor, governance.ReleasePublishRequested, releaseDetail(published.candidate.Approval))
	})
	return published.view(), err
}

func resumePublish(ctx context.Context, tx pgx.Tx, existing job, actor, approvalID string) (job, error) {
	if approvalID != "" && approvalID != existing.ApprovalID {
		return job{}, errApprovalRequired
	}
	if existing.view().Status != Retryable {
		return existing, nil
	}
	err := tx.QueryRow(ctx, `UPDATE release_publish_jobs SET next_attempt_at=clock_timestamp(),code='',reason=''
		WHERE id=$1 RETURNING next_attempt_at`, existing.ID).Scan(&existing.nextAttempt)
	if err != nil {
		return existing, err
	}
	detail := releaseDetail(existing.candidate.Approval)
	detail["previousCode"] = existing.Code
	existing.Code, existing.Reason = "", ""
	return existing, recordPublish(ctx, tx, existing, actor, governance.ReleasePublishResumed, detail)
}

func releaseDetail(approval Approval) map[string]any {
	return map[string]any{
		"releaseKey": approval.ReleaseKey, "releaseListId": approval.ReleaseListID, "approvalId": approval.ID,
		"runId": approval.RunID, "sha": approval.SHA, "artifactId": approval.ArtifactID,
	}
}

func recordPublish(ctx context.Context, tx pgx.Tx, published job, actor string, action governance.Action, detail map[string]any) error {
	return governance.Record(ctx, tx, governance.Event{BoardID: published.BoardID, ActorID: actor,
		Action: action, SubjectID: published.ID, Detail: detail})
}

func newPublish(ctx context.Context, tx pgx.Tx, boardID, listID, actor string, request PublishRequest) (job, error) {
	list, archived, err := readList(ctx, tx, boardID, listID)
	if err != nil {
		return job{}, err
	}
	if archived {
		return job{}, errArchived
	}
	var open bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM release_publish_jobs
		WHERE board_id=$1 AND phase NOT IN ('complete','revalidation_required'))`, boardID).Scan(&open)
	if err != nil {
		return job{}, err
	}
	if open {
		return job{}, errPublishing
	}
	approval, evidence, err := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalFields+` FROM release_approvals
		WHERE board_id=$1 AND list_id=$2 AND run_id=$3 AND artifact_id=$4 AND (NULLIF($5,'') IS NULL OR id=NULLIF($5,'')::uuid)
		ORDER BY approved_at DESC,id LIMIT 1`, boardID, list.ID, request.RunID, request.ArtifactID, request.ApprovalID))
	if errors.Is(err, pgx.ErrNoRows) {
		return job{}, errApprovalRequired
	}
	if err != nil {
		return job{}, err
	}
	run, binding, err := readCandidateRun(ctx, tx, boardID, list, request.RunID)
	if err != nil {
		return job{}, err
	}
	if run.CandidateSHA != approval.SHA || !matchesEvidence(&evidence, list.verificationEnvironment(), approval.SHA, approval.ArtifactID) ||
		successfulEvidence(run, evidence) == nil {
		return job{}, errCandidateChanged
	}
	baseRef, targets, err := readApprovalTargets(ctx, tx, boardID, list, run.ID)
	if err != nil {
		return job{}, err
	}
	if !matchesVerificationConfig(run, targets.Verification) || !approval.Targets.compatible(targets) {
		return job{}, errCandidateChanged
	}
	if approval.Targets == nil {
		approval.Targets = targets
	}
	var production string
	if approval.Targets.Production != nil {
		production = approval.Targets.Production.Environment
	}
	approval.Batch = binding
	frozen := candidate{Approval: approval, Snapshot: run.Snapshot, UATDeployment: evidence, BaseRef: baseRef, ProductionEnvironment: production}
	return scanJob(tx.QueryRow(ctx, `INSERT INTO release_publish_jobs (board_id,list_id,approval_id,run_id,artifact_id,requested_by,candidate)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+jobFields, boardID, list.ID, approval.ID, run.ID, request.ArtifactID, actor, frozen))
}

func readCandidateRun(ctx context.Context, tx pgx.Tx, boardID string, list releaseList, runID string) (domain.Run, *BatchBinding, error) {
	run, err := orchestration.NewQueries(tx).GetRun(ctx, boardID, runID)
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, store.ErrNotFound) {
		return domain.Run{}, nil, errCandidateChanged
	}
	if err != nil {
		return domain.Run{}, nil, err
	}
	if run.ID != runID {
		return domain.Run{}, nil, errCandidateChanged
	}
	if list.binding != nil {
		if !matchesConfiguredList(boardID, list, run) {
			return domain.Run{}, nil, errCandidateChanged
		}
		binding, err := configuredRunBinding(ctx, tx, boardID, list, run)
		return run, binding, err
	}
	if !matchesList(boardID, list.List, run) {
		return domain.Run{}, nil, errCandidateChanged
	}
	return run, nil, nil
}
