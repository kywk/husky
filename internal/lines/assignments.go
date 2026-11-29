package lines

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/board"
	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/store"
)

type assignmentPlan struct {
	request assignmentRequest
	source  *Assignment
	orders  map[Destination][]Assignment
	scopes  []provider.CardMoveScope
	legacy  *legacyMove
}

type legacyMove struct {
	scope        provider.CardMoveScope
	beforeCardID string
}

func (r *assignmentRequest) validate() error {
	if r.ExpectedRevision <= 0 || r.Destinations == nil {
		return invalid("expectedRevision must be positive and destinations must be an array")
	}
	switch r.Operation {
	case "add":
		if r.AssignmentID != "" || len(r.Destinations) == 0 {
			return invalid("add requires destinations and omits assignmentId")
		}
	case "move":
		if r.AssignmentID == "" || len(r.Destinations) > 1 {
			return invalid("move requires assignmentId and zero or one destination")
		}
	default:
		return invalid("operation must be add or move")
	}
	if r.CardID == "" || !normalizeUUID(&r.CardID) || !normalizeUUID(&r.AssignmentID) {
		return invalid("cardId and assignmentId must be UUIDs")
	}
	seen := make(map[Destination]bool)
	for i := range r.Destinations {
		d := &r.Destinations[i]
		if !normalizeUUID(&d.ReleaseListID) || !normalizeUUID(&d.BeforeAssignmentID) {
			return invalid("releaseListId and beforeAssignmentId must be UUIDs")
		}
		if seen[d.Destination] {
			return invalid("destinations must be distinct")
		}
		seen[d.Destination] = true
	}
	return nil
}

func normalizeUUID(value *string) bool {
	if *value == "" {
		return true
	}
	var id pgtype.UUID
	if err := id.Scan(*value); err != nil {
		return false
	}
	*value = id.String()
	return true
}

func (s lineStore) planAssignmentChange(ctx context.Context, b store.Board, req assignmentRequest) (assignmentPlan, error) {
	var plan assignmentPlan
	err := pgx.BeginTxFunc(ctx, s.pool, snapshotRead, func(tx pgx.Tx) error {
		view, err := readView(ctx, tx, b)
		if err != nil {
			return err
		}
		if view.Revision != req.ExpectedRevision {
			return revisionConflict{view.Revision}
		}
		var sourceListID string
		err = tx.QueryRow(ctx, `SELECT c.list_id::text FROM cards c JOIN board_lists l
			ON (l.board_id, l.id) = (c.board_id, c.list_id)
			WHERE c.board_id = $1 AND c.id = $2 AND c.archived_at IS NULL AND l.archived_at IS NULL`, b.ID, req.CardID).
			Scan(&sourceListID)
		if err != nil {
			return notFound(err)
		}
		legacyLists, legacyTopology, err := legacyLayout(ctx, tx, b.ID)
		if err != nil {
			return err
		}
		plan, err = planAssignments(req, view)
		if err != nil {
			return err
		}
		plan.setScopes(b, view.LocalListID, sourceListID, legacyLists)
		plan.setLegacyMove(b, view, sourceListID, legacyLists, legacyTopology)
		return nil
	})
	return plan, err
}

func legacyLayout(ctx context.Context, tx pgx.Tx, boardID string) (map[Destination]string, Topology, error) {
	var topology Topology
	err := tx.QueryRow(ctx, `SELECT default_deployment_line_topology(dev_environment, sit_environment,
		uat_environment, production_environment) FROM boards WHERE id = $1`, boardID).Scan(&topology)
	if err != nil {
		return nil, Topology{}, err
	}
	rows, err := tx.Query(ctx, `SELECT line_id, stage_id, COALESCE(release_list_id::text, ''), list_id::text
		FROM deployment_line_legacy_destinations WHERE board_id = $1`, boardID)
	if err != nil {
		return nil, Topology{}, err
	}
	defer rows.Close()
	lists := make(map[Destination]string)
	for rows.Next() {
		var d Destination
		var listID string
		if err := rows.Scan(&d.LineID, &d.StageID, &d.ReleaseListID, &listID); err != nil {
			return nil, Topology{}, err
		}
		lists[d] = listID
	}
	return lists, topology, rows.Err()
}

