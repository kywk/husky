package board

import (
	"context"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/orchestration"
)

type ticketPlacement struct {
	ticketAssignment
	card              orchestration.CardKey
	position          int64
	legacyListID      string
	targetEnvironment string
}

func readTicketProgress(ctx context.Context, tx pgx.Tx, entries []ticketEntry) error {
	cards := make([]orchestration.CardKey, 0, len(entries))
	byCard := make(map[orchestration.CardKey]*ticketEntry, len(entries))
	for i := range entries {
		entry := &entries[i]
		if entry.CardID != "" {
			entry.ListKind = domain.ListLocal
			card := orchestration.CardKey{BoardID: entry.BoardID, CardID: entry.CardID}
			cards = append(cards, card)
			byCard[card] = entry
		}
	}
	if len(cards) == 0 {
		return nil
	}
	placements, err := readTicketPlacements(ctx, tx, cards)
	if err != nil {
		return err
	}
	scopes := make([]orchestration.TicketAssignmentScope, 0, len(placements))
	for _, p := range placements {
		if p.TargetID != "" {
			scopes = append(scopes, orchestration.TicketAssignmentScope{
				ID: p.ID, BoardID: p.card.BoardID, CardID: p.card.CardID, LineID: p.LineID, StageID: p.StageID,
				TargetID: p.TargetID, TargetEnvironment: p.targetEnvironment, ReleaseListID: p.ReleaseListID, LegacyListID: p.legacyListID,
			})
		}
	}
	queries := orchestration.NewQueries(tx)
	progress, err := queries.TicketAssignmentProgress(ctx, scopes)
	if err != nil {
		return err
	}
	// The top-level run is historical and can outlive the current assignment.
	legacyRuns, err := queries.LatestLegacyCardRunKeys(ctx, cards)
	if err != nil {
		return err
	}
	keys := make(map[orchestration.RunKey]struct{})
	for _, key := range legacyRuns {
		keys[key] = struct{}{}
	}
	for _, p := range placements {
		a := progress[p.ID]
		for _, id := range []string{a.LatestRunID, a.LastRunID} {
			if id != "" {
				keys[orchestration.RunKey{BoardID: p.card.BoardID, RunID: id}] = struct{}{}
			}
		}
		if a.Current != nil {
			keys[orchestration.RunKey{BoardID: p.card.BoardID, RunID: a.Current.RunID}] = struct{}{}
		}
	}
	runKeys := make([]orchestration.RunKey, 0, len(keys))
	for key := range keys {
		runKeys = append(runKeys, key)
	}
	runs, err := queries.GetRuns(ctx, runKeys)
	if err != nil {
		return err
	}
	if len(runs) != len(keys) {
		return pgx.ErrNoRows
	}
	for card, key := range legacyRuns {
		byCard[card].setRun(card.CardID, runs[key])
	}
	for _, p := range placements {
		p.attach(progress[p.ID], runs)
		byCard[p.card].addPlacement(p)
	}
	return nil
}

func (entry *ticketEntry) addPlacement(p ticketPlacement) {
	entry.Assignments = append(entry.Assignments, p.ticketAssignment)
	// Only the mirrored assignment projects onto the single-list API.
	if p.legacyListID == "" {
		return
	}
	if p.ReleaseListID != "" {
		entry.ListKind, entry.ReleaseKey = domain.ListRelease, p.ReleaseKey
	} else {
		entry.ListKind = domain.ListKind(p.StageID)
	}
}

func (p *ticketPlacement) attach(progress orchestration.TicketAssignmentProgress, runs map[orchestration.RunKey]domain.Run) {
	p.TargetState = progress.State
	p.Pending = progress.Pending
	if progress.LatestRunID != "" {
		run := runs[orchestration.RunKey{BoardID: p.card.BoardID, RunID: progress.LatestRunID}]
		p.LatestRun = &ticketRunProgress{}
		p.LatestRun.setRun(p.card.CardID, run)
	}
	if progress.LastRunID != "" {
		run := runs[orchestration.RunKey{BoardID: p.card.BoardID, RunID: progress.LastRunID}]
		p.LastConfirmed = candidateProof(p.card.CardID, run, progress.LastProof)
	}
	if progress.Current != nil {
		run := runs[orchestration.RunKey{BoardID: p.card.BoardID, RunID: progress.Current.RunID}]
		p.Current = candidateProof(p.card.CardID, run, evidenceForVersion(run, progress.Current.DeploymentEvidence))
	}
}

