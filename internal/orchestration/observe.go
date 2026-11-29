package orchestration

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/store"
)

type observation struct {
	repoScope
	env        domain.Environment
	target     string
	generation int64
}

func (s *Store) claimObservation(ctx context.Context, now, until time.Time) (observation, error) {
	var obs observation
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT b.id::text, `+repositoryColumns+`, 'refs/heads/' || b.base_branch, t.environment, t.target_environment
			  FROM orchestration_targets t
			  JOIN boards b ON b.id = t.board_id `+repositoryJoins+`
			 WHERE t.active_run_id IS NULL AND t.observation_at <= $1
			   AND (t.observation_lease_until IS NULL OR t.observation_lease_until <= $1)
			   AND NOT EXISTS (SELECT 1 FROM orchestration_target_reservations p
			                    WHERE p.board_id = b.id AND p.target_environment = t.target_environment)
			 ORDER BY t.observation_at, b.id, t.environment
			 LIMIT 1 FOR UPDATE OF b SKIP LOCKED
		`, now).Scan(append(obs.fields(), &obs.env, &obs.target)...)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO orchestration_environments(board_id, environment, observation_generation, observation_lease_until)
			VALUES ($1, $2, 1, $3)
			ON CONFLICT (board_id, environment) DO UPDATE
			    SET observation_generation = orchestration_environments.observation_generation + 1,
			        observation_lease_until = EXCLUDED.observation_lease_until
			  WHERE (orchestration_environments.observation_lease_until IS NULL
			      OR orchestration_environments.observation_lease_until <= $4)
			    AND orchestration_environments.active_run_id IS NULL
			    AND EXISTS (
			        SELECT 1 FROM orchestration_targets t WHERE t.board_id = $1
			          AND t.environment = $2 AND t.target_environment = $5 AND t.observation_at <= $4
			    )
			RETURNING observation_generation
		`, obs.boardID, obs.env, until, now, obs.target).Scan(&obs.generation)
	})
	return obs, err
}

func (w *Worker) Observe(ctx context.Context) error {
	now := w.now()
	obs, err := w.store.claimObservation(ctx, now, now.Add(w.lease))
	if err != nil {
		return noWork(err)
	}
	call, cancel := context.WithTimeout(ctx, w.timeout)
	evidence, observeErr := w.ci.ObserveEnvironment(call, obs.repo, obs.env)
	cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now = w.now()
	return noWork(w.store.finishObservation(ctx, obs, evidence, observeErr, now, now.Add(w.retry)))
}

type observedEnvironment struct {
	state   domain.EnvironmentState
	current *string
	reason  string
}

func resolveObservation(ctx context.Context, tx pgx.Tx, boardID string, env domain.Environment,
	target string, evidence *domain.DeploymentEvidence, observeErr error) (observedEnvironment, error) {
	result := observedEnvironment{state: domain.EnvironmentUnknown, reason: "等待核對環境部署與產物"}
	if observeErr != nil {
		return result, nil
	}
	if evidence == nil {
		var previouslyDeployed bool
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM orchestration_versions
			                WHERE board_id = $1 AND target_environment = $2)
		`, boardID, target).Scan(&previouslyDeployed)
		if err == nil && !previouslyDeployed {
			return observedEnvironment{state: domain.EnvironmentEmpty}, nil
		}
		return result, err
	}
	if evidence.Environment != env || evidence.DeploymentID == "" || evidence.SHA == "" ||
		evidence.ArtifactID == "" || evidence.Pipeline.ID == "" || evidence.DeployedAt.IsZero() {
		return result, nil
	}

	var operationID string
	err := tx.QueryRow(ctx, `
		SELECT v.operation_id FROM orchestration_physical_versions v
		 WHERE v.board_id = $1 AND v.deployment_id = $2
		   AND v.version->>'sha' = $3 AND v.version->>'artifactId' = $4
		   AND v.version->'pipeline'->>'id' = $5 AND (v.version->>'deployedAt')::timestamptz = $6 AND v.target_environment = $7
		 LIMIT 1
	`, boardID, evidence.DeploymentID, evidence.SHA, evidence.ArtifactID, evidence.Pipeline.ID,
		dbTime(evidence.DeployedAt), target).Scan(&operationID)
	if errors.Is(err, pgx.ErrNoRows) {
		result.reason = "實際部署尚未對應至 Husky 組版"
		return result, nil
	}
	if err != nil {
		return result, err
	}
	return observedEnvironment{state: domain.EnvironmentConfirmed, current: &operationID}, nil
}

func (s *Store) finishObservation(ctx context.Context, obs observation, evidence *domain.DeploymentEvidence,
	observeErr error, now, retry time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockBoard(ctx, tx, obs.boardID); err != nil {
			return err
		}
		var previous *string
		err := tx.QueryRow(ctx, `
			SELECT t.current_operation_id
			  FROM orchestration_targets t JOIN orchestration_environments e USING (board_id, environment)
			 WHERE t.board_id = $1 AND t.environment = $2 AND t.active_run_id IS NULL
			   AND e.observation_generation = $3 AND e.observation_lease_until > $4 AND t.target_environment = $5
			   AND NOT EXISTS (SELECT 1 FROM orchestration_target_reservations p
			                    WHERE p.board_id = t.board_id AND p.target_environment = t.target_environment)
		`, obs.boardID, obs.env, obs.generation, now, obs.target).Scan(&previous)
		if err != nil {
			return err
		}
		result, err := resolveObservation(ctx, tx, obs.boardID, obs.env, obs.target, evidence, observeErr)
		if err != nil {
			return err
		}
		var next *time.Time
		if result.state == domain.EnvironmentUnknown {
			next = &retry
			result.current = previous
		}
		_, err = tx.Exec(ctx, `
			UPDATE orchestration_environments SET state = $3, current_operation_id = $4, observation_at = $5,
			       observation_reason = $6, observation_lease_until = NULL, observed_target = $7
			 WHERE board_id = $1 AND environment = $2
		`, obs.boardID, obs.env, result.state, result.current, next, result.reason, obs.target)
		if err != nil {
			return err
		}
		if result.current != nil && (previous == nil || *previous != *result.current) {
			return rebuildDownstream(ctx, tx, obs.boardID, obs.env, now)
		}
		return nil
	})
}

func rebuildDownstream(ctx context.Context, tx pgx.Tx, boardID string, upstream domain.Environment, now time.Time) error {
	var kind domain.ListKind
	switch upstream {
	case domain.EnvUAT:
		kind = domain.ListSIT
	case domain.EnvSIT:
		kind = domain.ListDEV
	default:
		return nil
	}
	var listID string
	err := tx.QueryRow(ctx, `
		SELECT l.id::text FROM board_lists l JOIN orchestration_legacy_bindings binding ON binding.list_id = l.id
		JOIN orchestration_targets t ON t.board_id = l.board_id AND t.environment = upper(l.kind)
		WHERE l.board_id = $1 AND l.kind = $2 AND l.archived_at IS NULL AND t.upstream = $3
	`, boardID, kind, upstream).Scan(&listID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return store.QueueRebuild(ctx, tx, boardID, listID, now)
}
