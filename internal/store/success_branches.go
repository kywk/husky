package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"husky/internal/branchref"
	"husky/internal/provider"
)

type TargetSuccessBranch struct {
	ID            string `json:"id"`
	Environment   string `json:"environment"`
	SuccessBranch string `json:"successBranch,omitempty"`
}

// ValidateSuccessBranches also works on a workspace template before any repo
// is associated with it. Protect known ticket refs separately for a live repo.
func ValidateSuccessBranches(targets []TargetSuccessBranch, base, ticketPattern string) error {
	branches := make(map[string]string, len(targets))
	for _, target := range targets {
		branch := target.SuccessBranch
		if branch == "" {
			continue
		}
		if err := branchref.ValidateSuccessBranch(branch, base, ticketPattern); err != nil {
			return fmt.Errorf("%w: target %q: %v", ErrInvalid, target.ID, err)
		}
		for used, owner := range branches {
			if branchref.Overlap(branch, used) {
				return fmt.Errorf("%w: target %q successBranch %q overlaps target %q branch %q", ErrInvalid, target.ID, branch, owner, used)
			}
		}
		branches[branch] = target.ID
	}
	return nil
}

// ValidateBoardSuccessBranches checks a topology against repo settings and
// in-flight snapshots. The caller holds the board row lock.
func ValidateBoardSuccessBranches(ctx context.Context, tx pgx.Tx, boardID string, targets []TargetSuccessBranch) error {
	var settings Settings
	if err := tx.QueryRow(ctx, `SELECT base_branch, ticket_branch_pattern, production_environment FROM boards WHERE id = $1`, boardID).
		Scan(&settings.BaseBranch, &settings.TicketBranchPattern, &settings.ProductionEnvironment); err != nil {
		return err
	}
	return validateBoardSuccessBranches(ctx, tx, boardID, targets, settings)
}

// validateCurrentSuccessBranches protects against changes made through the
// repo settings endpoint, which does not replace the deployment topology.
func validateCurrentSuccessBranches(ctx context.Context, tx pgx.Tx, boardID string, settings Settings) error {
	var targets []TargetSuccessBranch
	if err := tx.QueryRow(ctx, `SELECT c.topology->'targets' FROM boards b
		JOIN deployment_line_configs c ON (c.board_id, c.revision) = (b.id, b.lines_config_revision)
		WHERE b.id = $1`, boardID).Scan(&targets); err != nil {
		return err
	}
	return validateBoardSuccessBranches(ctx, tx, boardID, targets, settings)
}

func validateBoardSuccessBranches(ctx context.Context, tx pgx.Tx, boardID string, targets []TargetSuccessBranch, settings Settings) error {
	if err := ValidateSuccessBranches(targets, settings.BaseBranch, settings.TicketBranchPattern); err != nil {
		return err
	}
	branches := make(map[string]string, len(targets))
	refs := make([]string, 0, len(targets))
	for _, target := range targets {
		if target.SuccessBranch == "" {
			continue
		}
		if settings.ProductionEnvironment != "" && target.Environment == settings.ProductionEnvironment {
			return fmt.Errorf("%w: target %q successBranch requires a deployment outside the formal release workflow", ErrInvalid, target.ID)
		}
		ref := branchref.Heads + target.SuccessBranch
		branches[ref] = target.ID
		refs = append(refs, ref)
	}
	if err := validatePinnedSuccessBranches(ctx, tx, boardID, branches, settings); err != nil {
		return err
	}
	if len(refs) == 0 {
		return nil
	}
	ref, err := conflictingTicketRef(ctx, tx, boardID, refs)
	if err != nil {
		return err
	}
	if ref != "" {
		return fmt.Errorf("%w: successBranch overlaps tracked ticket branch %q", ErrInvalid, strings.TrimPrefix(ref, branchref.Heads))
	}
	return nil
}

