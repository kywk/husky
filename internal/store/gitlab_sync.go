package store

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/branchref"
	"husky/internal/domain"
	"husky/internal/provider"
)

var (
	ErrGitLabSyncLeaseLost = errors.New("GitLab sync lease was lost")
	errGitLabRulesChanged  = errors.New("GitLab branch rules changed during reconciliation")
)

type GitLabSyncWork struct {
	Binding       Binding
	Event         provider.Event // A zero Kind identifies a periodic scan.
	ScanCursor    string
	ScanListed    bool
	scanCursors   []string
	inboxID       int64
	generation    int64
	rulesRevision int64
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
	return s.claimGitLabSync(ctx, binding.Board.ID, includeCI, lease)
}

func (s *Store) ClaimNextGitLabSync(ctx context.Context, includeCI bool, lease time.Duration) (*GitLabSyncWork, error) {
	return s.claimGitLabSync(ctx, "", includeCI, lease)
}

func (s *Store) claimGitLabSync(ctx context.Context, boardFilter string, includeCI bool, lease time.Duration) (*GitLabSyncWork, error) {
	kinds := []string{string(provider.EventBranchPush)}
	if includeCI {
		kinds = append(kinds, string(provider.EventCI))
	}
	var work *GitLabSyncWork
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var boardID string
		err := tx.QueryRow(ctx, `SELECT sync.board_id FROM (
				SELECT board_id, next_scan_at AS due_at, NULL::bigint AS event_id FROM gitlab_sync_state
				WHERE next_scan_at <= statement_timestamp()
				UNION ALL
				SELECT b.id, e.next_attempt_at, e.id FROM gitlab_event_inbox e JOIN boards b ON b.repository_id = e.repository_id
				WHERE e.processed_at IS NULL AND e.kind = ANY($2) AND e.next_attempt_at <= statement_timestamp()
			) due JOIN gitlab_sync_state sync USING (board_id)
			WHERE (sync.lease_until IS NULL OR sync.lease_until <= statement_timestamp())
			  AND ($1 = '' OR sync.board_id = NULLIF($1, '')::uuid)
			ORDER BY due.due_at, due.event_id NULLS FIRST, sync.board_id LIMIT 1
			FOR UPDATE OF sync SKIP LOCKED`, boardFilter, kinds).Scan(&boardID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// Read again under the state row lock. Another worker may have finished
		// the selected work since the candidate query took its snapshot.
		var pending GitLabSyncWork
		var now, dueScan time.Time
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp(), next_scan_at, scan_cursor, scan_cursors, scan_listed, scan_rule_revision
			FROM gitlab_sync_state WHERE board_id = $1`, boardID).
			Scan(&now, &dueScan, &pending.ScanCursor, &pending.scanCursors, &pending.ScanListed, &pending.rulesRevision); err != nil {
			return err
		}
		var dueEvent time.Time
		err = tx.QueryRow(ctx, `SELECT id, event_id, kind, branch_ref, pipeline_id, next_attempt_at
			FROM gitlab_event_inbox WHERE repository_id = (SELECT repository_id FROM boards WHERE id = $1)
			AND processed_at IS NULL AND next_attempt_at <= $2 AND kind = ANY($3)
			ORDER BY next_attempt_at, id LIMIT 1`, boardID, now, kinds).
			Scan(&pending.inboxID, &pending.Event.ID, &pending.Event.Kind, &pending.Event.Ref, &pending.Event.PipelineID, &dueEvent)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !dueScan.After(now) && (pending.inboxID == 0 || !dueScan.After(dueEvent)) {
			pending.Event, pending.inboxID = provider.Event{}, 0
		} else if pending.inboxID == 0 {
			return nil
		}
		pending.Binding, err = scanBinding(tx.QueryRow(ctx, bindingSelect+` WHERE b.id = $1`, boardID))
		if err != nil {
			return err
		}
		pending.Event.Repository = pending.Binding.Board.Repository.RepositoryID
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

const activeGitLabCardFrom = ` FROM cards c JOIN board_lists l ON (l.board_id, l.id) = (c.board_id, c.list_id)
	WHERE c.archived_at IS NULL AND l.archived_at IS NULL`

func (s *Store) GitLabTracksBranch(ctx context.Context, boardID, ref string) (bool, error) {
	var tracked bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1`+activeGitLabCardFrom+` AND c.board_id = $1 AND c.branch_ref = $2)`, boardID, ref).Scan(&tracked)
	return tracked, err
}

