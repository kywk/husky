package orchestration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/domain"
)

type intent struct {
	repoScope
	listID     string
	generation int64
	changedAt  time.Time
	revision   domain.Revision
}

func (s *Store) claimIntent(ctx context.Context, now, leaseUntil time.Time) (intent, error) {
	var i intent
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT b.id::text, `+repositoryColumns+`, 'refs/heads/' || b.base_branch,
			       i.list_id::text, i.last_changed_at, i.target_revision
			  FROM orchestration_queue i
			  JOIN orchestration_targets t USING (board_id, environment)
			  JOIN orchestration_physical_queue p ON p.board_id = i.board_id AND p.kind = 'legacy' AND p.list_id = i.list_id
			  JOIN boards b ON b.id = i.board_id `+repositoryJoins+`
			 WHERE p.queue_position = 1 AND p.eligible AND i.ready_at <= $1 AND i.scheduler_next_at <= $1
			   AND t.active_run_id IS NULL AND t.state IN ('empty', 'confirmed')
			   AND t.observation_at IS NULL AND t.upstream_wait = ''
			   AND NOT EXISTS (SELECT 1 FROM orchestration_target_reservations p
			                    WHERE p.board_id = b.id AND p.target_environment = t.target_environment)
			 ORDER BY i.priority_rank, i.ready_at, i.first_changed_at, i.list_id
			 LIMIT 1 FOR UPDATE OF b SKIP LOCKED
		`, now).Scan(append(i.fields(), &i.listID, &i.changedAt, &i.revision)...)
		if err != nil {
			return err
		}
		// Another transaction could commit while this statement skips unrelated board locks.
		return tx.QueryRow(ctx, `
			UPDATE rebuild_intents
			   SET scheduler_generation = nextval('orchestration_intent_claims'), scheduler_next_at = $2
			 WHERE list_id = $1 AND scheduler_next_at <= $3
			   AND last_changed_at = $4 AND target_revision = $5
			 RETURNING scheduler_generation
		`, i.listID, leaseUntil, now, i.changedAt, i.revision).Scan(&i.generation)
	})
	return i, err
}

func (s *Store) deferIntent(ctx context.Context, i intent, next time.Time, reason string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockBoard(ctx, tx, i.boardID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE rebuild_intents SET scheduler_next_at = $3, scheduler_reason = CASE
			    WHEN last_changed_at = $4 AND target_revision = $5 THEN $6 ELSE '' END
			 WHERE list_id = $1 AND scheduler_generation = $2
		`, i.listID, i.generation, next, i.changedAt, i.revision, reason)
		return err
	})
}

// upstreamJSON returns SQL NULL for a confirmed never-deployed upstream.
const upstreamJSON = `CASE WHEN v.operation_id IS NOT NULL THEN
	jsonb_build_object('runId', v.version->>'runId', 'deploymentId', v.deployment_id, 'sha', v.version->>'sha')
	END`

