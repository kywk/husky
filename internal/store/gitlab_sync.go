package store

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/provider"
)

var ErrGitLabSyncLeaseLost = errors.New("GitLab sync lease was lost")

type GitLabSyncWork struct {
	Binding    Binding
	Event      provider.Event // A zero Kind identifies a periodic scan.
	inboxID    int64
	generation int64
}

type GitLabCardBranch struct {
	SHA      string
	Present  bool
	Archived bool
}

type GitLabBranchChange struct {
	Ref       string
	SHA       string // Empty when the provider confirmed the branch is gone.
	TicketKey string
}

type GitLabSyncStatus struct {
	LastScanAt           *time.Time `json:"lastScanAt,omitempty"`
	LastSuccessfulScanAt *time.Time `json:"lastSuccessfulScanAt,omitempty"`
	ScanError            string     `json:"scanError,omitempty"`
	EventError           string     `json:"eventError,omitempty"`
}

type WakePipeline func(context.Context, pgx.Tx, domain.RepositoryID, string) error

func (s *Store) EnqueueGitLabEvent(ctx context.Context, connectionID string, event provider.Event) error {
	var accepted bool
	err := s.pool.QueryRow(ctx, `WITH binding AS (
			SELECT r.id, b.id AS board_id FROM repositories r
			JOIN provider_instances i ON i.id = r.instance_id
			JOIN boards b ON b.repository_id = r.id
			WHERE r.connection_id = $1 AND i.id = $2 AND r.project_id = $3 AND i.provider = $4
		), written AS (
			INSERT INTO gitlab_event_inbox (repository_id, event_id, kind, branch_ref, pipeline_id)
			SELECT id, $5, $6, $7, $8 FROM binding
			WHERE $6 <> 'branch_push' OR NOT EXISTS (
				SELECT 1 FROM deployment_success_refs refs WHERE refs.board_id = binding.board_id AND refs.ref = $7)
			ON CONFLICT (repository_id, event_id) DO NOTHING RETURNING id
		)
		SELECT EXISTS (SELECT 1 FROM written) OR EXISTS (SELECT 1 FROM binding)`,
		connectionID, event.Repository.Instance, event.Repository.ProjectID, event.Repository.Provider,
		event.ID, event.Kind, event.Ref, event.PipelineID).Scan(&accepted)
	if err == nil && !accepted {
		return ErrNotFound
	}
	return err
}

func (s *Store) ClaimGitLabSync(ctx context.Context, binding Binding, includeCI bool, lease time.Duration) (*GitLabSyncWork, error) {
	var work *GitLabSyncWork
	boardID := binding.Board.ID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO gitlab_sync_state (board_id) VALUES ($1) ON CONFLICT DO NOTHING`, boardID); err != nil {
			return err
		}
		var now, dueScan time.Time
		err := tx.QueryRow(ctx, `SELECT clock_timestamp(),
			COALESCE(scan_retry_at, last_scan_at + make_interval(secs => $2::double precision), created_at)
			FROM gitlab_sync_state WHERE board_id = $1 AND (lease_until IS NULL OR lease_until <= clock_timestamp())
			FOR UPDATE SKIP LOCKED`, boardID, float64(binding.Settings.ScanIntervalSeconds)).Scan(&now, &dueScan)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		pending := GitLabSyncWork{Binding: binding}
		pending.Event.Repository = binding.Board.Repository.RepositoryID
		var dueEvent time.Time
		err = tx.QueryRow(ctx, `SELECT id, event_id, kind, branch_ref, pipeline_id, next_attempt_at
			FROM gitlab_event_inbox WHERE repository_id = (SELECT repository_id FROM boards WHERE id = $1)
			AND processed_at IS NULL AND next_attempt_at <= $2 AND (kind = 'branch_push' OR $3)
			ORDER BY next_attempt_at, id LIMIT 1`, boardID, now, includeCI).
			Scan(&pending.inboxID, &pending.Event.ID, &pending.Event.Kind, &pending.Event.Ref, &pending.Event.PipelineID, &dueEvent)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !dueScan.After(now) && (pending.inboxID == 0 || !dueScan.After(dueEvent)) {
			pending = GitLabSyncWork{Binding: binding}
		} else if pending.inboxID == 0 {
			return nil
		}
		if err := tx.QueryRow(ctx, `UPDATE gitlab_sync_state SET generation = generation + 1,
			lease_until = clock_timestamp() + make_interval(secs => $2::double precision) WHERE board_id = $1
			RETURNING generation`, boardID, lease.Seconds()).Scan(&pending.generation); err != nil {
			return err
		}
		work = &pending
		return nil
	})
	return work, err
}

func (s *Store) GitLabCardBranches(ctx context.Context, boardID string) (map[string]GitLabCardBranch, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (c.branch_ref) c.branch_ref, c.sha, c.branch_present,
		(c.archived_at IS NOT NULL OR l.archived_at IS NOT NULL) AS archived
		FROM cards c JOIN board_lists l ON l.board_id = c.board_id AND l.id = c.list_id
		WHERE c.board_id = $1 ORDER BY c.branch_ref, archived, c.id`, boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	branches := make(map[string]GitLabCardBranch)
	for rows.Next() {
		var ref string
		var existing GitLabCardBranch
		if err := rows.Scan(&ref, &existing.SHA, &existing.Present, &existing.Archived); err != nil {
			return nil, err
		}
		branches[ref] = existing
	}
	return branches, rows.Err()
}

