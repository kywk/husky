package release

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/governance"
	"husky/internal/store"
)

type RollbackStatus string

const (
	RollbackQueued    RollbackStatus = "queued"
	RollbackPreparing RollbackStatus = "preparing"
	RollbackDeploying RollbackStatus = "deploying"
	RollbackSucceeded RollbackStatus = "succeeded"
	RollbackUnknown   RollbackStatus = "unknown"
	RollbackAbandoned RollbackStatus = "abandoned"
	RollbackFailed    RollbackStatus = "failed"
)

type RollbackRequest struct {
	ArchiveID                     string `json:"archiveId"`
	Reason                        string `json:"reason"`
	DataCompatibilityAcknowledged bool   `json:"dataCompatibilityAcknowledged"`
	AbandonPublishID              string `json:"abandonPublishId,omitempty"`
}

// Rollback 重新部署一個封存版本的既有產物。
type Rollback struct {
	ID                string           `json:"id"`
	BoardID           string           `json:"boardId"`
	ArchiveID         string           `json:"archiveId"`
	ReleaseKey        string           `json:"releaseKey"`
	TargetEnvironment string           `json:"targetEnvironment"`
	SHA               string           `json:"sha"`
	ArtifactID        string           `json:"artifactId"`
	Status            RollbackStatus   `json:"status"`
	Code              string           `json:"code,omitempty"`
	Reason            string           `json:"reason,omitempty"`
	Pipeline          *domain.Pipeline `json:"pipeline,omitempty"`
	RequestedBy       string           `json:"requestedBy"`
	RequestedAt       time.Time        `json:"requestedAt"`
	RequestReason     string           `json:"requestReason"`
	AbandonedAt       *time.Time       `json:"abandonedAt,omitempty"`
	AbandonedBy       string           `json:"abandonedBy,omitempty"`
	AbandonedReason   string           `json:"abandonedReason,omitempty"`
	// Retryable 表示目前可對這筆失敗的退版要求重試。
	Retryable bool `json:"retryable,omitempty"`
}

type RollbackPage struct {
	Items      []Rollback `json:"items"`
	NextCursor string     `json:"nextCursor,omitempty"`
}

type ProductionVersion struct {
	TargetEnvironment string    `json:"targetEnvironment"`
	ReleaseKey        string    `json:"releaseKey"`
	SHA               string    `json:"sha"`
	ArtifactID        string    `json:"artifactId"`
	DeployedAt        time.Time `json:"deployedAt"`
}

type ProductionTarget struct {
	TargetEnvironment string `json:"targetEnvironment"`
	// Current 省略表示目前無法確認正式環境版本。
	Current *ProductionVersion `json:"current,omitempty"`
}

type RollbackVersion struct {
	ArchiveID         string    `json:"archiveId"`
	ReleaseKey        string    `json:"releaseKey"`
	SHA               string    `json:"sha"`
	ArtifactID        string    `json:"artifactId"`
	PublishedAt       time.Time `json:"publishedAt"`
	PublishedBy       string    `json:"publishedBy"`
	TargetEnvironment string    `json:"targetEnvironment"`
}

type RollbackVersions struct {
	Enabled bool `json:"enabled"`
	// Current 只在看板僅有一個正式目標且版本可確認時提供。
	Current    *ProductionVersion `json:"current,omitempty"`
	Targets    []ProductionTarget `json:"targets"`
	Items      []RollbackVersion  `json:"items"`
	NextCursor string             `json:"nextCursor,omitempty"`
}

const (
	maxRollbackReason = 500
	rollbackPageSize  = 25
)

var (
	errRollbackDisabled   = &problem{"rollback_disabled", "這個部署尚未啟用退版。"}
	errRollbackInProgress = &problem{"rollback_in_progress", "此看板仍有未結束的退版，請等它完成。"}
	errRollbackVersion    = &problem{"rollback_version_unavailable",
		"這個封存版本不符退版條件：需為目前正式目標上成功部署過、且與現行版本不同的版本。"}
	errRollbackTargetBusy   = &problem{"rollback_target_busy", "正式目標有進行中或尚未核對的部署，請稍後再試。"}
	errRollbackNotRetryable = &problem{"rollback_not_retryable", "只有最近一次失敗的退版可以重試。"}
)

// RollbackEnabledFromEnvironment 讀取 HUSKY_ROLLBACK_ENABLED，未設定時停用。
func RollbackEnabledFromEnvironment() (bool, error) {
	raw := os.Getenv("HUSKY_ROLLBACK_ENABLED")
	if raw == "" {
		return false, nil
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return false, errors.New("HUSKY_ROLLBACK_ENABLED must be a boolean")
	}
	return enabled, nil
}

