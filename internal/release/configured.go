package release

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/orchestration"
)

// BatchBinding records the stable scope and physical targets of the approved run.
type BatchBinding struct {
	LineID                  string          `json:"lineId"`
	StageID                 string          `json:"stageId"`
	ReleaseStageID          string          `json:"releaseStageId"`
	ConfigRevision          domain.Revision `json:"configRevision"`
	TargetID                string          `json:"targetId"`
	VerificationEnvironment string          `json:"verificationEnvironment"`
	ProductionTargetID      string          `json:"productionTargetId,omitempty"`
	ProductionEnvironment   string          `json:"productionEnvironment,omitempty"`
}

func (binding BatchBinding) matches(other *BatchBinding) bool {
	if other == nil {
		return false
	}
	return binding.LineID == other.LineID && binding.StageID == other.StageID && binding.ReleaseStageID == other.ReleaseStageID &&
		binding.TargetID == other.TargetID && binding.VerificationEnvironment == other.VerificationEnvironment &&
		binding.ProductionTargetID == other.ProductionTargetID && binding.ProductionEnvironment == other.ProductionEnvironment
}

type releaseList struct {
	domain.List
	binding *BatchBinding
}

func (list releaseList) verificationEnvironment() domain.Environment {
	if list.binding != nil {
		return domain.Environment(list.binding.VerificationEnvironment)
	}
	return domain.EnvUAT
}

func readBatchBinding(ctx context.Context, tx pgx.Tx, boardID, listID string, revision *domain.Revision) (*BatchBinding, error) {
	var binding BatchBinding
	var valid bool
	err := tx.QueryRow(ctx, `
		SELECT batch.line_id, batch.stage_id, batch.release_stage_id, COALESCE(config.revision, 0),
		       COALESCE(verification.data->>'targetId', ''), COALESCE(verify_target.data->>'environment', ''),
		       COALESCE(formal.data->>'targetId', ''), COALESCE(prod_target.data->>'environment', ''),
		       COALESCE(verification.step < formal.step AND verification.data->>'kind' = 'deploy'
		         AND formal.data->>'kind' = 'release' AND verify_target.data IS NOT NULL
		         AND (formal.data->>'targetId' IS NULL OR prod_target.data IS NOT NULL), false)
		FROM deployment_line_release_batches batch JOIN boards b ON b.id = batch.board_id
		LEFT JOIN deployment_line_configs config ON (config.board_id, config.revision) =
		  (b.id, COALESCE($3::bigint, b.lines_config_revision))
		LEFT JOIN LATERAL jsonb_array_elements(config.topology->'lines') AS line(data) ON line.data->>'id' = batch.line_id
		LEFT JOIN LATERAL jsonb_array_elements(line.data->'stages') WITH ORDINALITY AS verification(data, step)
		  ON verification.data->>'id' = batch.stage_id
		LEFT JOIN LATERAL jsonb_array_elements(line.data->'stages') WITH ORDINALITY AS formal(data, step)
		  ON formal.data->>'id' = batch.release_stage_id
		LEFT JOIN LATERAL jsonb_array_elements(config.topology->'targets') AS verify_target(data)
		  ON verify_target.data->>'id' = verification.data->>'targetId'
		LEFT JOIN LATERAL jsonb_array_elements(config.topology->'targets') AS prod_target(data)
		  ON prod_target.data->>'id' = formal.data->>'targetId'
		WHERE batch.board_id = $1 AND batch.list_id = $2
		  AND NOT EXISTS (SELECT 1 FROM orchestration_legacy_bindings legacy WHERE legacy.board_id=batch.board_id AND legacy.list_id=batch.list_id)
	`, boardID, listID, revision).Scan(&binding.LineID, &binding.StageID, &binding.ReleaseStageID, &binding.ConfigRevision,
		&binding.TargetID, &binding.VerificationEnvironment, &binding.ProductionTargetID, &binding.ProductionEnvironment, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !valid {
		return nil, errCandidateChanged
	}
	return &binding, nil
}

func configuredRunBinding(ctx context.Context, tx pgx.Tx, boardID string, list releaseList, run domain.Run) (*BatchBinding, error) {
	var lineID, stageID, targetID, target, baseRef, liveBaseRef string
	var revision domain.Revision
	var original bool
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(r.line_id, ''), COALESCE(r.stage_id, ''), COALESCE(r.target_id, ''), r.target_environment,
		       COALESCE(r.config_revision, 0), r.base_ref, 'refs/heads/' || b.base_branch, r.candidate_run_id IS NULL
		FROM orchestration_runs r JOIN boards b ON b.id=r.board_id WHERE r.board_id=$1 AND r.id=$2
	`, boardID, run.ID).Scan(&lineID, &stageID, &targetID, &target, &revision, &baseRef, &liveBaseRef, &original)
	if err != nil {
		return nil, err
	}
	if !original || baseRef != liveBaseRef || revision <= 0 || lineID != list.binding.LineID || stageID != list.binding.StageID ||
		targetID != list.binding.TargetID || target != list.binding.VerificationEnvironment {
		return nil, errCandidateChanged
	}
	if revision == list.binding.ConfigRevision {
		return list.binding, nil
	}
	binding, err := readBatchBinding(ctx, tx, boardID, list.ID, &revision)
	if err != nil {
		return nil, err
	}
	if !list.binding.matches(binding) {
		return nil, errCandidateChanged
	}
	return binding, nil
}

func verificationTarget(ctx context.Context, tx pgx.Tx, boardID string, list releaseList) (domain.EnvironmentStatus, error) {
	queries := orchestration.NewQueries(tx)
	if list.binding == nil {
		environments, err := queries.Environments(ctx, boardID)
		if err != nil {
			return domain.EnvironmentStatus{}, err
		}
		environment := environments[domain.EnvUAT]
		var busy bool
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orchestration_target_reservations p
			JOIN boards b ON b.id=p.board_id WHERE p.board_id=$1 AND p.target_environment=b.uat_environment)`, boardID).Scan(&busy)
		if busy {
			environment.State = domain.EnvironmentDeploying
		}
		return environment, err
	}
	return configuredVerificationTarget(ctx, queries, boardID, list)
}

