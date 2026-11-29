package orchestration

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/store"
)

var (
	lineIdentifier          = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	errCandidateUnconfirmed = errors.New("candidate has no verified deployment artifact")
	errReleaseTarget        = errors.New("target requires formal release approval")
	errRunNotRetryable      = errors.New("run cannot be retried")
)

type lineRevisionConflict struct{ current domain.Revision }

func (e lineRevisionConflict) Error() string { return "deployment line revision changed" }

type fanoutRequest struct {
	ExpectedRevision domain.Revision `json:"expectedRevision"`
	TargetIDs        []string        `json:"targetIds"`
}

func (r fanoutRequest) validate() error {
	if r.ExpectedRevision <= 0 || len(r.TargetIDs) == 0 {
		return fmt.Errorf("%w: expectedRevision and at least one targetId are required", store.ErrInvalid)
	}
	seen := make(map[string]bool, len(r.TargetIDs))
	for _, id := range r.TargetIDs {
		if !lineIdentifier.MatchString(id) || seen[id] {
			return fmt.Errorf("%w: targetIds must be valid and distinct", store.ErrInvalid)
		}
		seen[id] = true
	}
	return nil
}

func (s *Store) fanout(ctx context.Context, boardID, candidateID string, request fanoutRequest, now time.Time) ([]domain.Run, error) {
	if _, err := uuid(candidateID); err != nil {
		return nil, err
	}
	runs := make([]domain.Run, 0, len(request.TargetIDs))
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var revision domain.Revision
		var configRevision int64
		if err := tx.QueryRow(ctx, `SELECT lines_revision, lines_config_revision FROM boards WHERE id = $1 FOR UPDATE`, boardID).
			Scan(&revision, &configRevision); err != nil {
			return err
		}
		if request.ExpectedRevision != revision {
			return lineRevisionConflict{revision}
		}
		queries := NewQueries(tx)
		candidate, err := queries.GetRun(ctx, boardID, candidateID)
		if err != nil {
			return err
		}
		if candidate.CandidateID != candidate.ID || candidate.CandidateSHA == "" || candidate.ArtifactID == "" ||
			!hasVerifiedArtifact(candidate) {
			return errCandidateUnconfirmed
		}
		for _, targetID := range request.TargetIDs {
			var target string
			var production bool
			err := tx.QueryRow(ctx, `SELECT t.target_environment, t.release_target OR t.target_environment = b.production_environment
				FROM orchestration_line_target_names t JOIN boards b ON b.id = t.board_id
				WHERE t.board_id = $1 AND t.config_revision = $2 AND t.target_id = $3`, boardID, configRevision, targetID).
				Scan(&target, &production)
			if err != nil {
				return err
			}
			if production {
				return errReleaseTarget
			}
			if target == candidate.TargetEnvironment {
				runs = append(runs, candidate)
				continue
			}
			id, err := enqueueCandidateTarget(ctx, tx, candidate, configRevision, targetID, target, now)
			if err != nil {
				return err
			}
			run, err := queries.GetRun(ctx, boardID, id)
			if err != nil {
				return err
			}
			runs = append(runs, run)
		}
		return nil
	})
	return runs, err
}

func hasVerifiedArtifact(run domain.Run) bool {
	request := provider.DeploymentRequest{CandidateSHA: run.CandidateSHA, Environment: run.Environment, ArtifactID: run.ArtifactID}
	for _, attempt := range run.Deployments {
		if attempt.Status == domain.DeploymentSucceeded && validSuccess(request, attempt.Evidence, domain.Pipeline{}, "") {
			return true
		}
	}
	return false
}

func enqueueCandidateTarget(ctx context.Context, tx pgx.Tx, candidate domain.Run, configRevision int64, targetID, target string, now time.Time) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		SELECT id::text FROM orchestration_runs WHERE board_id = $1 AND candidate_run_id = $2 AND target_environment = $3
	`, candidate.BoardID, candidate.ID, target).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO orchestration_runs(id, board_id, list_id, release_key, environment, target_environment, created_at,
		    snapshot, base_ref, preview_ref, candidate_sha, status, queued_at, line_id, stage_id, target_id,
		    config_revision, source_revision, candidate_run_id, artifact_id)
		SELECT $1, r.board_id, r.list_id, r.release_key, $5, $5, $6, r.snapshot, r.base_ref, $7, r.candidate_sha,
		       'queued', $6, $8, $9, $4, $10, r.source_revision, r.id, $11
		  FROM orchestration_runs r WHERE r.board_id = $2 AND r.id = $3
	`, id, candidate.BoardID, candidate.ID, targetID, target, now, linePreviewRef(id), candidate.LineID, candidate.StageID,
		configRevision, candidate.ArtifactID)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO orchestration_merge_steps(run_id, ordinal, kind, card_id, input_sha, status, result_sha, conflict_files)
		SELECT $1, ordinal, kind, card_id, input_sha, status, result_sha, conflict_files
		  FROM orchestration_merge_steps WHERE run_id = $2
	`, id, candidate.ID)
	return id, err
}

func retryLineRun(ctx context.Context, tx pgx.Tx, boardID, runID string, now time.Time) error {
	var status domain.RunStatus
	var candidate, target, targetID, successRef string
	err := tx.QueryRow(ctx, `SELECT status, candidate_sha, target_environment, target_id, success_ref FROM orchestration_runs
		WHERE board_id = $1 AND id = $2 AND line_id IS NOT NULL`, boardID, runID).Scan(&status, &candidate, &target, &targetID, &successRef)
	if err != nil {
		return err
	}
	switch status {
	case domain.RunRefSyncPending:
		_, err := tx.Exec(ctx, `UPDATE orchestration_runs SET next_action_at = LEAST(next_action_at, $2),
			fixed_ref_expected_sha = CASE WHEN lease_until > $2 THEN fixed_ref_expected_sha END WHERE id = $1`, runID, now)
		return err
	case domain.RunDeploying, domain.RunAwaitingReconciliation:
		_, err := tx.Exec(ctx, `UPDATE orchestration_runs SET next_action_at = LEAST(next_action_at, $2) WHERE id = $1`, runID, now)
		return err
	case domain.RunFailed:
		production, err := isReleaseTarget(ctx, tx, boardID, target)
		if err != nil {
			return err
		}
		if production {
			return errReleaseTarget
		}
		if candidate == "" {
			return errRunNotRetryable
		}
		if err := store.ValidateSuccessBranchRetry(ctx, tx, boardID, successRef, targetID, target); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE orchestration_runs SET status = 'queued', queued_at = $2, reason = '' WHERE id = $1`, runID, now)
		return err
	case domain.RunQueued, domain.RunMerging, domain.RunSucceeded:
		return nil
	default:
		return errRunNotRetryable
	}
}