// EnableRollback 允許建立、重試與派送退版。
func (s *Store) EnableRollback(enabled bool) *Store {
	s.rollbackEnabled = enabled
	return s
}

// productionCTE 是看板目前的正式目標與可確認的現行版本；$1 為看板 ID。
const productionCTE = `WITH production AS (
	SELECT DISTINCT target_environment FROM control_center_configured_targets WHERE board_id = $1 AND production
), current AS (
	SELECT v.target_environment, v.run_id, v.sha, v.artifact_id, v.deployed_at
	  FROM production p
	  JOIN control_center_target_observations o
	    ON o.board_id = $1 AND o.target_environment = p.target_environment AND o.state = 'confirmed'
	  JOIN control_center_verified_deployments v ON (v.board_id, v.target_environment, v.operation_id) =
	       (o.board_id, o.target_environment, o.current_operation_id) AND v.publication
)`

// eligibleVersions 列出可退版的封存：以原正式部署的證據認定版本與派送內容。
const eligibleVersions = productionCTE + `
	SELECT a.id::text, a.snapshot->>'releaseKey', v.sha, v.artifact_id, a.published_at,
	       COALESCE(a.snapshot->>'publishedBy', ''), v.target_environment, v.run_id::text, v.environment,
	       d.target_config, COALESCE(a.snapshot#>>'{approval,batch,productionTargetId}', '')
	  FROM release_archives a
	  JOIN LATERAL (
	      SELECT v.* FROM control_center_verified_deployments v
	       WHERE v.board_id = a.board_id AND v.run_id = (a.snapshot->>'runId')::uuid AND v.publication
	         AND v.deployment_id = a.snapshot#>>'{productionDeployment,deploymentId}'
	         AND v.artifact_id = a.snapshot->>'artifactId'
	       ORDER BY v.attempt_order LIMIT 1
	  ) v ON true
	  JOIN orchestration_dispatches d ON d.operation_id = v.operation_id
	 WHERE a.board_id = $1 AND v.target_environment IN (SELECT target_environment FROM production)
	   AND NOT EXISTS (SELECT 1 FROM current c WHERE (c.target_environment, c.sha, c.artifact_id) =
	       (v.target_environment, v.sha, v.artifact_id))`

type eligibleVersion struct {
	RollbackVersion
	runID        string
	environment  string
	targetConfig *domain.TargetConfig
	targetID     string
}

func scanVersion(row pgx.Row) (eligibleVersion, error) {
	var v eligibleVersion
	err := row.Scan(&v.ArchiveID, &v.ReleaseKey, &v.SHA, &v.ArtifactID, &v.PublishedAt, &v.PublishedBy,
		&v.TargetEnvironment, &v.runID, &v.environment, &v.targetConfig, &v.targetID)
	v.PublishedAt = v.PublishedAt.UTC()
	return v, err
}

func readEligible(ctx context.Context, tx pgx.Tx, boardID, archiveID string) (eligibleVersion, error) {
	version, err := scanVersion(tx.QueryRow(ctx, eligibleVersions+` AND a.id = $2`, boardID, archiveID))
	if errors.Is(err, pgx.ErrNoRows) {
		return version, errRollbackVersion
	}
	return version, err
}

func targetIdle(ctx context.Context, tx pgx.Tx, boardID, target string) error {
	var busy bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orchestration_target_reservations
		WHERE board_id=$1 AND target_environment=$2)`, boardID, target).Scan(&busy)
	if err == nil && busy {
		return errRollbackTargetBusy
	}
	return err
}

// boardOccupancy 回報看板是否有未結束的發版或退版。
func boardOccupancy(ctx context.Context, tx pgx.Tx, boardID string) (publishing, rollingBack bool, err error) {
	err = tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM release_publish_jobs
		  WHERE board_id=$1 AND phase NOT IN ('complete','revalidation_required','abandoned')),
		EXISTS (SELECT 1 FROM release_rollbacks WHERE board_id=$1 AND phase IN ('queued','preparing','deploying','unknown'))`,
		boardID).Scan(&publishing, &rollingBack)
	return publishing, rollingBack, err
}