func validatePinnedSuccessBranches(ctx context.Context, tx pgx.Tx, boardID string, branches map[string]string, settings Settings) error {
	rows, err := tx.Query(ctx, `SELECT r.success_ref, r.base_ref, COALESCE(t.target_id, '')
		FROM orchestration_runs r LEFT JOIN LATERAL
		    orchestration_success_target(r.board_id, r.config_revision, r.target_id, r.environment) t ON true
		WHERE r.board_id = $1 AND r.status IN ('queued', 'merging', 'deploying', 'awaiting_reconciliation', 'ref_sync_pending')`, boardID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pinned, base, owner string
		if err := rows.Scan(&pinned, &base, &owner); err != nil {
			return err
		}
		if !strings.HasPrefix(pinned, branchref.Heads+"husky/") {
			branch := strings.TrimPrefix(pinned, branchref.Heads)
			if err := branchref.ValidateSuccessBranch(branch, settings.BaseBranch, settings.TicketBranchPattern); err != nil {
				return fmt.Errorf("%w: in-flight run: %v", ErrInvalid, err)
			}
		}
		for ref, id := range branches {
			if branchref.Overlap(ref, base) {
				return fmt.Errorf("%w: target %q successBranch overlaps the base of an in-flight run", ErrInvalid, id)
			}
			if branchref.Overlap(ref, pinned) && (ref != pinned || id != owner) {
				return fmt.Errorf("%w: target %q successBranch overlaps an in-flight run's branch %q", ErrInvalid, id, strings.TrimPrefix(pinned, branchref.Heads))
			}
		}
	}
	return rows.Err()
}

type rowQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *Store) DeploymentSuccessRefs(ctx context.Context, boardID string) (map[string]bool, error) {
	return deploymentSuccessRefs(ctx, s.pool, boardID)
}

func deploymentSuccessRefs(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, boardID string) (map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT ref FROM deployment_success_refs WHERE board_id = $1`, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := make(map[string]bool)
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, err
		}
		refs[ref] = true
	}
	return refs, rows.Err()
}

func conflictingTicketRef(ctx context.Context, q rowQueryer, boardID string, refs []string) (string, error) {
	var conflicting string
	err := q.QueryRow(ctx, `SELECT c.branch_ref FROM cards c CROSS JOIN unnest($2::text[]) AS branch(ref)
		WHERE c.board_id = $1 AND (c.branch_ref = branch.ref OR starts_with(c.branch_ref, branch.ref || '/')
		OR starts_with(branch.ref, c.branch_ref || '/')) LIMIT 1`, boardID, refs).Scan(&conflicting)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return conflicting, err
}

// AuthorizeSuccessRef grants a Git write only for the exact ref, already
// deployed SHA and CAS expectation recorded for this repo and run.
func (s *Store) AuthorizeSuccessRef(ctx context.Context, boardID string, update provider.RefUpdate) error {
	var base string
	err := s.pool.QueryRow(ctx, `SELECT r.base_ref FROM orchestration_runs r
		WHERE r.board_id = $1 AND r.id = $2 AND r.success_ref = $3 AND r.candidate_sha = $4
		  AND r.fixed_ref_expected_sha = $5 AND r.status = 'ref_sync_pending'
		  AND EXISTS (SELECT 1 FROM orchestration_dispatches request
		      JOIN orchestration_deployments d USING (operation_id)
		      WHERE request.board_id = r.board_id AND request.run_id = r.id AND NOT request.publication
		        AND request.candidate_sha = r.candidate_sha AND d.status = 'succeeded'
		        AND d.evidence->>'sha' = r.candidate_sha)`,
		boardID, update.SuccessRunID, update.Ref, update.NewSHA, update.ExpectedSHA).Scan(&base)
	if err != nil {
		return fmt.Errorf("verify recorded deployment and success ref: %w", notFound(err))
	}
	if branchref.Overlap(update.Ref, base) {
		return errors.New("success ref overlaps the run's base ref")
	}
	ref, err := conflictingTicketRef(ctx, s.pool, boardID, []string{update.Ref})
	if err != nil {
		return err
	}
	if ref != "" {
		return fmt.Errorf("success ref overlaps tracked ticket ref %q", ref)
	}
	return nil
}
