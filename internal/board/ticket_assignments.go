package board

import (
	"context"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/orchestration"
)

type ticketPlacement struct {
	ticketAssignment
	cardID            string
	legacyListID      string
	targetEnvironment string
}

func readTicketAssignments(ctx context.Context, tx pgx.Tx, boardID, key string, entries []ticketEntry) error {
	byCard := make(map[string]*ticketEntry, len(entries))
	for i := range entries {
		if entries[i].CardID != "" {
			byCard[entries[i].CardID] = &entries[i]
		}
	}
	if len(byCard) == 0 {
		return nil
	}
	placements, err := readTicketPlacements(ctx, tx, boardID, key)
	if err != nil {
		return err
	}
	runtime := ticketRuntime{tx: tx, boardID: boardID, queries: orchestration.NewQueries(tx),
		runs: make(map[string]domain.Run), targets: make(map[string]orchestration.TargetRuntime)}
	for _, placement := range placements {
		if entry := byCard[placement.cardID]; entry != nil {
			if placement.TargetID != "" {
				if err := runtime.attach(ctx, &placement); err != nil {
					return err
				}
			}
			entry.Assignments = append(entry.Assignments, placement.ticketAssignment)
		}
	}
	return nil
}

type ticketRuntime struct {
	tx      pgx.Tx
	boardID string
	queries *orchestration.Queries
	runs    map[string]domain.Run
	targets map[string]orchestration.TargetRuntime
}

func (runtime ticketRuntime) run(ctx context.Context, runID string) (domain.Run, error) {
	if run, found := runtime.runs[runID]; found {
		return run, nil
	}
	run, err := runtime.queries.GetRun(ctx, runtime.boardID, runID)
	if err == nil {
		runtime.runs[runID] = run
	}
	return run, err
}

func (runtime ticketRuntime) target(ctx context.Context, targetID string) (orchestration.TargetRuntime, error) {
	if target, found := runtime.targets[targetID]; found {
		return target, nil
	}
	target, err := runtime.queries.TargetRuntime(ctx, runtime.boardID, targetID)
	if err == nil {
		runtime.targets[targetID] = target
	}
	return target, err
}