func configuredVerificationTarget(ctx context.Context, queries *orchestration.Queries, boardID string, list releaseList) (domain.EnvironmentStatus, error) {
	target, err := queries.TargetRuntime(ctx, boardID, list.binding.TargetID)
	if err != nil {
		return domain.EnvironmentStatus{}, err
	}
	env := domain.EnvironmentStatus{State: target.State}
	current := target.Current
	if env.State != domain.EnvironmentConfirmed || target.Active != nil || current == nil ||
		target.TargetEnvironment != list.binding.VerificationEnvironment ||
		current.LineID != list.binding.LineID || current.StageID != list.binding.StageID {
		return env, nil
	}
	run, err := queries.GetRun(ctx, boardID, current.RunID)
	if err != nil {
		return env, err
	}
	if run.ListID != list.ID || run.ReleaseKey != list.ReleaseKey || run.CandidateSHA != current.SHA {
		return env, nil
	}
	for _, attempt := range run.Deployments {
		proof := attempt.Evidence
		if attempt.Status == domain.DeploymentSucceeded && proof != nil && proof.DeploymentID == current.DeploymentID &&
			proof.DeployedAt.Equal(current.DeployedAt) && matchesEvidence(proof, list.verificationEnvironment(), current.SHA, current.ArtifactID) {
			env.Current = &domain.DeploymentVersion{
				RunID: run.ID, ListID: run.ListID, ReleaseKey: run.ReleaseKey, DeploymentEvidence: *proof,
			}
			break
		}
	}
	return env, nil
}

type configuredCandidate struct {
	Selection
	SHA string `json:"sha"`
}