func (s *Store) FinishGitLabSync(ctx context.Context, work GitLabSyncWork, changes []GitLabBranchChange, wake WakePipeline) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		now, err := lockGitLabSync(ctx, tx, work)
		if err != nil {
			return err
		}
		if work.Event.Kind == provider.EventCI {
			if wake == nil {
				return errors.New("CI pipeline wake callback is unavailable")
			}
			if err := wake(ctx, tx, work.Event.Repository, work.Event.PipelineID); err != nil {
				return err
			}
		} else if err := applyGitLabBranches(ctx, tx, work.Binding, now, changes); err != nil {
			return err
		}
		if work.inboxID != 0 {
			_, err = tx.Exec(ctx, `UPDATE gitlab_event_inbox SET processed_at = $2, last_error = '' WHERE id = $1`, work.inboxID, now)
		} else {
			_, err = tx.Exec(ctx, `UPDATE gitlab_sync_state SET last_scan_at = $2, last_successful_scan_at = $2,
				scan_error = '', scan_retry_at = NULL WHERE board_id = $1`, work.Binding.Board.ID, now)
		}
		if err != nil {
			return err
		}
		return releaseGitLabSync(ctx, tx, work.Binding.Board.ID)
	})
}

func (s *Store) FailGitLabSync(ctx context.Context, work GitLabSyncWork, reason string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		now, err := lockGitLabSync(ctx, tx, work)
		if err != nil {
			return err
		}
		if work.inboxID != 0 {
			_, err = tx.Exec(ctx, `UPDATE gitlab_event_inbox SET attempts = attempts + 1, last_error = left($3::text, 1024),
				next_attempt_at = $2::timestamptz + make_interval(secs => LEAST(300, 5 * (1 << LEAST(attempts, 6))))
				WHERE id = $1`, work.inboxID, now, reason)
		} else {
			_, err = tx.Exec(ctx, `UPDATE gitlab_sync_state SET last_scan_at = $2, scan_error = left($3::text, 1024),
				scan_retry_at = $2::timestamptz + interval '30 seconds' WHERE board_id = $1`, work.Binding.Board.ID, now, reason)
		}
		if err != nil {
			return err
		}
		return releaseGitLabSync(ctx, tx, work.Binding.Board.ID)
	})
}

func lockGitLabSync(ctx context.Context, tx pgx.Tx, work GitLabSyncWork) (time.Time, error) {
	var now time.Time
	err := tx.QueryRow(ctx, `SELECT clock_timestamp() FROM gitlab_sync_state
		WHERE board_id = $1 AND generation = $2 AND lease_until > clock_timestamp() FOR UPDATE`,
		work.Binding.Board.ID, work.generation).Scan(&now)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, ErrGitLabSyncLeaseLost
	}
	return now, err
}

func releaseGitLabSync(ctx context.Context, tx pgx.Tx, boardID string) error {
	_, err := tx.Exec(ctx, `UPDATE gitlab_sync_state SET lease_until = NULL WHERE board_id = $1`, boardID)
	return err
}