func (runtime ticketRuntime) attach(ctx context.Context, p *ticketPlacement) error {
	target, err := runtime.target(ctx, p.TargetID)
	if err != nil {
		return err
	}
	p.TargetState = target.State
	var latestRunID, lastRunID string
	var lastEvidence *domain.DeploymentEvidence
	var currentMatches bool
	var currentRunID string
	if target.Current != nil && (target.State == domain.EnvironmentConfirmed || target.State == domain.EnvironmentDeploying) &&
		target.Current.LineID == p.LineID && target.Current.StageID == p.StageID {
		currentRunID = target.Current.RunID
	}
	err = runtime.tx.QueryRow(ctx, `
		WITH eligible AS (
		    SELECT r.id, r.created_at FROM orchestration_runs r
		    WHERE r.board_id = $1 AND (
		      (r.line_id = $3 AND r.stage_id = $4 AND r.target_id = $5 AND r.target_environment = $6
		        AND r.list_id IS NOT DISTINCT FROM NULLIF($7, '')::uuid)
		      OR (r.line_id IS NULL AND r.list_id = NULLIF($8, '')::uuid AND r.target_environment IN ($6, ''))
		    ) AND EXISTS (SELECT 1 FROM jsonb_to_recordset(r.snapshot->'cards') AS c("cardId" text) WHERE c."cardId" = $2)
		)
		SELECT COALESCE((SELECT id::text FROM eligible ORDER BY created_at DESC, id DESC LIMIT 1), ''),
		       COALESCE(proof.run_id::text, ''), proof.evidence,
		       EXISTS (SELECT 1 FROM eligible WHERE id::text = $9),
		       EXISTS (SELECT 1 FROM deployment_line_rebuild_intents i WHERE i.board_id=$1
		           AND i.line_id=$3 AND i.stage_id=$4 AND i.target_id=$5
		           AND i.release_list_id IS NOT DISTINCT FROM NULLIF($7, '')::uuid)
		FROM (SELECT 1) singleton
		LEFT JOIN LATERAL (
		    SELECT d.run_id, deployment.evidence
		    FROM eligible r JOIN orchestration_dispatches d ON d.run_id=r.id AND d.board_id=$1
		    JOIN orchestration_deployments deployment ON deployment.operation_id=d.operation_id
		    WHERE NOT d.publication AND d.target_environment=$6 AND deployment.status='succeeded' AND deployment.evidence IS NOT NULL
		    ORDER BY (deployment.evidence->>'deployedAt')::timestamptz DESC NULLS LAST,
		             deployment.finished_at DESC NULLS LAST, deployment.operation_id DESC LIMIT 1
		) proof ON true
	`, runtime.boardID, p.cardID, p.LineID, p.StageID, p.TargetID, p.targetEnvironment, p.ReleaseListID, p.legacyListID, currentRunID).
		Scan(&latestRunID, &lastRunID, &lastEvidence, &currentMatches, &p.Pending)
	if err != nil {
		return err
	}
	if latestRunID != "" {
		run, err := runtime.run(ctx, latestRunID)
		if err != nil {
			return err
		}
		p.LatestRun = &ticketRunProgress{}
		p.LatestRun.setRun(p.cardID, run)
	}
	if lastRunID != "" {
		run, err := runtime.run(ctx, lastRunID)
		if err != nil {
			return err
		}
		p.LastConfirmed = candidateProof(p.cardID, run, lastEvidence)
	}
	if currentMatches {
		run, err := runtime.run(ctx, currentRunID)
		if err != nil {
			return err
		}
		p.Current = candidateProof(p.cardID, run, evidenceForVersion(run, target.Current.DeploymentEvidence))
	}
	return nil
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

func readTicketPlacements(ctx context.Context, tx pgx.Tx, boardID, key string) ([]ticketPlacement, error) {
	rows, err := tx.Query(ctx, `
		SELECT a.id::text, a.card_id::text, a.line_id, line.data->>'name',
		       a.stage_id, stage.data->>'name', COALESCE(target.data->>'id', ''),
		       COALESCE(target.data->>'name', ''), COALESCE(target.data->>'environment', ''),
		       COALESCE(a.release_list_id::text, ''), COALESCE(batch.release_key, ''),
		       COALESCE(a.legacy_list_id::text, '')
		FROM boards b JOIN deployment_line_configs config
		   ON (config.board_id, config.revision) = (b.id, b.lines_config_revision)
		JOIN deployment_line_assignments a ON a.board_id = b.id
		JOIN cards c ON (c.board_id, c.id) = (a.board_id, a.card_id)
		JOIN LATERAL jsonb_array_elements(config.topology->'lines') WITH ORDINALITY AS line(data, position)
		   ON line.data->>'id' = a.line_id
		JOIN LATERAL jsonb_array_elements(line.data->'stages') WITH ORDINALITY AS stage(data, position)
		   ON stage.data->>'id' = a.stage_id
		LEFT JOIN LATERAL jsonb_array_elements(config.topology->'targets') AS target(data)
		   ON target.data->>'id' = stage.data->>'targetId'
		LEFT JOIN board_lists batch ON (batch.board_id, batch.id) = (a.board_id, a.release_list_id)
		WHERE b.id = $1 AND c.ticket_key = $2 AND c.archived_at IS NULL
		  AND (a.release_list_id IS NULL OR (batch.id IS NOT NULL AND batch.archived_at IS NULL))
		ORDER BY line.position, stage.position, batch.position, a.position, a.id
	`, boardID, key)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ticketPlacement, error) {
		var p ticketPlacement
		err := row.Scan(&p.ID, &p.cardID, &p.LineID, &p.LineName, &p.StageID, &p.StageName, &p.TargetID,
			&p.TargetName, &p.targetEnvironment, &p.ReleaseListID, &p.ReleaseKey, &p.legacyListID)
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