func planAssignments(req assignmentRequest, view View) (assignmentPlan, error) {
	plan := assignmentPlan{request: req, orders: make(map[Destination][]Assignment)}
	byID := make(map[string]Assignment, len(view.Assignments))
	orders := make(map[Destination][]Assignment)
	for _, a := range view.Assignments {
		byID[a.ID] = a
		orders[a.Destination] = append(orders[a.Destination], a)
	}
	if req.Operation == "move" {
		source, ok := byID[req.AssignmentID]
		if !ok || source.CardID != req.CardID {
			return assignmentPlan{}, store.ErrNotFound
		}
		plan.source = &source
		plan.orders[source.Destination] = slices.DeleteFunc(slices.Clone(orders[source.Destination]), func(a Assignment) bool {
			return a.ID == source.ID
		})
	}
	stages := view.Topology.stages()
	for _, input := range req.Destinations {
		d := input.Destination
		if err := validateDestination(d, stages, view.ReleaseBatches); err != nil {
			return assignmentPlan{}, err
		}
		if input.BeforeAssignmentID != "" {
			before, found := byID[input.BeforeAssignmentID]
			if !found {
				return assignmentPlan{}, store.ErrNotFound
			}
			if before.Destination != d || before.CardID == req.CardID {
				return assignmentPlan{}, invalid("beforeAssignmentId must identify another card in the destination")
			}
		}
		order, affected := plan.orders[d]
		if !affected {
			order = slices.Clone(orders[d])
		}
		if slices.ContainsFunc(order, func(a Assignment) bool { return a.CardID == req.CardID }) {
			continue
		}
		placement := Assignment{CardID: req.CardID, Destination: d}
		if plan.source != nil {
			placement.ID = plan.source.ID
		}
		position := len(order)
		if input.BeforeAssignmentID != "" {
			position = slices.IndexFunc(order, func(a Assignment) bool { return a.ID == input.BeforeAssignmentID })
		}
		plan.orders[d] = slices.Insert(order, position, placement)
	}
	for d, order := range plan.orders {
		if slices.EqualFunc(order, orders[d], func(a, b Assignment) bool { return a.ID == b.ID }) {
			delete(plan.orders, d)
		}
	}
	return plan, nil
}

func validateDestination(d Destination, stages map[Destination]Stage, batches []ReleaseBatch) error {
	stage := stages[d.stage()]
	if stage.Kind != deploy && stage.Kind != tracking {
		return invalid("%s/%s must identify an assignable stage", d.LineID, d.StageID)
	}
	if d.ReleaseListID == "" {
		if d.isReleaseBatch() {
			return invalid("releaseListId is required for default/uat")
		}
		return nil
	}
	for _, batch := range batches {
		if batch.ID == d.ReleaseListID {
			if batch.LineID != d.LineID || batch.StageID != d.StageID || stage.Kind != deploy {
				return invalid("releaseListId must belong to the destination line and deployment stage")
			}
			return nil
		}
	}
	return store.ErrNotFound
}

func (p *assignmentPlan) setScopes(b store.Board, localListID, sourceListID string, legacyLists map[Destination]string) {
	scope := provider.CardMoveScope{WorkspaceID: b.WorkspaceID, BoardID: b.ID, CardID: p.request.CardID, FromListID: sourceListID}
	if p.source != nil {
		scope.FromLineID, scope.FromStageID = p.source.LineID, p.source.StageID
		scope.FromListID = legacyLists[p.source.Destination]
		if p.source.ReleaseListID != "" {
			scope.FromListID = p.source.ReleaseListID
		}
	}
	if len(p.request.Destinations) == 0 {
		scope.ToListID = localListID
		p.scopes = append(p.scopes, scope)
	}
	for _, d := range p.request.Destinations {
		scope.ToLineID, scope.ToStageID = d.LineID, d.StageID
		scope.ToListID = legacyLists[d.Destination]
		if d.ReleaseListID != "" {
			scope.ToListID = d.ReleaseListID
		}
		p.scopes = append(p.scopes, scope)
	}
}

func (p *assignmentPlan) setLegacyMove(b store.Board, view View, sourceListID string, lists map[Destination]string, legacy Topology) {
	if len(p.orders) == 0 {
		return
	}
	sourceIsLegacy := p.source != nil && p.source.legacyListID != ""
	if !sourceIsLegacy && sourceListID != view.LocalListID {
		return
	}
	targets, stages := view.Topology.environments(), view.Topology.stages()
	legacyTargets, legacyStages := legacy.environments(), legacy.stages()
	for _, input := range p.request.Destinations {
		d := input.Destination
		listID, order := lists[d], p.orders[d]
		if listID == "" || !matchesLegacyTarget(stages[d.stage()], targets, legacyStages[d.stage()], legacyTargets) {
			continue
		}
		i := slices.IndexFunc(order, func(a Assignment) bool { return a.CardID == p.request.CardID })
		if i < 0 {
			continue
		}
		order[i].legacyListID = listID
		p.legacy = &legacyMove{scope: physicalMoveScope(b, p.request.CardID, sourceListID, listID)}
		for _, next := range order[i+1:] {
			if next.legacyListID == listID {
				p.legacy.beforeCardID = next.CardID
				break
			}
		}
		return
	}
	if sourceIsLegacy {
		p.legacy = &legacyMove{scope: physicalMoveScope(b, p.request.CardID, sourceListID, view.LocalListID)}
	}
}