func evidenceForVersion(run domain.Run, candidate domain.DeploymentEvidence) *domain.DeploymentEvidence {
	for _, attempt := range run.Deployments {
		proof := attempt.Evidence
		if attempt.Status == domain.DeploymentSucceeded && proof != nil && proof.DeploymentID == candidate.DeploymentID &&
			proof.SHA == candidate.SHA && proof.Environment == candidate.Environment && proof.ArtifactID == candidate.ArtifactID &&
			proof.Pipeline.ID == candidate.Pipeline.ID && proof.DeployedAt.Equal(candidate.DeployedAt) {
			return proof
		}
	}
	return nil
}

func readTicketPlacements(ctx context.Context, tx pgx.Tx, cards []orchestration.CardKey) ([]ticketPlacement, error) {
	rows, err := tx.Query(ctx, `
		SELECT a.id::text, a.board_id::text, a.card_id::text, a.line_id, line.data->>'name',
		       a.stage_id, stage.data->>'name', COALESCE(target.data->>'id', ''),
		       COALESCE(target.data->>'name', ''), COALESCE(target.data->>'environment', ''),
		       COALESCE(a.release_list_id::text, ''), COALESCE(batch.release_key, ''),
		       COALESCE(a.legacy_list_id::text, ''), a.position
		FROM jsonb_to_recordset($1::jsonb) AS c(board_id uuid, card_id uuid)
		JOIN deployment_line_assignments a ON (a.board_id, a.card_id) = (c.board_id, c.card_id)
		JOIN boards b ON b.id = a.board_id
		JOIN deployment_line_configs config
		   ON (config.board_id, config.revision) = (b.id, b.lines_config_revision)
		JOIN LATERAL jsonb_array_elements(config.topology->'lines') WITH ORDINALITY AS line(data, position)
		   ON line.data->>'id' = a.line_id
		JOIN LATERAL jsonb_array_elements(line.data->'stages') WITH ORDINALITY AS stage(data, position)
		   ON stage.data->>'id' = a.stage_id
		LEFT JOIN LATERAL jsonb_array_elements(config.topology->'targets') AS target(data)
		   ON target.data->>'id' = stage.data->>'targetId'
		LEFT JOIN board_lists batch ON (batch.board_id, batch.id) = (a.board_id, a.release_list_id)
		WHERE a.release_list_id IS NULL OR (batch.id IS NOT NULL AND batch.archived_at IS NULL)
		ORDER BY a.board_id, line.position, stage.position, batch.position, a.position, a.id
	`, cards)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ticketPlacement, error) {
		var p ticketPlacement
		err := row.Scan(&p.ID, &p.card.BoardID, &p.card.CardID, &p.LineID, &p.LineName, &p.StageID, &p.StageName, &p.TargetID,
			&p.TargetName, &p.targetEnvironment, &p.ReleaseListID, &p.ReleaseKey, &p.legacyListID, &p.position)
		return p, err
	})
}

func candidateProof(cardID string, run domain.Run, proof *domain.DeploymentEvidence) *ticketCandidateProof {
	if proof == nil || proof.SHA != run.CandidateSHA || proof.SHA == "" || proof.ArtifactID == "" ||
		proof.DeploymentID == "" || proof.Pipeline.ID == "" || proof.DeployedAt.IsZero() {
		return nil
	}
	for _, card := range run.Snapshot.Cards {
		if card.CardID == cardID && card.SHA != "" && card.BranchPresent {
			return &ticketCandidateProof{RunID: run.ID, CardSHA: card.SHA, DeploymentEvidence: *proof}
		}
	}
	return nil
}
