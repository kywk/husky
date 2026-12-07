package lines

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"husky/internal/domain"
	"husky/internal/store"
)

var (
	snapshotRead  = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	errStageInUse = errors.New("stage has active assignments or release batches")
)

type revisionConflict struct{ current domain.Revision }

func (revisionConflict) Error() string { return "deployment lines revision conflict" }

type lineStore struct{ pool *pgxpool.Pool }

func (s lineStore) get(ctx context.Context, board store.Board) (View, error) {
	var view View
	err := pgx.BeginTxFunc(ctx, s.pool, snapshotRead, func(tx pgx.Tx) error {
		var err error
		view, err = readView(ctx, tx, board)
		return err
	})
	return view, err
}

func readView(ctx context.Context, tx pgx.Tx, board store.Board) (View, error) {
	view := View{BoardID: board.ID}
	err := tx.QueryRow(ctx, `SELECT b.lines_revision, b.lines_config_revision, l.id::text, c.topology
		FROM boards b JOIN deployment_line_configs c ON (c.board_id, c.revision) = (b.id, b.lines_config_revision)
		JOIN board_lists l ON l.board_id = b.id AND l.kind = 'local'
		WHERE b.id = $1 AND b.workspace_id = $2`, board.ID, board.WorkspaceID).
		Scan(&view.Revision, &view.ConfigRevision, &view.LocalListID, &view.Topology)
	if err != nil {
		return View{}, notFound(err)
	}
	rows, err := tx.Query(ctx, `SELECT l.id::text, l.release_key, l.position, batch.line_id, batch.stage_id, batch.release_stage_id,
		COALESCE(NULLIF(l.priority, 'normal'), '')
		FROM board_lists l JOIN deployment_line_release_batches batch ON (l.board_id, l.id) = (batch.board_id, batch.list_id)
		WHERE l.board_id = $1 AND l.archived_at IS NULL ORDER BY l.position, l.id`, board.ID)
	if err != nil {
		return View{}, err
	}
	view.ReleaseBatches, err = pgx.AppendRows(make([]ReleaseBatch, 0), rows, func(row pgx.CollectableRow) (ReleaseBatch, error) {
		var batch ReleaseBatch
		err := row.Scan(&batch.ID, &batch.ReleaseKey, &batch.Position, &batch.LineID, &batch.StageID, &batch.ReleaseStageID, &batch.Priority)
		return batch, err
	})
	if err != nil {
		return View{}, err
	}
	rows, err = tx.Query(ctx, `SELECT id::text, card_id::text, line_id, stage_id, COALESCE(release_list_id::text, ''),
		position, COALESCE(legacy_list_id::text, '') FROM deployment_line_assignments
		WHERE board_id = $1 ORDER BY line_id, stage_id, release_list_id, position, id`, board.ID)
	if err != nil {
		return View{}, err
	}
	view.Assignments, err = pgx.AppendRows(make([]Assignment, 0), rows, func(row pgx.CollectableRow) (Assignment, error) {
		var a Assignment
		err := row.Scan(&a.ID, &a.CardID, &a.LineID, &a.StageID, &a.ReleaseListID, &a.Position, &a.legacyListID)
		return a, err
	})
	return view, err
}

func lockRevision(ctx context.Context, tx pgx.Tx, board store.Board, expected domain.Revision) error {
	var current domain.Revision
	err := tx.QueryRow(ctx, `SELECT lines_revision FROM boards WHERE id = $1 AND workspace_id = $2 FOR UPDATE`,
		board.ID, board.WorkspaceID).Scan(&current)
	if err != nil {
		return notFound(err)
	}
	if current != expected {
		return revisionConflict{current}
	}
	return nil
}

func (s lineStore) replaceConfig(ctx context.Context, board store.Board, req configRequest) (View, error) {
	var view View
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		view, err = UpdateConfigTx(ctx, tx, board, req.ExpectedRevision, req.Topology)
		return err
	})
	return view, err
}

// CheckConfigRevisionTx locks the board and checks the expected deployment-line revision before a composed write.
func CheckConfigRevisionTx(ctx context.Context, tx pgx.Tx, board store.Board, expected domain.Revision) error {
	return lockRevision(ctx, tx, board, expected)
}