func (s *Store) createRun(ctx context.Context, i intent, baseSHA string, now time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockBoard(ctx, tx, i.boardID); err != nil {
			return err
		}
		var env domain.Environment
		var releaseKey, target string
		snapshot := domain.RunSnapshot{BaseSHA: baseSHA, Cards: []domain.CardSnapshot{}}
		err := tx.QueryRow(ctx, `
			SELECT i.environment, i.release_key, t.target_environment, l.revision, `+upstreamJSON+`
			  FROM orchestration_queue i
			  JOIN boards b ON b.id = i.board_id
			  JOIN board_lists l ON l.id = i.list_id
			  JOIN orchestration_targets t ON t.board_id = i.board_id AND t.environment = i.environment
			  JOIN orchestration_physical_queue p ON p.board_id = i.board_id AND p.kind = 'legacy' AND p.list_id = i.list_id
			  LEFT JOIN orchestration_versions v ON v.operation_id = t.upstream_operation_id
			 WHERE t.board_id = $1 AND i.list_id = $2 AND i.scheduler_generation = $3
			   AND i.last_changed_at = $4 AND i.target_revision = $5 AND l.revision = i.target_revision
			   AND i.ready_at <= $6 AND i.scheduler_next_at > $6 AND p.queue_position = 1 AND p.eligible
			   AND 'refs/heads/' || b.base_branch = $7
			   AND t.active_run_id IS NULL AND t.state IN ('empty', 'confirmed')
			   AND t.observation_at IS NULL AND t.upstream_wait = ''
			   AND NOT EXISTS (SELECT 1 FROM orchestration_target_reservations p
			                    WHERE p.board_id = b.id AND p.target_environment = t.target_environment)
		`, i.boardID, i.listID, i.generation, i.changedAt, i.revision, now, i.baseRef).
			Scan(&env, &releaseKey, &target, &snapshot.ListRevision, &snapshot.Upstream)
		if err != nil {
			return err
		}
		cards, err := listCards(ctx, tx, i.boardID, i.listID)
		if err != nil {
			return err
		}
		snapshot.Cards = cards
		var runID string
		if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&runID); err != nil {
			return err
		}
		previewRef := "refs/heads/preview/" + targetPath(env, releaseKey) + "/" + runID
		if _, err := tx.Exec(ctx, `
			INSERT INTO orchestration_runs(id, board_id, list_id, release_key, environment,
			                               created_at, snapshot, base_ref, preview_ref, status, next_action_at, target_environment)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'merging',$6,$10)
		`, runID, i.boardID, i.listID, releaseKey, env, now, snapshot, i.baseRef, previewRef, target); err != nil {
			return err
		}
		if err := reservePhysicalTarget(ctx, tx, i.boardID, target, &runID, nil); err != nil {
			return err
		}
		if err := createSteps(ctx, tx, runID, snapshot); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE orchestration_environments SET active_run_id = $3 WHERE board_id = $1 AND environment = $2
		`, i.boardID, env, runID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM rebuild_intents WHERE list_id = $1`, i.listID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM deployment_line_rebuild_intents pending
			USING orchestration_legacy_bindings legacy WHERE legacy.list_id = $1 AND pending.board_id = legacy.board_id
			AND pending.line_id = legacy.line_id AND pending.stage_id = legacy.stage_id
			AND pending.release_list_id IS NOT DISTINCT FROM legacy.release_list_id`, i.listID)
		return err
	})
}

func listCards(ctx context.Context, tx pgx.Tx, boardID, listID string) ([]domain.CardSnapshot, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, branch_ref, COALESCE(ticket_key,''), sha, branch_present
		  FROM cards WHERE board_id = $1 AND list_id = $2 AND archived_at IS NULL
		 ORDER BY position, id
	`, boardID, listID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cards := []domain.CardSnapshot{}
	for rows.Next() {
		var card domain.CardSnapshot
		if err := rows.Scan(&card.CardID, &card.BranchRef, &card.TicketKey, &card.SHA, &card.BranchPresent); err != nil {
			return nil, err
		}
		cards = append(cards, card)
	}
	return cards, rows.Err()
}

func initialSteps(snapshot domain.RunSnapshot) []domain.MergeStep {
	steps := make([]domain.MergeStep, 0, len(snapshot.Cards)+1)
	if snapshot.Upstream != nil {
		steps = append(steps, domain.MergeStep{Kind: domain.StepUpstream, InputSHA: snapshot.Upstream.SHA, Status: domain.StepPending})
	}
	for _, card := range snapshot.Cards {
		steps = append(steps, domain.MergeStep{Kind: domain.StepCard, CardID: card.CardID, InputSHA: card.SHA, Status: domain.StepPending})
	}
	return steps
}

func createSteps(ctx context.Context, tx pgx.Tx, runID string, snapshot domain.RunSnapshot) error {
	steps := initialSteps(snapshot)
	if len(steps) == 0 {
		return nil
	}
	id, err := uuid(runID)
	if err != nil {
		return err
	}
	rows := make([][]any, len(steps))
	for ordinal, step := range steps {
		var cardID pgtype.UUID
		if step.Kind == domain.StepCard {
			cardID, err = uuid(step.CardID)
			if err != nil {
				return err
			}
		}
		rows[ordinal] = []any{id, ordinal, step.Kind, cardID, step.InputSHA}
	}
	_, err = tx.CopyFrom(ctx, pgx.Identifier{"orchestration_merge_steps"},
		[]string{"run_id", "ordinal", "kind", "card_id", "input_sha"}, pgx.CopyFromRows(rows))
	return err
}

func targetPath(env domain.Environment, releaseKey string) string {
	if env == domain.EnvUAT {
		return "release/" + releaseKey
	}
	return strings.ToLower(string(env))
}

func (w *Worker) Schedule(ctx context.Context) error {
	now := w.now()
	i, err := w.store.claimIntent(ctx, now, now.Add(w.lease))
	if err != nil {
		return noWork(err)
	}

	call, cancel := context.WithTimeout(ctx, w.timeout)
	sha, found, readErr := w.repository.LookupRef(call, i.repo, i.baseRef)
	cancel()
	if readErr != nil || !found || sha == "" {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return w.store.deferIntent(ctx, i, w.now().Add(w.retry), "等待讀取基底分支")
	}
	err = w.store.createRun(ctx, i, sha, w.now())
	if errors.Is(err, pgx.ErrNoRows) {
		return w.store.deferIntent(ctx, i, w.now(), "")
	}
	if err != nil {
		return fmt.Errorf("create run for list %s: %w", i.listID, err)
	}
	return nil
}
