package orchestration

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/message"
	"husky/internal/provider"
)

const (
	physicalObservationInterval = 5 * time.Minute
	physicalObservationRetry    = 30 * time.Second
)

type physicalObservation struct {
	boardID    string
	repo       domain.RepositoryID
	target     string
	generation int64
}

// ObservePhysicalTarget verifies the actual target, including configured and
// publication targets that have no legacy scheduler representation.
func (w *Worker) ObservePhysicalTarget(ctx context.Context) error {
	observer, ok := w.ci.(provider.TargetObserver)
	if !ok {
		return nil
	}
	now := w.now()
	observation, err := w.store.claimPhysicalObservation(ctx, now, now.Add(w.lease))
	if err != nil {
		return noWork(err)
	}
	call, cancel := context.WithTimeout(ctx, w.timeout)
	evidence, readErr := observer.ObserveTarget(call, observation.repo, observation.target)
	cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return noWork(w.store.finishPhysicalObservation(ctx, observation, evidence, readErr, w.now()))
}

func (s *Store) claimPhysicalObservation(ctx context.Context, now, until time.Time) (physicalObservation, error) {
	var observation physicalObservation
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT b.id::text, `+repositoryColumns+`, t.target_environment
			  FROM control_center_configured_targets t JOIN boards b ON b.id = t.board_id
			  `+repositoryJoins+`
			  LEFT JOIN control_center_target_observations o USING (board_id, target_environment)
			 WHERE COALESCE(o.next_observation_at, '-infinity') <= $1
			   AND (o.lease_until IS NULL OR o.lease_until <= $1)
			   AND NOT EXISTS (SELECT 1 FROM orchestration_target_reservations p
			                    WHERE (p.board_id, p.target_environment) = (t.board_id, t.target_environment))
			   AND NOT EXISTS (
			       SELECT 1 FROM orchestration_environments e WHERE e.board_id = b.id AND e.observation_lease_until > $1
			          AND t.target_environment = CASE e.environment WHEN 'DEV' THEN b.dev_environment
			                                        WHEN 'SIT' THEN b.sit_environment ELSE b.uat_environment END)
			 ORDER BY COALESCE(o.next_observation_at, '-infinity'), b.id, t.target_environment
			 LIMIT 1 FOR UPDATE OF b SKIP LOCKED
		`, now).Scan(&observation.boardID, &observation.repo.Provider, &observation.repo.Instance,
			&observation.repo.ProjectID, &observation.target)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO control_center_target_observations AS o (
			    board_id, target_environment, state, source, generation, lease_until
			) VALUES ($1, $2, 'unknown', 'pending', 1, $3)
			ON CONFLICT (board_id, target_environment) DO UPDATE
			    SET generation = o.generation + 1, lease_until = EXCLUDED.lease_until
			RETURNING generation
		`, observation.boardID, observation.target, until).Scan(&observation.generation)
	})
	return observation, err
}

func (s *Store) finishPhysicalObservation(ctx context.Context, obs physicalObservation, evidence *domain.DeploymentEvidence,
	readErr error, now time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockBoard(ctx, tx, obs.boardID); err != nil {
			return err
		}
		var available, production bool
		err := tx.QueryRow(ctx, `
			SELECT t.target_environment IS NOT NULL AND p.target_environment IS NULL, COALESCE(t.production, false)
			  FROM control_center_target_observations o
			  LEFT JOIN control_center_configured_targets t USING (board_id, target_environment)
			  LEFT JOIN orchestration_target_reservations p USING (board_id, target_environment)
			 WHERE o.board_id = $1 AND o.target_environment = $2 AND o.generation = $3 AND o.lease_until > $4
		`, obs.boardID, obs.target, obs.generation, now).Scan(&available, &production)
		if err != nil {
			return err
		}
		if !available {
			_, err := tx.Exec(ctx, `
				UPDATE control_center_target_observations SET lease_until = NULL
				WHERE board_id = $1 AND target_environment = $2 AND generation = $3
			`, obs.boardID, obs.target, obs.generation)
			return err
		}
		result, err := resolvePhysicalObservation(ctx, tx, obs.boardID, obs.target, evidence, readErr, false, production)
		if err != nil {
			return err
		}
		return recordPhysicalObservation(ctx, tx, obs.boardID, obs.target, result, now, "physical")
	})
}

func recordPhysicalObservation(ctx context.Context, tx pgx.Tx, boardID, target string, result observedEnvironment,
	now time.Time, source string) error {
	delay := physicalObservationInterval
	if result.state == domain.EnvironmentUnknown {
		delay = physicalObservationRetry
	}
	_, err := tx.Exec(ctx, `SELECT control_center_record_observation($1, $2, $3, $4, $5, $6, $7)`,
		boardID, target, result.state, result.current, now, source, now.Add(delay))
	return err
}

func resolvePhysicalObservation(ctx context.Context, tx pgx.Tx, boardID, target string, evidence *domain.DeploymentEvidence,
	observeErr error, legacy, production bool) (observedEnvironment, error) {
	result := observedEnvironment{state: domain.EnvironmentUnknown, Message: message.ObservationPending}
	if observeErr != nil {
		return result, nil
	}
	if evidence == nil {
		var previouslyDeployed bool
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM orchestration_dispatches a JOIN orchestration_deployments d USING (operation_id)
			                WHERE a.board_id = $1 AND a.target_environment = $2 AND d.status = 'succeeded')
		`, boardID, target).Scan(&previouslyDeployed)
		if err == nil && !previouslyDeployed {
			return observedEnvironment{state: domain.EnvironmentEmpty}, nil
		}
		return result, err
	}
	if evidence.Environment == "" || evidence.SHA == "" || evidence.ArtifactID == "" || evidence.Pipeline.ID == "" ||
		evidence.DeploymentID == "" || evidence.DeployedAt.IsZero() {
		return result, nil
	}
	var operationID string
	err := tx.QueryRow(ctx, `
		SELECT min(match.operation_id) FROM (
		    SELECT v.operation_id FROM control_center_verified_deployments v
		     WHERE v.board_id = $1 AND v.target_environment = $2 AND v.deployment_id = $3
		       AND v.sha = $4 AND v.artifact_id = $5 AND v.pipeline_id = $6 AND v.deployed_at = $7
		       AND ($8 OR v.environment = $9) AND (NOT $10 OR v.publication)
		     LIMIT 2
		) match HAVING count(*) = 1
	`, boardID, target, evidence.DeploymentID, evidence.SHA, evidence.ArtifactID, evidence.Pipeline.ID,
		dbTime(evidence.DeployedAt), legacy, evidence.Environment, production).Scan(&operationID)
	if errors.Is(err, pgx.ErrNoRows) {
		result.Message = message.DeploymentUnattributed
		return result, nil
	}
	if err != nil {
		return result, err
	}
	return observedEnvironment{state: domain.EnvironmentConfirmed, current: &operationID}, nil
}