type candidateView struct {
	BoardID       string                `json:"boardId"`
	ReleaseListID string                `json:"releaseListId"`
	Batch         *BatchBinding         `json:"batch"`
	Current       *configuredCandidate  `json:"current,omitempty"`
	Candidates    []configuredCandidate `json:"candidates"`
}

func (s *Store) configuredCandidates(ctx context.Context, boardID, listID string) (candidateView, error) {
	view := candidateView{BoardID: boardID, ReleaseListID: listID, Candidates: []configuredCandidate{}}
	err := pgx.BeginTxFunc(ctx, s.db.Pool(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		list, archived, err := readList(ctx, tx, boardID, listID)
		if err != nil {
			return err
		}
		if archived || list.binding == nil {
			return errCandidateChanged
		}
		view.Batch = list.binding
		environment, err := verificationTarget(ctx, tx, boardID, list)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT r.id::text FROM orchestration_runs r
			WHERE r.board_id=$1 AND r.list_id=$2 AND r.release_key=$3 AND r.line_id=$4 AND r.stage_id=$5
			  AND r.target_id=$6 AND r.target_environment=$7 AND r.candidate_run_id IS NULL
			  AND EXISTS (SELECT 1 FROM orchestration_dispatches request
			    JOIN orchestration_deployments d USING (operation_id)
			    WHERE request.board_id=r.board_id AND request.run_id=r.id AND NOT request.publication AND d.status='succeeded')
			ORDER BY r.created_at DESC,r.id DESC
		`, boardID, listID, list.ReleaseKey, list.binding.LineID, list.binding.StageID,
			list.binding.TargetID, list.binding.VerificationEnvironment)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range ids {
			run, _, err := readCandidateRun(ctx, tx, boardID, list, id)
			if errors.Is(err, errCandidateChanged) {
				continue
			}
			if err != nil {
				return err
			}
			for i := len(run.Deployments) - 1; i >= 0; i-- {
				attempt := run.Deployments[i]
				if attempt.Status != domain.DeploymentSucceeded || attempt.Evidence == nil ||
					!matchesEvidence(attempt.Evidence, list.verificationEnvironment(), run.CandidateSHA, attempt.Evidence.ArtifactID) {
					continue
				}
				item := configuredCandidate{Selection: Selection{RunID: run.ID, ArtifactID: attempt.Evidence.ArtifactID}, SHA: run.CandidateSHA}
				view.Candidates = append(view.Candidates, item)
				if _, err := currentEvidence(run, item.ArtifactID, list.verificationEnvironment(), environment); err == nil {
					view.Current = &item
				}
				break
			}
		}
		return nil
	})
	return view, err
}

func readBatchCards(ctx context.Context, tx pgx.Tx, boardID, listID string, binding BatchBinding) ([]domain.Card, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.id::text, c.branch_ref, c.ticket_key, c.sha, c.branch_present
		FROM deployment_line_assignments a
		JOIN cards c ON (c.board_id,c.id) = (a.board_id,a.card_id)
		WHERE a.board_id = $1 AND a.release_list_id = $2 AND a.line_id = $3 AND a.stage_id = $4 AND c.archived_at IS NULL
		ORDER BY a.position,a.id
	`, boardID, listID, binding.LineID, binding.StageID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanCard)
}

func matchesConfiguredList(boardID string, list releaseList, run domain.Run) bool {
	return run.ID != "" && run.BoardID == boardID && run.ListID == list.ID && run.ReleaseKey == list.ReleaseKey &&
		list.Kind == domain.ListRelease && list.ReleaseKey != "" && run.Environment == list.verificationEnvironment() &&
		run.Snapshot.BaseSHA != "" && run.Snapshot.Upstream == nil && run.CandidateSHA != "" &&
		matchesCards(list.Cards, run.Snapshot.Cards)
}

func (j job) matchesCurrentList(list releaseList) bool {
	if j.candidate.Approval.Batch == nil {
		return list.binding == nil && matchesFrozenList(j, list.List)
	}
	return j.candidate.Approval.Batch.matches(list.binding) && matchesCards(list.Cards, j.candidate.Snapshot.Cards)
}
