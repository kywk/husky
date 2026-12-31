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

type lineIntent struct {
	repoScope
	key            string
	lineID         string
	stageID        string
	listID         string
	targetID       string
	target         string
	upstream       string
	configRevision int64
	sourceRevision domain.Revision
	generation     int64
	changedAt      time.Time
}

const lineIntentKey = `i.line_id || ':' || i.stage_id || ':' || COALESCE(i.release_list_id::text, '')`

var errUpstreamUnconfirmed = errors.New("upstream physical deployment is unconfirmed")

// feedLegacyIntent promotes a DL1 event to the pre-existing list queue when
// the destination has exactly the same inputs as its legacy list.
func (s *Store) feedLegacyIntent(ctx context.Context, now time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var boardID, listID, lineID, stageID string
		var batchID *string
		var revision domain.Revision
		var first, last, ready time.Time
		err := tx.QueryRow(ctx, `
			SELECT b.id::text, l.id::text, i.line_id, i.stage_id, i.release_list_id::text, l.revision,
			       i.first_changed_at, i.last_changed_at, i.ready_at
			  FROM deployment_line_rebuild_intents i
			  JOIN orchestration_legacy_bindings legacy USING (board_id, line_id, stage_id)
			  JOIN deployment_line_automatic_stages auto USING (board_id, line_id, stage_id)
			  JOIN boards b ON b.id = i.board_id JOIN board_lists l ON l.id = legacy.list_id
			 WHERE i.ready_at <= $1 AND i.release_list_id IS NOT DISTINCT FROM legacy.release_list_id
			 ORDER BY l.priority <> 'hotfix', i.ready_at, i.first_changed_at, l.id LIMIT 1 FOR UPDATE OF b SKIP LOCKED
		`, now).Scan(&boardID, &listID, &lineID, &stageID, &batchID, &revision, &first, &last, &ready)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO rebuild_intents(board_id, list_id, target_revision, first_changed_at, last_changed_at, ready_at)
			VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (list_id) DO NOTHING
		`, boardID, listID, revision, first, last, ready); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM deployment_line_rebuild_intents
			WHERE board_id = $1 AND line_id = $2 AND stage_id = $3 AND release_list_id IS NOT DISTINCT FROM $4::uuid`,
			boardID, lineID, stageID, batchID)
		return err
	})
}

func (s *Store) claimLineWork(ctx context.Context, now, until time.Time) (lineIntent, error) {
	var i lineIntent
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var kind string
		err := tx.QueryRow(ctx, `
			SELECT b.id::text, `+repositoryColumns+`, 'refs/heads/' || b.base_branch, q.kind, q.work_id, q.target_environment
			  FROM orchestration_physical_queue q JOIN boards b ON b.id = q.board_id `+repositoryJoins+`
			 WHERE q.kind IN ('line','run') AND q.queue_position = 1 AND q.eligible AND q.ready_at <= $1 AND q.scheduler_next_at <= $1
			   AND NOT EXISTS (SELECT 1 FROM orchestration_target_reservations p
			                    WHERE p.board_id = b.id AND p.target_environment = q.target_environment)
			 ORDER BY q.priority_rank, q.ready_at, q.first_changed_at, b.id, q.work_id LIMIT 1 FOR UPDATE OF b SKIP LOCKED
		`, now).Scan(append(i.fields(), &kind, &i.key, &i.target)...)
		if err != nil {
			return err
		}
		if kind == "run" {
			return activateQueuedLineRun(ctx, tx, i.boardID, i.key, i.target, now)
		}
		return tx.QueryRow(ctx, `
			UPDATE deployment_line_rebuild_intents pending
			   SET scheduler_generation = nextval('orchestration_intent_claims'), scheduler_next_at = $3
			  FROM orchestration_line_intents i
			 WHERE i.board_id = $1 AND `+lineIntentKey+` = $2 AND i.scheduler_next_at <= $4
			   AND (pending.board_id, pending.line_id, pending.stage_id) = (i.board_id, i.line_id, i.stage_id)
			   AND pending.release_list_id IS NOT DISTINCT FROM i.release_list_id
			RETURNING i.line_id, i.stage_id, COALESCE(i.release_list_id::text, ''),
			          i.target_id, COALESCE(i.upstream_environment, ''), i.config_revision,
			          i.source_revision, i.last_changed_at, pending.scheduler_generation
		`, i.boardID, i.key, until, now).Scan(&i.lineID, &i.stageID, &i.listID, &i.targetID, &i.upstream,
			&i.configRevision, &i.sourceRevision, &i.changedAt, &i.generation)
	})
	return i, err
}