// 退版刻意不檢查凍結期與雙人規則，以免延誤復原。
func (s *Store) createRollback(ctx context.Context, boardID, actor string, request RollbackRequest) (Rollback, error) {
	if !s.rollbackEnabled {
		return Rollback{}, errRollbackDisabled
	}
	var created Rollback
	err := s.withBoard(ctx, boardID, func(tx pgx.Tx) error {
		publishing, rollingBack, err := boardOccupancy(ctx, tx, boardID)
		if err != nil {
			return err
		}
		if rollingBack {
			return errRollbackInProgress
		}
		if request.AbandonPublishID != "" {
			if _, err := abandonPublish(ctx, tx, boardID, request.AbandonPublishID, actor, request.Reason); err != nil {
				return err
			}
			publishing, _, err = boardOccupancy(ctx, tx, boardID)
			if err != nil {
				return err
			}
		}
		if publishing {
			return errPublishing
		}
		version, err := readEligible(ctx, tx, boardID, request.ArchiveID)
		if err != nil {
			return err
		}
		if err := targetIdle(ctx, tx, boardID, version.TargetEnvironment); err != nil {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO release_rollbacks
			(board_id,archive_id,run_id,environment,target_environment,target_id,target_config,sha,artifact_id,
			 request_reason,requested_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
			boardID, version.ArchiveID, version.runID, version.environment, version.TargetEnvironment, version.targetID,
			version.targetConfig, version.SHA, version.ArtifactID, request.Reason, actor).Scan(&id)
		if err != nil {
			return err
		}
		if created, err = s.readRollback(ctx, tx, boardID, id); err != nil {
			return err
		}
		return recordRollback(ctx, tx, created, actor, governance.ReleaseRollbackRequested)
	})
	return created, err
}

func (s *Store) retryRollback(ctx context.Context, boardID, id, actor string) (Rollback, error) {
	if !s.rollbackEnabled {
		return Rollback{}, errRollbackDisabled
	}
	var retried Rollback
	err := s.withBoard(ctx, boardID, func(tx pgx.Tx) error {
		current, err := s.readRollback(ctx, tx, boardID, id)
		if err != nil {
			return err
		}
		publishing, rollingBack, err := boardOccupancy(ctx, tx, boardID)
		switch {
		case err != nil:
			return err
		case rollingBack:
			return errRollbackInProgress
		case publishing:
			return errPublishing
		case !current.Retryable:
			return errRollbackNotRetryable
		}
		if _, err := readEligible(ctx, tx, boardID, current.ArchiveID); err != nil {
			return err
		}
		if err := targetIdle(ctx, tx, boardID, current.TargetEnvironment); err != nil {
			return err
		}
		// 遞增 generation，讓仍在清理暫存分支的 worker 無法覆寫新狀態。
		if _, err := tx.Exec(ctx, `UPDATE release_rollbacks SET phase='preparing',code='',reason='',
			next_attempt_at=clock_timestamp(),lease_until=NULL,generation=generation+1 WHERE id=$1`, id); err != nil {
			return err
		}
		if retried, err = s.readRollback(ctx, tx, boardID, id); err != nil {
			return err
		}
		return recordRollback(ctx, tx, retried, actor, governance.ReleaseRollbackRetried)
	})
	return retried, err
}

func recordRollback(ctx context.Context, tx pgx.Tx, r Rollback, actor string, action governance.Action) error {
	reason := r.RequestReason
	if action == governance.RollbackAbandoned {
		reason = r.AbandonedReason
	}
	return governance.Record(ctx, tx, governance.Event{BoardID: r.BoardID, ActorID: actor, Action: action, SubjectID: r.ID,
		Detail: map[string]any{"releaseKey": r.ReleaseKey, "archiveId": r.ArchiveID, "sha": r.SHA,
			"artifactId": r.ArtifactID, "targetEnvironment": r.TargetEnvironment, "reason": reason}})
}

const rollbackSelect = `SELECT r.id::text, r.board_id::text, r.archive_id::text, a.snapshot->>'releaseKey',
	       r.target_environment, r.sha, r.artifact_id, r.phase, r.code, r.reason,
	       COALESCE(d.pipeline_id, ''), COALESCE(d.pipeline_url, ''), r.requested_by, r.requested_at, r.request_reason,
	       r.abandoned_at, COALESCE(r.abandoned_by,''), COALESCE(r.abandoned_reason,''),
	       r.phase = 'failed'
	         AND NOT EXISTS (SELECT 1 FROM release_rollbacks n WHERE n.board_id = r.board_id
	             AND (n.requested_at > r.requested_at OR n.phase IN ('queued','preparing','deploying','unknown')))
	         AND NOT EXISTS (SELECT 1 FROM release_publish_jobs j WHERE j.board_id = r.board_id
	             AND (j.requested_at > r.requested_at OR j.phase NOT IN ('complete','revalidation_required','abandoned')))
	  FROM release_rollbacks r
	  JOIN release_archives a ON a.id = r.archive_id
	  LEFT JOIN orchestration_deployments d ON d.operation_id = r.operation_id`

func (s *Store) scanRollback(row pgx.Row) (Rollback, error) {
	var r Rollback
	var pipeline domain.Pipeline
	err := row.Scan(&r.ID, &r.BoardID, &r.ArchiveID, &r.ReleaseKey, &r.TargetEnvironment, &r.SHA, &r.ArtifactID,
		&r.Status, &r.Code, &r.Reason, &pipeline.ID, &pipeline.URL, &r.RequestedBy, &r.RequestedAt, &r.RequestReason,
		&r.AbandonedAt, &r.AbandonedBy, &r.AbandonedReason, &r.Retryable)
	if pipeline.ID != "" {
		r.Pipeline = &pipeline
	}
	r.RequestedAt = r.RequestedAt.UTC()
	r.Retryable = r.Retryable && s.rollbackEnabled
	return r, err
}

type rowQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *Store) readRollback(ctx context.Context, db rowQuerier, boardID, id string) (Rollback, error) {
	if !resourceID.MatchString(id) {
		return Rollback{}, store.ErrNotFound
	}
	r, err := s.scanRollback(db.QueryRow(ctx, rollbackSelect+` WHERE r.board_id=$1 AND r.id=$2`, boardID, id))
	return r, mapNotFound(err)
}