// UpdateConfigTx validates and replaces the board topology in the caller's transaction.
func UpdateConfigTx(ctx context.Context, tx pgx.Tx, board store.Board, expected domain.Revision, topology Topology) (View, error) {
	if err := lockRevision(ctx, tx, board, expected); err != nil {
		return View{}, err
	}
	if err := validateTopology(topology); err != nil {
		return View{}, err
	}
	view, err := readView(ctx, tx, board)
	if err != nil {
		return View{}, err
	}
	topology.Targets = inheritTargetCI(topology.Targets, view.Targets)
	var production string
	if err := tx.QueryRow(ctx, `SELECT production_environment FROM boards WHERE id = $1`, board.ID).Scan(&production); err != nil {
		return View{}, err
	}
	if err := validateTargetCI(topology, production); err != nil {
		return View{}, err
	}
	if err := store.ValidateBoardSuccessBranches(ctx, tx, board.ID, topology.SuccessBranches()); err != nil {
		return View{}, err
	}
	if reflect.DeepEqual(view.Topology, topology) {
		return view, nil
	}
	nextStages, previousStages := topology.stages(), view.Topology.stages()
	if err := validateStageUsage(view, previousStages, nextStages); err != nil {
		return View{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO deployment_line_configs (board_id, revision, topology) VALUES ($1, $2, $3)`,
		board.ID, view.ConfigRevision+1, topology); err != nil {
		return View{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE boards SET lines_revision = lines_revision + 1,
		lines_config_revision = lines_config_revision + 1 WHERE id = $1`, board.ID); err != nil {
		return View{}, err
	}
	if err := restoreLegacyPlacements(ctx, tx, board.ID, previousStages, nextStages); err != nil {
		return View{}, err
	}
	if err := queueChangedStages(ctx, tx, view, topology); err != nil {
		return View{}, err
	}
	return readView(ctx, tx, board)
}

func validateStageUsage(view View, previous, next map[Destination]Stage) error {
	for _, assignment := range view.Assignments {
		key := assignment.Destination.stage()
		if next[key].Kind != previous[key].Kind {
			return errStageInUse
		}
	}
	for _, batch := range view.ReleaseBatches {
		verification := Destination{LineID: batch.LineID, StageID: batch.StageID}
		publication := Destination{LineID: batch.LineID, StageID: batch.ReleaseStageID}
		legacy := verification.isReleaseBatch() && publication.StageID == "release"
		// Older configurations may already lack a default stage referenced by a legacy batch.
		if (next[verification].Kind != deploy && (!legacy || previous[verification].Kind == deploy)) ||
			(next[publication].Kind != release && (!legacy || previous[publication].Kind == release)) {
			return errStageInUse
		}
	}
	return nil
}

func inheritTargetCI(next, previous []Target) []Target {
	configured := make(map[string]*domain.TargetCI, len(previous))
	for _, target := range previous {
		configured[target.ID] = target.CI
	}
	targets := make([]Target, len(next))
	copy(targets, next)
	for i, target := range targets {
		if target.CI == nil {
			targets[i].CI = configured[target.ID]
		}
	}
	return targets
}

func restoreLegacyPlacements(ctx context.Context, tx pgx.Tx, boardID string, previous, next map[Destination]Stage) error {
	var stages []string
	for _, stageID := range []string{"dev", "sit", "uat"} {
		d := Destination{LineID: "default", StageID: stageID}
		if previous[d].Kind == "" && next[d].Kind == deploy {
			stages = append(stages, stageID)
		}
	}
	if len(stages) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT sync_deployment_line_cards($1, ARRAY(
		SELECT c.id FROM cards c JOIN deployment_line_legacy_destinations d ON (d.board_id, d.list_id) = (c.board_id, c.list_id)
		WHERE c.board_id = $1 AND c.archived_at IS NULL AND d.stage_id = ANY($2::text[])
		ORDER BY c.list_id, c.position, c.id), ARRAY[]::uuid[], statement_timestamp())`, boardID, stages)
	return err
}

func queueChangedStages(ctx context.Context, tx pgx.Tx, view View, next Topology) error {
	previousStages, nextStages := view.Topology.stages(), next.stages()
	previousTargets, nextTargets := view.Topology.environments(), next.environments()
	previousManual := make(map[string]bool, len(view.Targets))
	nextManual := make(map[string]bool, len(next.Targets))
	for _, target := range view.Targets {
		previousManual[target.ID] = target.CI != nil && target.CI.TriggerMode == domain.TriggerManual
	}
	for _, target := range next.Targets {
		nextManual[target.ID] = target.CI != nil && target.CI.TriggerMode == domain.TriggerManual
	}
	changed := make(map[Destination]bool)
	for _, a := range view.Assignments {
		key := a.Destination.stage()
		before, after := previousStages[key], nextStages[key]
		if after.Kind == deploy && !nextManual[after.TargetID] && (previousManual[before.TargetID] ||
			before.TargetID != after.TargetID || before.UpstreamTargetID != after.UpstreamTargetID ||
			previousTargets[before.TargetID] != nextTargets[after.TargetID] ||
			previousTargets[before.UpstreamTargetID] != nextTargets[after.UpstreamTargetID]) {
			changed[a.Destination] = true
		}
	}
	return queueDestinations(ctx, tx, view.BoardID, changed, time.Now().UTC())
}

func queueDestinations(ctx context.Context, tx pgx.Tx, boardID string, destinations map[Destination]bool, at time.Time) error {
	for d := range destinations {
		if _, err := tx.Exec(ctx, `SELECT queue_deployment_line_rebuild($1, $2, $3, NULLIF($4, '')::uuid, $5)`,
			boardID, d.LineID, d.StageID, d.ReleaseListID, at); err != nil {
			return err
		}
	}
	return nil
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}
