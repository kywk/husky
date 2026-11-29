package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/branchref"
	"husky/internal/provider"
)

var ErrGitLabScanPagination = errors.New("invalid GitLab branch pagination")

// SaveGitLabScanPage stages a successful page and advances its cursor together.
// Candidates become eligible for direct verification only after the last page.
func (s *Store) SaveGitLabScanPage(ctx context.Context, work *GitLabSyncWork, page provider.BranchPage) error {
	next := page.NextCursor
	if next != "" && (next == work.ScanCursor || slices.Contains(work.scanCursors, next)) {
		return fmt.Errorf("%w: repeated cursor", ErrGitLabScanPagination)
	}
	refs, shas := make([]string, 0, len(page.Branches)), make([]string, 0, len(page.Branches))
	for _, branch := range page.Branches {
		name, ok := strings.CutPrefix(branch.Ref, branchref.Heads)
		if !ok || name == "" || branch.SHA == "" {
			return fmt.Errorf("%w: invalid branch in list", ErrGitLabScanPagination)
		}
		refs = append(refs, branch.Ref)
		shas = append(shas, branch.SHA)
	}
	boardID := work.Binding.Board.ID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		lease, err := lockGitLabSync(ctx, tx, *work)
		if err != nil {
			return err
		}
		if !lease.sameRules {
			return errGitLabRulesChanged
		}
		if work.inboxID != 0 || lease.scanListed || lease.scanCursor != work.ScanCursor {
			return errors.New("GitLab scan page no longer matches the checkpoint")
		}
		if len(refs) != 0 {
			written, err := tx.Exec(ctx, `INSERT INTO gitlab_scan_branches (board_id, branch_ref, listed_sha)
				SELECT $1, branch_ref, sha FROM unnest($2::text[], $3::text[]) listed(branch_ref, sha)
				ON CONFLICT DO NOTHING`, boardID, refs, shas)
			if err != nil {
				return err
			}
			if written.RowsAffected() != int64(len(refs)) {
				return fmt.Errorf("%w: repeated branch in list", ErrGitLabScanPagination)
			}
		}
		if next == "" {
			if err := prepareGitLabScanRefs(ctx, tx, boardID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE gitlab_sync_state SET scan_cursor = $2, scan_listed = ($2 = ''),
			scan_cursors = array_append(scan_cursors, scan_cursor) WHERE board_id = $1`, boardID, next)
		return err
	})
	if err == nil {
		work.scanCursors = append(work.scanCursors, work.ScanCursor)
		work.ScanCursor, work.ScanListed = next, next == ""
	}
	return err
}

func prepareGitLabScanRefs(ctx context.Context, tx pgx.Tx, boardID string) error {
	// Include active refs that disappeared from the listing even if the glob changed.
	if _, err := tx.Exec(ctx, `INSERT INTO gitlab_scan_branches (board_id, branch_ref, listed_sha)
		SELECT c.board_id, c.branch_ref, ''`+activeGitLabCardFrom+` AND c.board_id = $1 AND c.branch_present
		ON CONFLICT DO NOTHING`, boardID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `WITH current_cards AS (
			SELECT DISTINCT ON (c.branch_ref) c.branch_ref, c.sha, c.branch_present,
				(c.archived_at IS NOT NULL OR l.archived_at IS NOT NULL) AS archived
			FROM cards c JOIN board_lists l ON (l.board_id, l.id) = (c.board_id, c.list_id)
			WHERE c.board_id = $1 ORDER BY c.branch_ref, archived, c.id
		)
		DELETE FROM gitlab_scan_branches p USING current_cards c WHERE p.board_id = $1 AND p.branch_ref = c.branch_ref
		AND (c.archived OR (c.branch_present AND c.sha = p.listed_sha))`, boardID)
	return err
}

type GitLabScanRef struct {
	Ref     string
	Tracked bool
}

func (s *Store) GitLabScanRefs(ctx context.Context, work GitLabSyncWork, limit int) ([]GitLabScanRef, error) {
	rows, err := s.pool.Query(ctx, `SELECT p.branch_ref, EXISTS (SELECT 1`+activeGitLabCardFrom+`
			AND c.board_id = p.board_id AND c.branch_ref = p.branch_ref)
		FROM gitlab_scan_branches p WHERE p.board_id = $1 AND p.verify_at <= statement_timestamp()
		ORDER BY p.verify_at, p.branch_ref LIMIT $2`, work.Binding.Board.ID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[GitLabScanRef])
}

type GitLabScanVerification struct {
	CheckedRefs []string
	Changes     []GitLabBranchChange
	FailedRef   string
	Failure     error
}

// FinishGitLabScan saves verified changes and removes the corresponding work in
// the same transaction. A failed lookup stays queued, behind the untried refs.
func (s *Store) FinishGitLabScan(ctx context.Context, work GitLabSyncWork, result GitLabScanVerification) error {
	boardID := work.Binding.Board.ID
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		settings, err := lockGitLabBoard(ctx, tx, boardID)
		if err != nil {
			return err
		}
		lease, err := lockGitLabSync(ctx, tx, work)
		if err != nil {
			return err
		}
		if !lease.sameRules {
			return errGitLabRulesChanged
		}
		if work.inboxID != 0 || (!lease.scanListed && (len(result.CheckedRefs) != 0 || len(result.Changes) != 0 || result.Failure != nil)) {
			return errors.New("GitLab scan cannot verify refs before pagination is complete")
		}
		if !lease.scanListed {
			_, err := tx.Exec(ctx, `UPDATE gitlab_sync_state SET next_scan_at = $2, lease_until = NULL WHERE board_id = $1`, boardID, lease.now)
			return err
		}
		if err := applyGitLabBranches(ctx, tx, boardID, settings, lease.now, result.Changes); err != nil {
			return err
		}
		if len(result.CheckedRefs) != 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM gitlab_scan_branches WHERE board_id = $1 AND branch_ref = ANY($2)`, boardID, result.CheckedRefs); err != nil {
				return err
			}
		}
		if result.Failure != nil {
			if _, err := tx.Exec(ctx, `UPDATE gitlab_scan_branches SET verify_at = $3::timestamptz + interval '30 seconds'
				WHERE board_id = $1 AND branch_ref = $2`, boardID, result.FailedRef, lease.now); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE gitlab_sync_state SET last_scan_at = $2, scan_error = left($3::text, 1024),
				next_scan_at = $2::timestamptz + interval '30 seconds', lease_until = NULL WHERE board_id = $1`, boardID, lease.now, result.Failure.Error())
			return err
		}
		var pending bool
		var next time.Time
		if err := tx.QueryRow(ctx, `SELECT min(verify_at) IS NOT NULL, GREATEST(min(verify_at), $2::timestamptz)
			FROM gitlab_scan_branches WHERE board_id = $1`, boardID, lease.now).Scan(&pending, &next); err != nil {
			return err
		}
		if pending {
			_, err := tx.Exec(ctx, `UPDATE gitlab_sync_state SET next_scan_at = $2, lease_until = NULL WHERE board_id = $1`, boardID, next)
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE gitlab_sync_state SET last_scan_at = $2, last_successful_scan_at = $2, scan_error = '',
			next_scan_at = $2::timestamptz + make_interval(secs => $3::double precision), scan_cursor = '',
			scan_cursors = '{}', scan_listed = false, lease_until = NULL WHERE board_id = $1`, boardID, lease.now, settings.ScanIntervalSeconds)
		return err
	})
}

func resetGitLabScan(ctx context.Context, tx pgx.Tx, boardID string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM gitlab_scan_branches WHERE board_id = $1`, boardID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE gitlab_sync_state SET scan_cursor = '', scan_cursors = '{}', scan_listed = false WHERE board_id = $1`, boardID)
	return err
}