// pageCursor 指向上一頁最後一筆；排序一律為時間新到舊、ID 由小到大。
type pageCursor struct {
	at time.Time
	id string
}

func encodeCursor(scope string, at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(scope + "|" + at.Format(time.RFC3339Nano) + "|" + id))
}

func decodeCursor(scope, value string) (*pageCursor, error) {
	if value == "" {
		return nil, nil
	}
	invalid := &problem{"invalid_cursor", "分頁游標無效。"}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	parts := strings.Split(string(decoded), "|")
	if len(value) > 200 || err != nil || len(parts) != 3 || parts[0] != scope || !resourceID.MatchString(parts[2]) {
		return nil, invalid
	}
	at, err := time.Parse(time.RFC3339Nano, parts[1])
	if err != nil {
		return nil, invalid
	}
	return &pageCursor{at: at, id: parts[2]}, nil
}

func (s *Store) rollbackHistory(ctx context.Context, boardID, cursor string) (RollbackPage, error) {
	scope := "rollbacks:" + boardID
	after, err := decodeCursor(scope, cursor)
	if err != nil {
		return RollbackPage{}, err
	}
	query, args := rollbackSelect+` WHERE r.board_id=$1`, []any{boardID, rollbackPageSize + 1}
	if after != nil {
		query += ` AND (r.requested_at < $3 OR (r.requested_at = $3 AND r.id > $4))`
		args = append(args, after.at, after.id)
	}
	rows, err := s.db.Pool().Query(ctx, query+` ORDER BY r.requested_at DESC, r.id LIMIT $2`, args...)
	if err != nil {
		return RollbackPage{}, err
	}
	items, err := pgx.AppendRows([]Rollback{}, rows, func(row pgx.CollectableRow) (Rollback, error) {
		return s.scanRollback(row)
	})
	page := RollbackPage{Items: items}
	if len(items) > rollbackPageSize {
		last := items[rollbackPageSize-1]
		page.Items, page.NextCursor = items[:rollbackPageSize], encodeCursor(scope, last.RequestedAt, last.ID)
	}
	return page, err
}

func (s *Store) rollbackVersions(ctx context.Context, boardID, cursor string) (RollbackVersions, error) {
	result := RollbackVersions{Enabled: s.rollbackEnabled, Targets: []ProductionTarget{}, Items: []RollbackVersion{}}
	scope := "rollback-versions:" + boardID
	after, err := decodeCursor(scope, cursor)
	if err != nil {
		return result, err
	}
	err = pgx.BeginTxFunc(ctx, s.db.Pool(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if result.Targets, err = readProductionTargets(ctx, tx, boardID); err != nil {
			return err
		}
		if len(result.Targets) == 1 {
			result.Current = result.Targets[0].Current
		}
		query, args := eligibleVersions, []any{boardID, rollbackPageSize + 1}
		if after != nil {
			query += ` AND (a.published_at < $3 OR (a.published_at = $3 AND a.id > $4))`
			args = append(args, after.at, after.id)
		}
		rows, err := tx.Query(ctx, query+` ORDER BY a.published_at DESC, a.id LIMIT $2`, args...)
		if err != nil {
			return err
		}
		result.Items, err = pgx.AppendRows([]RollbackVersion{}, rows, func(row pgx.CollectableRow) (RollbackVersion, error) {
			v, err := scanVersion(row)
			return v.RollbackVersion, err
		})
		return err
	})
	if len(result.Items) > rollbackPageSize {
		last := result.Items[rollbackPageSize-1]
		result.Items, result.NextCursor = result.Items[:rollbackPageSize], encodeCursor(scope, last.PublishedAt, last.ArchiveID)
	}
	return result, err
}