func matchesLegacyTarget(stage Stage, targets map[string]string, legacyStage Stage, legacyTargets map[string]string) bool {
	return stage.Kind == deploy && legacyStage.Kind == deploy &&
		targets[stage.TargetID] == legacyTargets[legacyStage.TargetID] &&
		targets[stage.UpstreamTargetID] == legacyTargets[legacyStage.UpstreamTargetID]
}

func physicalMoveScope(b store.Board, cardID, from, to string) provider.CardMoveScope {
	return provider.CardMoveScope{WorkspaceID: b.WorkspaceID, BoardID: b.ID, CardID: cardID, FromListID: from, ToListID: to}
}

func (s lineStore) applyAssignmentChange(ctx context.Context, b store.Board, plan assignmentPlan, actor string) (View, error) {
	var view View
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockRevision(ctx, tx, b, plan.request.ExpectedRevision); err != nil {
			return err
		}
		if len(plan.orders) > 0 {
			if err := plan.apply(ctx, tx, b.ID, actor); err != nil {
				return err
			}
		}
		var err error
		view, err = readView(ctx, tx, b)
		return err
	})
	return view, err
}

func (p assignmentPlan) apply(ctx context.Context, tx pgx.Tx, boardID, actor string) error {
	if err := p.checkReleaseBatches(ctx, tx, boardID); err != nil {
		return err
	}
	if p.legacy != nil {
		if err := board.MovePlacement(ctx, tx, p.legacy.scope, actor, p.legacy.beforeCardID); err != nil {
			return notFound(err)
		}
	}
	if err := replaceCardPlacements(ctx, tx, boardID, p.request.CardID, p.orders); err != nil {
		return err
	}
	var revision domain.Revision
	err := tx.QueryRow(ctx, `UPDATE boards SET lines_revision = GREATEST(lines_revision, $2::bigint + 1)
		WHERE id = $1 RETURNING lines_revision`, boardID, p.request.ExpectedRevision).Scan(&revision)
	if err != nil {
		return err
	}
	at := time.Now().UTC()
	changed := make(map[Destination]bool, len(p.orders))
	for d := range p.orders {
		changed[d] = true
	}
	if err := queueDestinations(ctx, tx, boardID, changed, at); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO deployment_line_assignment_changes
		(board_id, revision, card_id, actor_id, operation, source, destinations, changed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, boardID, revision, p.request.CardID, actor, p.request.Operation,
		p.source, p.request.Destinations, at)
	return err
}

func (p assignmentPlan) checkReleaseBatches(ctx context.Context, tx pgx.Tx, boardID string) error {
	var ids []string
	for d := range p.orders {
		if d.ReleaseListID != "" {
			ids = append(ids, d.ReleaseListID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var publishing bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM release_publish_jobs
		WHERE board_id = $1 AND list_id::text = ANY($2::text[]) AND phase IN ('applying_main','main_applied','deploying','archiving'))`,
		boardID, ids).Scan(&publishing)
	if err != nil {
		return err
	}
	if publishing {
		return store.ErrReleasePublishing
	}
	return nil
}

func replaceCardPlacements(ctx context.Context, tx pgx.Tx, boardID, cardID string, orders map[Destination][]Assignment) error {
	// Remove previous placements first so that moves can retain the same assignment UUID.
	for d := range orders {
		if _, err := tx.Exec(ctx, `DELETE FROM deployment_line_assignments WHERE board_id = $1 AND card_id = $2
			AND line_id = $3 AND stage_id = $4 AND release_list_id IS NOT DISTINCT FROM NULLIF($5, '')::uuid`,
			boardID, cardID, d.LineID, d.StageID, d.ReleaseListID); err != nil {
			return err
		}
	}
	for d, order := range orders {
		ids := make([]string, len(order))
		for i, a := range order {
			ids[i] = a.ID
			if a.CardID != cardID {
				continue
			}
			err := tx.QueryRow(ctx, `INSERT INTO deployment_line_assignments
				(id, board_id, card_id, line_id, stage_id, release_list_id, position, legacy_list_id)
				VALUES (COALESCE(NULLIF($1, '')::uuid, gen_random_uuid()), $2, $3, $4, $5, NULLIF($6, '')::uuid, $7, NULLIF($8, '')::uuid)
				RETURNING id::text`, a.ID, boardID, cardID, d.LineID, d.StageID, d.ReleaseListID, i, a.legacyListID).Scan(&ids[i])
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE deployment_line_assignments a SET position = ordered.ordinality - 1
			FROM unnest($2::text[]) WITH ORDINALITY AS ordered(id, ordinality)
			WHERE a.board_id = $1 AND a.id = ordered.id::uuid AND a.position <> ordered.ordinality - 1`, boardID, ids); err != nil {
			return err
		}
	}
	return nil
}