func (s *Store) FinishGitLabSync(ctx context.Context, work GitLabSyncWork, changes []GitLabBranchChange, wake WakePipeline) error {
	if work.inboxID == 0 {
		return errors.New("periodic GitLab scans require a progress checkpoint")
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		boardID := work.Binding.Board.ID
		var settings Settings
		if work.Event.Kind != provider.EventCI {
			var err error
			settings, err = lockGitLabBoard(ctx, tx, boardID)
			if err != nil {
				return err
			}
		}
		lease, err := lockGitLabSync(ctx, tx, work)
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
		} else if !lease.sameRules {
			return errGitLabRulesChanged
		} else if err := applyGitLabBranches(ctx, tx, boardID, settings, lease.now, changes); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE gitlab_event_inbox SET processed_at = $2, last_error = '' WHERE id = $1`, work.inboxID, lease.now)
		if err != nil {
			return err
		}
		return releaseGitLabSync(ctx, tx, boardID)
	})
}

func (s *Store) FailGitLabSync(ctx context.Context, work GitLabSyncWork, failure error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		boardID := work.Binding.Board.ID
		lease, err := lockGitLabSync(ctx, tx, work)
		if err != nil {
			return err
		}
		if !lease.sameRules && work.Event.Kind != provider.EventCI {
			return releaseGitLabSync(ctx, tx, boardID)
		}
		if work.inboxID == 0 {
			if errors.Is(failure, ErrGitLabScanPagination) {
				if err := resetGitLabScan(ctx, tx, boardID); err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `UPDATE gitlab_sync_state SET last_scan_at = $2, scan_error = left($3::text, 1024),
			next_scan_at = $2::timestamptz + interval '30 seconds' WHERE board_id = $1`, boardID, lease.now, failure.Error())
		} else {
			_, err = tx.Exec(ctx, `UPDATE gitlab_event_inbox SET attempts = attempts + 1, last_error = left($3::text, 1024),
				next_attempt_at = $2::timestamptz + make_interval(secs => LEAST(300, 5 * (1 << LEAST(attempts, 6))))
				WHERE id = $1`, work.inboxID, lease.now, failure.Error())
		}
		if err != nil {
			return err
		}
		return releaseGitLabSync(ctx, tx, boardID)
	})
}

type gitLabSyncLease struct {
	now        time.Time
	sameRules  bool
	scanCursor string
	scanListed bool
}

func lockGitLabSync(ctx context.Context, tx pgx.Tx, work GitLabSyncWork) (gitLabSyncLease, error) {
	var lease gitLabSyncLease
	var revision int64
	err := tx.QueryRow(ctx, `SELECT clock_timestamp(), scan_rule_revision, scan_cursor, scan_listed FROM gitlab_sync_state
		WHERE board_id = $1 AND generation = $2 AND lease_until > clock_timestamp() FOR UPDATE`,
		work.Binding.Board.ID, work.generation).Scan(&lease.now, &revision, &lease.scanCursor, &lease.scanListed)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrGitLabSyncLeaseLost
	}
	lease.sameRules = revision == work.rulesRevision
	return lease, err
}

func releaseGitLabSync(ctx context.Context, tx pgx.Tx, boardID string) error {
	_, err := tx.Exec(ctx, `UPDATE gitlab_sync_state SET lease_until = NULL WHERE board_id = $1`, boardID)
	return err
}

// Settings updates lock the board before touching sync state. Writes that
// need both locks use the same order.
func lockGitLabBoard(ctx context.Context, tx pgx.Tx, boardID string) (Settings, error) {
	var settings Settings
	err := tx.QueryRow(ctx, `SELECT base_branch, ticket_branch_pattern, additional_ticket_branch_patterns,
		scan_interval_seconds FROM boards WHERE id = $1 FOR UPDATE`, boardID).
		Scan(&settings.BaseBranch, &settings.TicketBranchPattern, &settings.AdditionalTicketBranchPatterns, &settings.ScanIntervalSeconds)
	return settings, err
}

func applyGitLabBranches(ctx context.Context, tx pgx.Tx, boardID string, settings Settings, now time.Time, changes []GitLabBranchChange) error {
	if len(changes) == 0 {
		return nil
	}
	managed, err := deploymentSuccessRefs(ctx, tx, boardID)
	if err != nil {
		return err
	}
	modified := make(map[string]bool)
	added := false
	patterns := settings.TicketBranchPatterns()
	for _, change := range changes {
		branch, isBranch := strings.CutPrefix(change.Ref, branchref.Heads)
		if !isBranch || branch == settings.BaseBranch || branchref.IsManagedBranch(change.Ref) || managed[change.Ref] {
			continue
		}
		canCreate := branchref.MatchesTicketBranch(branch, patterns)
		list, created, err := applyGitLabBranch(ctx, tx, boardID, now, change, canCreate)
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

func applyGitLabBranch(ctx context.Context, tx pgx.Tx, boardID string, now time.Time, change GitLabBranchChange, canCreate bool) (listID string, created bool, err error) {
	var cardID, previousSHA string
	var present, archived bool
	err = tx.QueryRow(ctx, `SELECT c.id, c.list_id, c.sha, c.branch_present,
		(c.archived_at IS NOT NULL OR l.archived_at IS NOT NULL) AS archived
		FROM cards c JOIN board_lists l ON l.board_id = c.board_id AND l.id = c.list_id
		WHERE c.board_id = $1 AND c.branch_ref = $2 ORDER BY archived, c.id LIMIT 1`, boardID, change.Ref).
		Scan(&cardID, &listID, &previousSHA, &present, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		if change.SHA == "" || !canCreate {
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
