package release

import (
	"context"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
)

func readApprovalTargets(ctx context.Context, tx pgx.Tx, boardID string, list releaseList, runID string) (string, *approvedTargets, error) {
	var verificationID, verificationEnvironment string
	if list.binding != nil {
		verificationID, verificationEnvironment = list.binding.TargetID, list.binding.VerificationEnvironment
	}
	var baseRef string
	var baseMatches bool
	var targets approvedTargets
	err := tx.QueryRow(ctx, `
		SELECT mapped.base_ref, r.base_ref = mapped.base_ref,
		       orchestration_target_config(b.id, b.lines_config_revision,
		           COALESCE(NULLIF($4, ''), legacy.target_id, 'uat'), COALESCE(NULLIF($5, ''), b.uat_environment),
		           orchestration_default_success_ref(r), false),
		       CASE WHEN mapped.production <> '' THEN orchestration_target_config(
		           b.id, b.lines_config_revision, COALESCE(formal.target_id, prod.target_id, '@legacy-prod'), mapped.production,
		           mapped.base_ref, true) END
		  FROM boards b JOIN orchestration_runs r ON (r.board_id, r.id) = (b.id, $3)
		  LEFT JOIN deployment_line_release_batches batch ON (batch.board_id, batch.list_id) = (b.id, $2)
		  LEFT JOIN deployment_line_stages stage ON (stage.board_id, stage.line_id, stage.stage_id, stage.kind) =
		    (batch.board_id, batch.line_id, batch.release_stage_id, 'release')
		  LEFT JOIN orchestration_line_target_names formal ON
		    (formal.board_id, formal.config_revision, formal.target_id) = (stage.board_id, stage.config_revision, stage.target_id)
		  CROSS JOIN LATERAL (SELECT 'refs/heads/' || b.base_branch AS base_ref,
		      COALESCE(formal.target_environment, b.production_environment) AS production) mapped
		  LEFT JOIN orchestration_legacy_bindings legacy ON (legacy.board_id, legacy.list_id) = (b.id, $2)
		  LEFT JOIN orchestration_line_target_names prod ON
		    (prod.board_id, prod.config_revision, prod.target_environment) = (b.id, b.lines_config_revision, mapped.production)
		 WHERE b.id = $1
	`, boardID, list.ID, runID, verificationID, verificationEnvironment).
		Scan(&baseRef, &baseMatches, &targets.Verification, &targets.Production)
	if err != nil {
		return "", nil, mapNotFound(err)
	}
	if !baseMatches {
		return "", nil, errCandidateChanged
	}
	return baseRef, &targets, nil
}

func matchesVerificationConfig(run domain.Run, current *domain.TargetConfig) bool {
	if run.TargetConfig == nil {
		return defaultCI(current, domain.TriggerAfterMerge) && run.SuccessRef == current.SuccessRef &&
			run.TargetEnvironment == current.Environment
	}
	return run.TargetConfig.Compatible(current)
}