func readProductionTargets(ctx context.Context, tx pgx.Tx, boardID string) ([]ProductionTarget, error) {
	rows, err := tx.Query(ctx, productionCTE+`
		SELECT p.target_environment, r.release_key, c.sha, c.artifact_id, c.deployed_at
		  FROM production p LEFT JOIN current c USING (target_environment)
		  LEFT JOIN orchestration_runs r ON r.id = c.run_id
		 ORDER BY p.target_environment`, boardID)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]ProductionTarget{}, rows, func(row pgx.CollectableRow) (ProductionTarget, error) {
		var target ProductionTarget
		var key, sha, artifact *string
		var at *time.Time
		err := row.Scan(&target.TargetEnvironment, &key, &sha, &artifact, &at)
		if err == nil && sha != nil {
			target.Current = &ProductionVersion{TargetEnvironment: target.TargetEnvironment, ReleaseKey: *key,
				SHA: *sha, ArtifactID: *artifact, DeployedAt: at.UTC()}
		}
		return target, err
	})
}

func (r *RollbackRequest) validate() error {
	r.Reason = strings.TrimSpace(r.Reason)
	switch {
	case !resourceID.MatchString(r.ArchiveID):
		return fmt.Errorf("%w: invalid archiveId", store.ErrInvalid)
	case !validText(r.Reason, maxRollbackReason):
		return fmt.Errorf("%w: reason is required and limited to %d characters", store.ErrInvalid, maxRollbackReason)
	case !r.DataCompatibilityAcknowledged:
		return fmt.Errorf("%w: dataCompatibilityAcknowledged must be true", store.ErrInvalid)
	case r.AbandonPublishID != "" && !resourceID.MatchString(r.AbandonPublishID):
		return fmt.Errorf("%w: invalid abandonPublishId", store.ErrInvalid)
	}
	return nil
}

func validText(value string, limit int) bool {
	return value != "" && utf8.RuneCountInString(value) <= limit && !strings.ContainsRune(value, 0)
}

func (s *Store) boardOfRollback(ctx context.Context, id string) (string, error) {
	if !resourceID.MatchString(id) {
		return "", store.ErrNotFound
	}
	var boardID string
	err := s.db.Pool().QueryRow(ctx, `SELECT board_id FROM release_rollbacks WHERE id=$1`, id).Scan(&boardID)
	return boardID, mapNotFound(err)
}

func (s *Store) abandonRollback(ctx context.Context, boardID, id, actor, reason string) (Rollback, error) {
	var abandoned Rollback
	err := s.withBoard(ctx, boardID, func(tx pgx.Tx) error {
		// 讓舊 worker 的回報失效，後續只清除退版暫存分支。
		var operationID string
		err := tx.QueryRow(ctx, `UPDATE release_rollbacks
			SET phase='abandoned', abandoned_at=clock_timestamp(), abandoned_by=$3, abandoned_reason=$4,
			    generation=generation+1, lease_until=NULL, next_attempt_at=clock_timestamp(), code='', reason=''
			WHERE board_id=$1 AND id=$2 AND phase='unknown' RETURNING operation_id`, boardID, id, actor, reason).Scan(&operationID)
		if errors.Is(err, pgx.ErrNoRows) {
			return &problem{"rollback_not_abandonable", "只有部署結果未知的退版可以放棄。"}
		}
		if err != nil {
			return err
		}
		if err := s.ledger.CloseDispatch(ctx, tx, boardID, operationID); err != nil {
			return err
		}
		if abandoned, err = s.readRollback(ctx, tx, boardID, id); err != nil {
			return err
		}
		return recordRollback(ctx, tx, abandoned, actor, governance.RollbackAbandoned)
	})
	return abandoned, err
}