func activateQueuedLineRun(ctx context.Context, tx pgx.Tx, boardID, runID, target string, now time.Time) error {
	var id string
	if err := tx.QueryRow(ctx, `
		UPDATE orchestration_runs SET status = 'merging', queued_at = NULL, next_action_at = $4, reason = ''
		WHERE board_id = $1 AND id = $2 AND target_environment = $3 AND status = 'queued' RETURNING id::text
	`, boardID, runID, target, now).Scan(&id); err != nil {
		return err
	}
	return reservePhysicalTarget(ctx, tx, boardID, target, &id, nil)
}

func (s *Store) deferLineIntent(ctx context.Context, i lineIntent, next time.Time, reason message.Message) error {
	_, err := s.pool.Exec(ctx, `UPDATE deployment_line_rebuild_intents
		SET scheduler_next_at = CASE WHEN source_revision = $4 AND config_revision = $5 AND last_changed_at = $6
		    THEN $3 ELSE '-infinity'::timestamptz END,
		    scheduler_reason = CASE WHEN source_revision = $4 AND config_revision = $5 AND last_changed_at = $6
		    THEN $7 ELSE '' END, scheduler_message = $8 WHERE board_id = $1 AND scheduler_generation = $2`,
		i.boardID, i.generation, next, i.sourceRevision, i.configRevision, i.changedAt, reason.Reason, reason)
	return err
}

func (w *Worker) ScheduleLine(ctx context.Context) error {
	now := w.now()
	if err := noWork(w.store.feedLegacyIntent(ctx, now)); err != nil {
		return err
	}
	i, err := w.store.claimLineWork(ctx, now, now.Add(w.lease))
	if err != nil || i.generation == 0 {
		return noWork(err)
	}
	call, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	sha, found, readErr := w.repository.LookupRef(call, i.repo, i.baseRef)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now = w.now()
	if readErr != nil || !found || sha == "" {
		return w.store.deferLineIntent(ctx, i, now.Add(w.retry), message.BaseLookupPending)
	}
	var upstream *domain.DeploymentEvidence
	if i.upstream != "" {
		upstream, err = observeLineUpstream(call, w.ci, i.repo, i.upstream)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return w.store.deferLineIntent(ctx, i, w.now().Add(w.retry), message.UpstreamLookupPending)
		}
	}
	err = w.store.createLineRun(ctx, i, sha, upstream, w.now())
	if errors.Is(err, errUpstreamUnconfirmed) {
		return w.store.deferLineIntent(ctx, i, w.now().Add(w.retry), message.UpstreamLookupPending)
	}
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrTargetBusy) {
		return w.store.deferLineIntent(ctx, i, w.now(), message.Message{})
	}
	return err
}

func observeLineUpstream(ctx context.Context, ci provider.CI, repo domain.RepositoryID, target string) (*domain.DeploymentEvidence, error) {
	if observer, ok := ci.(provider.TargetObserver); ok {
		return observer.ObserveTarget(ctx, repo, target)
	}
	return ci.ObserveEnvironment(ctx, repo, domain.Environment(target))
}

