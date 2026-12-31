package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"husky/internal/branchref"
	"husky/internal/message"
	"husky/internal/provider"
)

type TargetSuccessBranch struct {
	ID            string `json:"id"`
	Environment   string `json:"environment"`
	SuccessBranch string `json:"successBranch,omitempty"`
}

// SuccessBranchOverlapError identifies two deployment targets that claim overlapping Git branches.
type SuccessBranchOverlapError struct {
	TargetID      string `json:"targetId"`
	Branch        string `json:"branch"`
	OtherTargetID string `json:"otherTargetId"`
	OtherBranch   string `json:"otherBranch"`
}

func (e *SuccessBranchOverlapError) Error() string {
	return e.Message().Reason
}

func (e *SuccessBranchOverlapError) Message() message.Message {
	return message.SuccessBranchOverlap.With("target", e.TargetID).With("branch", e.Branch).
		With("otherTarget", e.OtherTargetID).With("otherBranch", e.OtherBranch)
}

func (e *SuccessBranchOverlapError) Unwrap() error { return ErrInvalid }

// ValidateSuccessBranches also works on a workspace template before any repo
// is associated with it. Protect known ticket refs separately for a live repo.
func ValidateSuccessBranches(targets []TargetSuccessBranch, base string, ticketPatterns ...string) error {
	for i, target := range targets {
		branch := target.SuccessBranch
		if branch == "" {
			continue
		}
		if err := branchref.ValidateSuccessBranch(branch, base, ticketPatterns...); err != nil {
			return fmt.Errorf("%w: target %q: %v", ErrInvalid, target.ID, err)
		}
		for _, other := range targets[:i] {
			if other.SuccessBranch != "" && branchref.Overlap(branch, other.SuccessBranch) {
				return &SuccessBranchOverlapError{
					TargetID: target.ID, Branch: branch, OtherTargetID: other.ID, OtherBranch: other.SuccessBranch,
				}
			}
		}
	}
	return nil
}

// ValidateBoardSuccessBranches checks a topology against repo settings and
// in-flight snapshots. The caller holds the board row lock.
func ValidateBoardSuccessBranches(ctx context.Context, tx pgx.Tx, boardID string, targets []TargetSuccessBranch) error {
	var settings Settings
	if err := tx.QueryRow(ctx, `SELECT base_branch, ticket_branch_pattern, additional_ticket_branch_patterns,
		production_environment FROM boards WHERE id = $1`, boardID).
		Scan(&settings.BaseBranch, &settings.TicketBranchPattern, &settings.AdditionalTicketBranchPatterns, &settings.ProductionEnvironment); err != nil {
		return err
	}
	return validateBoardSuccessBranches(ctx, tx, boardID, targets, settings)
}

// validateCurrentSuccessBranches protects against changes made through the
// repo settings endpoint, which does not replace the deployment topology.
func validateCurrentSuccessBranches(ctx context.Context, tx pgx.Tx, boardID string, settings Settings) error {
	targets, err := currentSuccessBranches(ctx, tx, boardID)
	if err != nil {
		return err
	}
	return validateBoardSuccessBranches(ctx, tx, boardID, targets, settings)
}

func currentSuccessBranches(ctx context.Context, q rowQueryer, boardID string) ([]TargetSuccessBranch, error) {
	var targets []TargetSuccessBranch
	err := q.QueryRow(ctx, `SELECT c.topology->'targets' FROM boards b
		JOIN deployment_line_configs c ON (c.board_id, c.revision) = (b.id, b.lines_config_revision)
		WHERE b.id = $1`, boardID).Scan(&targets)
	return targets, err
}