func applyGitLabBranches(ctx context.Context, tx pgx.Tx, binding Binding, now time.Time, changes []GitLabBranchChange) error {
	boardID := binding.Board.ID
	var settings Settings
	err := tx.QueryRow(ctx, `SELECT base_branch, ticket_branch_pattern, ticket_key_pattern FROM boards WHERE id = $1 FOR UPDATE`, boardID).
		Scan(&settings.BaseBranch, &settings.TicketBranchPattern, &settings.TicketKeyPattern)
	if err != nil {
		return err
	}
	if settings.BaseBranch != binding.Settings.BaseBranch || settings.TicketBranchPattern != binding.Settings.TicketBranchPattern ||
		settings.TicketKeyPattern != binding.Settings.TicketKeyPattern {
		return errors.New("GitLab branch rules changed during reconciliation")
	}
	modified := make(map[string]bool)
	added := false
	if len(changes) == 0 {
		return nil
	}
	managed, err := deploymentSuccessRefs(ctx, tx, boardID)
	if err != nil {
		return err
	}
	for _, change := range changes {
		if managed[change.Ref] {
			continue
		}
		list, created, err := applyGitLabBranch(ctx, tx, boardID, now, change)
		if err != nil {
			return err
		}
		if list != "" {
			modified[list] = true
		}
		added = added || created
	}
	if added {
		if _, err := tx.Exec(ctx, `UPDATE boards SET revision = revision + 1 WHERE id = $1`, boardID); err != nil {
			return err
		}
	}
	listIDs := make([]string, 0, len(modified))
	for id := range modified {
		listIDs = append(listIDs, id)
	}
	sort.Strings(listIDs)
	for _, listID := range listIDs {
		if _, err := tx.Exec(ctx, `UPDATE board_lists SET revision = revision + 1 WHERE board_id = $1 AND id = $2`, boardID, listID); err != nil {
			return err
		}
		if err := QueueRebuild(ctx, tx, boardID, listID, now); err != nil {
			return err
		}
	}
	return nil
}

func applyGitLabBranch(ctx context.Context, tx pgx.Tx, boardID string, now time.Time, change GitLabBranchChange) (listID string, created bool, err error) {
	var cardID, previousSHA string
	var present, archived bool
	err = tx.QueryRow(ctx, `SELECT c.id, c.list_id, c.sha, c.branch_present,
		(c.archived_at IS NOT NULL OR l.archived_at IS NOT NULL) AS archived
		FROM cards c JOIN board_lists l ON l.board_id = c.board_id AND l.id = c.list_id
		WHERE c.board_id = $1 AND c.branch_ref = $2 ORDER BY archived, c.id LIMIT 1`, boardID, change.Ref).
		Scan(&cardID, &listID, &previousSHA, &present, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		if change.SHA == "" {
			return "", false, nil
		}
		err = tx.QueryRow(ctx, `INSERT INTO cards (board_id, list_id, branch_ref, ticket_key, sha, position, updated_at)
			SELECT l.board_id, l.id, $2, $3, $4,
				COALESCE((SELECT max(c.position) + 1 FROM cards c WHERE c.list_id = l.id AND c.archived_at IS NULL), 0), $5
			FROM board_lists l WHERE l.board_id = $1 AND l.kind = 'local' RETURNING list_id`,
			boardID, change.Ref, change.TicketKey, change.SHA, now).Scan(&listID)
		return listID, err == nil, err
	}
	if err != nil {
		return "", false, err
	}
	newPresent := change.SHA != ""
	if archived || (present == newPresent && (!newPresent || previousSHA == change.SHA)) {
		return "", false, nil
	}
	_, err = tx.Exec(ctx, `UPDATE cards SET branch_present = $2, sha = COALESCE(NULLIF($3, ''), sha), updated_at = $4
		WHERE id = $1`, cardID, newPresent, change.SHA, now)
	return listID, false, err
}

func (s *Store) GitLabSyncStatus(ctx context.Context, boardID string) (GitLabSyncStatus, error) {
	var status GitLabSyncStatus
	err := s.pool.QueryRow(ctx, `SELECT sync.last_scan_at, sync.last_successful_scan_at, COALESCE(sync.scan_error, ''),
		COALESCE((SELECT last_error FROM gitlab_event_inbox
			WHERE repository_id = b.repository_id AND processed_at IS NULL AND last_error <> ''
			ORDER BY next_attempt_at DESC, id DESC LIMIT 1), '')
		FROM boards b LEFT JOIN gitlab_sync_state sync ON sync.board_id = b.id WHERE b.id = $1`, boardID).
		Scan(&status.LastScanAt, &status.LastSuccessfulScanAt, &status.ScanError, &status.EventError)
	return status, notFound(err)
}