func (s *Store) createLineRun(ctx context.Context, i lineIntent, baseSHA string, upstream *domain.DeploymentEvidence, now time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockBoard(ctx, tx, i.boardID); err != nil {
			return err
		}
		var releaseKey string
		snapshot := domain.RunSnapshot{BaseSHA: baseSHA}
		var releaseTarget bool
		err := tx.QueryRow(ctx, `
			SELECT COALESCE(l.release_key, ''), COALESCE(l.revision, i.source_revision), i.release_target
			  FROM orchestration_line_intents i JOIN boards b ON b.id = i.board_id
			  JOIN orchestration_physical_queue q ON q.board_id = i.board_id AND q.kind = 'line'
			       AND q.work_id = `+lineIntentKey+` AND q.queue_position = 1 AND q.eligible
			  LEFT JOIN board_lists l ON l.id = i.release_list_id AND l.board_id = i.board_id
			 WHERE i.board_id = $1 AND i.scheduler_generation = $2 AND i.last_changed_at = $3
			   AND i.config_revision = $4 AND i.source_revision = $5 AND 'refs/heads/' || b.base_branch = $6
			   AND i.target_environment = $7 AND i.scheduler_next_at > $8 AND l.archived_at IS NULL
		`, i.boardID, i.generation, i.changedAt, i.configRevision, i.sourceRevision, i.baseRef, i.target, now).
			Scan(&releaseKey, &snapshot.ListRevision, &releaseTarget)
		if err != nil {
			return err
		}
		snapshot.Upstream, err = verifiedLineUpstream(ctx, tx, i.boardID, i.upstream, upstream)
		if err != nil {
			return err
		}
		snapshot.Cards, err = lineCards(ctx, tx, i)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
			return err
		}
		status, reason := domain.RunMerging, message.Message{}
		next := &now
		if releaseTarget {
			status, reason, next = domain.RunBlocked, message.ReleaseApprovalNeeded, nil
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO orchestration_runs(id, board_id, list_id, release_key, environment, target_environment, created_at,
			    snapshot, base_ref, preview_ref, status, reason, next_action_at, line_id, stage_id, target_id,
			    config_revision, source_revision, reason_message)
			VALUES ($1,$2,NULLIF($3,'')::uuid,$4,$5,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
		`, id, i.boardID, i.listID, releaseKey, i.target, now, snapshot, i.baseRef, linePreviewRef(id),
			status, reason.Reason, next, i.lineID, i.stageID, i.targetID, i.configRevision, i.sourceRevision, reason)
		if err != nil {
			return err
		}
		if err := createSteps(ctx, tx, id, snapshot); err != nil {
			return err
		}
		if status == domain.RunMerging {
			if err := reservePhysicalTarget(ctx, tx, i.boardID, i.target, &id, nil); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM rebuild_intents pending USING deployment_line_legacy_destinations d
			WHERE pending.board_id = $1 AND pending.list_id = d.list_id AND d.board_id = $1 AND d.line_id = $2
			  AND d.stage_id = $3 AND d.release_list_id IS NOT DISTINCT FROM NULLIF($4, '')::uuid`,
			i.boardID, i.lineID, i.stageID, i.listID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM deployment_line_rebuild_intents WHERE board_id = $1 AND scheduler_generation = $2`,
			i.boardID, i.generation)
		return err
	})
}

func verifiedLineUpstream(ctx context.Context, tx pgx.Tx, boardID, target string, evidence *domain.DeploymentEvidence) (*domain.UpstreamSnapshot, error) {
	if target == "" || evidence == nil {
		snapshot, err := currentLineUpstream(ctx, tx, boardID, target)
		if err == nil && snapshot != nil {
			return nil, errUpstreamUnconfirmed
		}
		return nil, err
	}
	var snapshot domain.UpstreamSnapshot
	err := tx.QueryRow(ctx, `
		SELECT version->>'runId', deployment_id, version->>'sha'
		  FROM orchestration_physical_versions WHERE board_id = $1 AND target_environment = $2 AND deployment_id = $3
		   AND version->>'sha' = $4 AND version->>'artifactId' = $5 AND version->'pipeline'->>'id' = $6
		   AND (version->>'deployedAt')::timestamptz = $7
	`, boardID, target, evidence.DeploymentID, evidence.SHA, evidence.ArtifactID, evidence.Pipeline.ID,
		dbTime(evidence.DeployedAt)).Scan(&snapshot.RunID, &snapshot.DeploymentID, &snapshot.SHA)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errUpstreamUnconfirmed
	}
	return &snapshot, err
}

func lineCards(ctx context.Context, tx pgx.Tx, i lineIntent) ([]domain.CardSnapshot, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.id::text, c.branch_ref, COALESCE(c.ticket_key, ''), c.sha, c.branch_present
		  FROM deployment_line_assignments a JOIN cards c ON (c.board_id, c.id) = (a.board_id, a.card_id)
		 WHERE a.board_id = $1 AND a.line_id = $2 AND a.stage_id = $3 AND c.archived_at IS NULL
		   AND a.release_list_id IS NOT DISTINCT FROM NULLIF($4, '')::uuid ORDER BY a.position, a.id
	`, i.boardID, i.lineID, i.stageID, i.listID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.CardSnapshot, error) {
		var card domain.CardSnapshot
		err := row.Scan(&card.CardID, &card.BranchRef, &card.TicketKey, &card.SHA, &card.BranchPresent)
		return card, err
	})
}

func currentLineUpstream(ctx context.Context, tx pgx.Tx, boardID, target string) (*domain.UpstreamSnapshot, error) {
	if target == "" {
		return nil, nil
	}
	var upstream domain.UpstreamSnapshot
	err := tx.QueryRow(ctx, `SELECT version->>'runId', deployment_id, version->>'sha'
		FROM orchestration_physical_versions WHERE board_id = $1 AND target_environment = $2`, boardID, target).
		Scan(&upstream.RunID, &upstream.DeploymentID, &upstream.SHA)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &upstream, err
}

func linePreviewRef(id string) string { return "refs/heads/preview/lines/" + id }