func validateBoardSuccessBranches(ctx context.Context, tx pgx.Tx, boardID string, targets []TargetSuccessBranch, settings Settings) error {
	if err := ValidateSuccessBranches(targets, settings.BaseBranch, settings.TicketBranchPatterns()...); err != nil {
		return err
	}
	refs := make([]string, 0, len(targets))
	for _, target := range targets {
		if target.SuccessBranch == "" {
			continue
		}
		if settings.ProductionEnvironment != "" && target.Environment == settings.ProductionEnvironment {
			return fmt.Errorf("%w: target %q successBranch requires a deployment outside the formal release workflow", ErrInvalid, target.ID)
		}
		refs = append(refs, branchref.Heads+target.SuccessBranch)
	}
	if err := validatePinnedSuccessBranches(ctx, tx, boardID, targets, settings); err != nil {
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

func validatePinnedSuccessBranches(ctx context.Context, tx pgx.Tx, boardID string, branches []TargetSuccessBranch, settings Settings) error {
	rows, err := tx.Query(ctx, `SELECT r.success_ref, r.base_ref, COALESCE(t.target_id, ''), r.target_environment
		FROM orchestration_runs r LEFT JOIN LATERAL
		    orchestration_success_target(r.board_id, r.config_revision, r.target_id, r.environment) t ON true
		WHERE r.board_id = $1 AND r.status IN ('queued', 'merging', 'deploying', 'awaiting_reconciliation', 'ref_sync_pending')`, boardID)
	if err != nil {
		return err
	}
	defer rows.Close()
	ticketPatterns := settings.TicketBranchPatterns()
	for rows.Next() {
		var pinned, base, owner, environment string
		if err := rows.Scan(&pinned, &base, &owner, &environment); err != nil {
			return err
		}
		if !strings.HasPrefix(pinned, branchref.Heads+"husky/") {
			branch := strings.TrimPrefix(pinned, branchref.Heads)
			if err := branchref.ValidateSuccessBranch(branch, settings.BaseBranch, ticketPatterns...); err != nil {
				return fmt.Errorf("%w: in-flight run: %v", ErrInvalid, err)
			}
		}
		for _, target := range branches {
			if target.SuccessBranch == "" {
				continue
			}
			if branchref.Overlap(branchref.Heads+target.SuccessBranch, base) {
				return fmt.Errorf("%w: target %q successBranch overlaps the base of an in-flight run", ErrInvalid, target.ID)
			}
			if target.conflictsWith(pinned, owner, environment) {
				branch := strings.TrimPrefix(pinned, branchref.Heads)
				if owner != "" && owner != target.ID {
					return &SuccessBranchOverlapError{
						TargetID: target.ID, Branch: target.SuccessBranch, OtherTargetID: owner, OtherBranch: branch,
					}
				}
				return fmt.Errorf("%w: target %q successBranch overlaps an in-flight run's branch %q", ErrInvalid, target.ID, branch)
			}
		}
	}
	return rows.Err()
}

func (t TargetSuccessBranch) conflictsWith(ref, id, environment string) bool {
	if t.SuccessBranch == "" {
		return false
	}
	configured := branchref.Heads + t.SuccessBranch
	return branchref.Overlap(configured, ref) && (configured != ref || t.ID != id || t.Environment != environment)
}

func checkCurrentSuccessBranchOwner(ctx context.Context, q rowQueryer, boardID, ref, id, environment string) error {
	targets, err := currentSuccessBranches(ctx, q, boardID)
	if err != nil {
		return err
	}
	for _, target := range targets {
		if target.conflictsWith(ref, id, environment) {
			return fmt.Errorf("%w: pinned success ref overlaps target %q branch %q", ErrInvalid, target.ID, target.SuccessBranch)
		}
	}
	return nil
}

// ValidateSuccessBranchRetry rechecks a failed configured run before it can
// reserve a target again. A settings change may have reused the ref meanwhile.
func ValidateSuccessBranchRetry(ctx context.Context, tx pgx.Tx, boardID, ref, id, environment string) error {
	if strings.HasPrefix(ref, branchref.Heads+"husky/") {
		return nil
	}
	branch := TargetSuccessBranch{ID: id, Environment: environment, SuccessBranch: strings.TrimPrefix(ref, branchref.Heads)}
	if err := ValidateBoardSuccessBranches(ctx, tx, boardID, []TargetSuccessBranch{branch}); err != nil {
		return err
	}
	return checkCurrentSuccessBranchOwner(ctx, tx, boardID, ref, id, environment)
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
	var base, targetID, environment string
	var defaultRef bool
	err := s.pool.QueryRow(ctx, `SELECT r.base_ref, COALESCE(t.target_id, ''), r.target_environment,
		r.success_ref = orchestration_default_success_ref(r)
		FROM orchestration_runs r LEFT JOIN LATERAL
		    orchestration_success_target(r.board_id, r.config_revision, r.target_id, r.environment) t ON true
		WHERE r.board_id = $1 AND r.id = $2 AND r.success_ref = $3 AND r.candidate_sha = $4
		  AND r.fixed_ref_expected_sha = $5 AND r.status = 'ref_sync_pending'
		  AND EXISTS (SELECT 1 FROM orchestration_dispatches request
		      JOIN orchestration_deployments d USING (operation_id)
		      WHERE request.board_id = r.board_id AND request.run_id = r.id AND NOT request.publication
		        AND request.candidate_sha = r.candidate_sha AND d.status = 'succeeded'
		        AND d.evidence->>'sha' = r.candidate_sha)`,
		boardID, update.SuccessRunID, update.Ref, update.NewSHA, update.ExpectedSHA).Scan(&base, &targetID, &environment, &defaultRef)
	if err != nil {
		return fmt.Errorf("verify recorded deployment and success ref: %w", notFound(err))
	}
	if branchref.Overlap(update.Ref, base) {
		return errors.New("success ref overlaps the run's base ref")
	}
	if strings.HasPrefix(update.Ref, branchref.Heads+"husky/") {
		if !defaultRef {
			return errors.New("success ref overlaps the reserved Husky namespace")
		}
		return nil
	}
	if err := checkCurrentSuccessBranchOwner(ctx, s.pool, boardID, update.Ref, targetID, environment); err != nil {
		return err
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
