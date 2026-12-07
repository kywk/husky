package release

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/store"
	"husky/internal/webhooks"
)

type DeploymentLedger interface {
	RegisterDispatch(context.Context, pgx.Tx, string, provider.DeploymentRequest) error
	CloseDispatch(context.Context, pgx.Tx, string, string) error
	RecordPublicationEvidence(context.Context, pgx.Tx, string, domain.DeploymentAttempt) error
	RecordPublicationAttempt(context.Context, pgx.Tx, string, domain.DeploymentAttempt) error
}

type Store struct {
	db              *store.Store
	ledger          DeploymentLedger
	rollbackEnabled bool
}

func NewStore(db *store.Store, ledger DeploymentLedger) *Store {
	return &Store{db: db, ledger: ledger}
}

func NewWorker(state *Store, refs RefLookup, git Git, ci provider.CI, options WorkerOptions) *Worker {
	return &Worker{state: state, refs: refs, git: git, ci: ci, options: options.withDefaults()}
}

const jobFields = `id, board_id, list_id, approval_id, run_id, artifact_id, requested_by,
	requested_at, candidate, deployments, phase, main_sha, code, reason, next_attempt_at, generation`

var resourceID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

func scanJob(row pgx.Row) (job, error) {
	var j job
	err := row.Scan(&j.ID, &j.BoardID, &j.ReleaseListID, &j.ApprovalID, &j.RunID, &j.ArtifactID, &j.RequestedBy,
		&j.RequestedAt, &j.candidate, &j.deployments, &j.phase, &j.MainSHA, &j.Code, &j.Reason, &j.nextAttempt, &j.generation)
	return j, err
}

func (s *Store) boardOfRelease(ctx context.Context, id string) (string, error) {
	if !resourceID.MatchString(id) {
		return "", store.ErrNotFound
	}
	var boardID string
	err := s.db.Pool().QueryRow(ctx, `SELECT board_id FROM board_lists WHERE id=$1 AND kind='release'`, id).Scan(&boardID)
	return boardID, mapNotFound(err)
}

func (s *Store) readPublish(ctx context.Context, id string) (Publish, error) {
	if !resourceID.MatchString(id) {
		return Publish{}, store.ErrNotFound
	}
	j, err := scanJob(s.db.Pool().QueryRow(ctx, `SELECT `+jobFields+` FROM release_publish_jobs WHERE id=$1`, id))
	return j.view(), mapNotFound(err)
}

// claim 取得一個到期且未被租用的工作；lease 須長於步驟時限。
// 已放棄的工作僅在待清理暫存分支時有排程。
func (s *Store) claim(ctx context.Context, lease time.Duration) (*job, error) {
	j, err := scanJob(s.db.Pool().QueryRow(ctx, `UPDATE release_publish_jobs
		SET generation=generation+1, lease_until=clock_timestamp()+make_interval(secs => $1)
		WHERE id=(SELECT id FROM release_publish_jobs
			WHERE next_attempt_at <= clock_timestamp() AND (lease_until IS NULL OR lease_until <= clock_timestamp())
			AND phase NOT IN ('complete','revalidation_required')
			ORDER BY next_attempt_at,id FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING `+jobFields, lease.Seconds()))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &j, err
}

func (s *Store) target(ctx context.Context, boardID string) (target, error) {
	binding, err := s.db.BindingByBoard(ctx, boardID)
	if err != nil {
		return target{}, err
	}
	return target{repo: binding.Board.Repository.RepositoryID,
		productionEnvironment: binding.Settings.ProductionEnvironment}, nil
}

func (s *Store) withBoard(ctx context.Context, boardID string, use func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.db.Pool(), func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, `SELECT id FROM boards WHERE id=$1 FOR UPDATE`, boardID).Scan(&id); err != nil {
			return mapNotFound(err)
		}
		return use(tx)
	})
}

func readList(ctx context.Context, tx pgx.Tx, boardID, listID string) (list releaseList, archived bool, err error) {
	err = tx.QueryRow(ctx, `SELECT id,kind,release_key,revision,archived_at IS NOT NULL FROM board_lists
		WHERE id=$1 AND board_id=$2 AND kind='release'`, listID, boardID).
		Scan(&list.ID, &list.Kind, &list.ReleaseKey, &list.Revision, &archived)
	if err != nil || archived {
		return list, archived, mapNotFound(err)
	}
	list.binding, err = readBatchBinding(ctx, tx, boardID, listID, nil)
	if err != nil {
		return list, false, err
	}
	if list.binding != nil {
		list.Cards, err = readBatchCards(ctx, tx, boardID, listID, *list.binding)
		return list, false, err
	}
	rows, err := tx.Query(ctx, `SELECT id,branch_ref,ticket_key,sha,branch_present FROM cards
		WHERE board_id=$1 AND list_id=$2 AND archived_at IS NULL ORDER BY position,id`, boardID, listID)
	if err != nil {
		return list, false, err
	}
	list.Cards, err = pgx.CollectRows(rows, scanCard)
	return list, false, err
}

func scanCard(row pgx.CollectableRow) (domain.Card, error) {
	var card domain.Card
	err := row.Scan(&card.ID, &card.BranchRef, &card.TicketKey, &card.SHA, &card.BranchPresent)
	return card, err
}

func (s *Store) prepareMain(ctx context.Context, j job) error {
	return s.withBoard(ctx, j.BoardID, func(tx pgx.Tx) error {
		list, archived, err := readList(ctx, tx, j.BoardID, j.ReleaseListID)
		if err != nil {
			return err
		}
		if archived || !j.matchesCurrentList(list) {
			return errCandidateChanged
		}
		baseRef, targets, err := readApprovalTargets(ctx, tx, j.BoardID, list, j.RunID)
		if err != nil {
			return err
		}
		var environment string
		if targets.Production != nil {
			environment = targets.Production.Environment
		}
		if baseRef != j.candidate.BaseRef || environment != j.candidate.ProductionEnvironment ||
			!j.candidate.Approval.Targets.compatible(targets) {
			return errCandidateChanged
		}
		tag, err := tx.Exec(ctx, `UPDATE release_publish_jobs SET phase='applying_main'
			WHERE id=$1 AND generation=$2 AND lease_until>clock_timestamp()`, j.ID, j.generation)
		return checkLease(tag.RowsAffected(), err)
	})
}

func (s *Store) markMainApplied(ctx context.Context, j job) error {
	now := time.Now()
	j.phase, j.MainSHA, j.nextAttempt = phaseMainApplied, j.candidate.Approval.SHA, &now
	j.Code, j.Reason = "", ""
	return s.withBoard(ctx, j.BoardID, func(tx pgx.Tx) error {
		if err := saveJob(ctx, tx, j); err != nil {
			return err
		}
		if j.MainSHA != j.candidate.Snapshot.BaseSHA {
			return queueRebuilds(ctx, tx, j.BoardID, nil, &j.ReleaseListID, now)
		}
		return nil
	})
}

func (s *Store) revalidate(ctx context.Context, j job, issue *problem) error {
	j.phase, j.nextAttempt, j.Code, j.Reason = phaseRevalidation, nil, issue.Code, issue.Reason
	return s.withBoard(ctx, j.BoardID, func(tx pgx.Tx) error {
		if err := saveJob(ctx, tx, j); err != nil {
			return err
		}
		if issue == errMainChanged {
			return queueRebuilds(ctx, tx, j.BoardID, nil, nil, time.Now())
		}
		return queueRebuilds(ctx, tx, j.BoardID, &j.ReleaseListID, nil, time.Now())
	})
}

func queueRebuilds(ctx context.Context, tx pgx.Tx, boardID string, only, except *string, changedAt time.Time) error {
	rows, err := tx.Query(ctx, `SELECT id FROM board_lists
		WHERE board_id=$1 AND kind<>'local' AND archived_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM deployment_line_release_batches batch
		  WHERE batch.board_id = board_lists.board_id AND batch.list_id = board_lists.id
		    AND (batch.line_id,batch.stage_id) <> ('default','uat'))
		AND ($2::uuid IS NULL OR id=$2) AND ($3::uuid IS NULL OR id<>$3) ORDER BY position`, boardID, only, except)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := store.QueueRebuild(ctx, tx, boardID, id, changedAt); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		SELECT queue_deployment_line_rebuild($1, destination.line_id, destination.stage_id, destination.list_id, $4)
		FROM (
		    SELECT s.line_id, s.stage_id, NULL::uuid AS list_id
		    FROM deployment_line_stages s
		    WHERE s.board_id = $1 AND s.kind = 'deploy' AND (s.line_id, s.stage_id) <> ('default', 'uat')
		      AND $2::uuid IS NULL
		    UNION ALL
		    SELECT batch.line_id, batch.stage_id, batch.list_id
		    FROM deployment_line_release_batches batch JOIN board_lists l ON (l.board_id,l.id) = (batch.board_id,batch.list_id)
		    WHERE batch.board_id = $1 AND l.archived_at IS NULL
		      AND ($2::uuid IS NULL OR batch.list_id = $2) AND ($3::uuid IS NULL OR batch.list_id <> $3)
		) destination
	`, boardID, only, except, changedAt)
	return err
}

func (s *Store) registerDeployment(ctx context.Context, j job, request provider.DeploymentRequest) error {
	now := time.Now()
	j.deployments = append(j.deployments, domain.DeploymentAttempt{
		OperationID: request.OperationID, Status: domain.DeploymentPending, StartedAt: now,
	})
	j.phase, j.nextAttempt, j.Code, j.Reason = phaseDeploying, &now, "", ""
	return pgx.BeginFunc(ctx, s.db.Pool(), func(tx pgx.Tx) error {
		if err := s.ledger.RegisterDispatch(ctx, tx, j.BoardID, request); err != nil {
			return err
		}
		return saveJob(ctx, tx, j)
	})
}

func (s *Store) saveProgress(ctx context.Context, j job, operationToClose string) error {
	if operationToClose == "" {
		return saveJob(ctx, s.db.Pool(), j)
	}
	return pgx.BeginFunc(ctx, s.db.Pool(), func(tx pgx.Tx) error {
		if err := s.ledger.CloseDispatch(ctx, tx, j.BoardID, operationToClose); err != nil {
			return err
		}
		last := j.deployments[len(j.deployments)-1]
		if j.phase == phaseArchiving {
			if err := s.ledger.RecordPublicationEvidence(ctx, tx, j.BoardID, last); err != nil {
				return err
			}
			// 正式部署成功即解除該目標的退版保留。
			if err := releaseRollbackHold(ctx, tx, j.BoardID, last.OperationID); err != nil {
				return err
			}
			evidence := last.Evidence
			last.FinishedAt, last.Pipeline, last.DeploymentID = &evidence.DeployedAt, &evidence.Pipeline, evidence.DeploymentID
		}
		if j.phase == phaseArchiving || j.Code == "production_failed" || j.Code == "production_dispatch_rejected" {
			var targetID string
			if binding := j.candidate.Approval.Batch; binding != nil {
				targetID = binding.ProductionTargetID
			}
			if err := webhooks.RecordDeployment(ctx, tx, last, targetID); err != nil {
				return err
			}
		}
		return saveJob(ctx, tx, j)
	})
}

type execution interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func saveJob(ctx context.Context, db execution, j job) error {
	deployments := j.deployments
	if deployments == nil {
		deployments = []domain.DeploymentAttempt{}
	}
	tag, err := db.Exec(ctx, `UPDATE release_publish_jobs
		SET phase=$3, main_sha=$4, deployments=$5, code=$6, reason=$7, next_attempt_at=$8, lease_until=NULL
		WHERE id=$1 AND generation=$2 AND lease_until>clock_timestamp()`,
		j.ID, j.generation, j.phase, j.MainSHA, deployments, j.Code, j.Reason, j.nextAttempt)
	return checkLease(tag.RowsAffected(), err)
}

func checkLease(changed int64, err error) error {
	if err != nil {
		return err
	}
	if changed != 1 {
		return errLeaseLost
	}
	return nil
}

func mapNotFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

func (s *Store) finishArchive(ctx context.Context, j job, evidence *domain.DeploymentEvidence) error {
	if j.MainSHA != j.candidate.Approval.SHA || (j.candidate.ProductionEnvironment != "" &&
		!matchesEvidence(evidence, j.productionEvidenceEnvironment(), j.MainSHA, j.ArtifactID)) {
		return fmt.Errorf("publish job %s lacks the required archive evidence", j.ID)
	}
	return s.withBoard(ctx, j.BoardID, func(tx pgx.Tx) error {
		at := time.Now().UTC().Truncate(time.Microsecond)
		snapshot := j.archive(at, evidence)
		j.phase, j.nextAttempt, j.Code, j.Reason = phaseComplete, nil, "", ""
		if err := saveJob(ctx, tx, j); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO release_archives (id,board_id,list_id,published_at,snapshot)
			VALUES ($1,$2,$3,$4,$5)`, j.ID, j.BoardID, j.ReleaseListID, at, snapshot)
		if err != nil {
			return err
		}
		if err := archiveList(ctx, tx, j, snapshot); err != nil {
			return err
		}
		return nil
	})
}

func archiveList(ctx context.Context, tx pgx.Tx, j job, snapshot Archive) error {
	_, err := tx.Exec(ctx, `UPDATE cards c SET archived_at=$3
		WHERE c.board_id=$1 AND c.archived_at IS NULL
		  AND (c.list_id=$2 OR ($5 AND EXISTS (SELECT 1 FROM board_lists l
		    WHERE l.board_id = c.board_id AND l.id = c.list_id AND l.kind = 'local')))
		  AND NOT EXISTS (SELECT 1 FROM deployment_line_assignments a
		    WHERE a.board_id=c.board_id AND a.card_id=c.id AND a.release_list_id IS DISTINCT FROM $2)
		  AND EXISTS (
			SELECT 1 FROM jsonb_to_recordset($4::jsonb) AS item("cardId" uuid, "branchRef" text, sha text)
			WHERE item."cardId"=c.id AND item."branchRef"=c.branch_ref AND item.sha=c.sha
		)`, j.BoardID, j.ReleaseListID, snapshot.PublishedAt, snapshot.Cards, j.candidate.Approval.Batch != nil)
	if err != nil {
		return err
	}
	// New commits and cards assigned to other stages stay active after publication.
	_, err = tx.Exec(ctx, `WITH local AS (
		SELECT l.id, COALESCE(MAX(c.position)+1,0) AS first_position FROM board_lists l
		LEFT JOIN cards c ON c.list_id=l.id AND c.archived_at IS NULL
		WHERE l.board_id=$1 AND l.kind='local' GROUP BY l.id
	), remaining AS (
		SELECT id, row_number() OVER (ORDER BY position,id)-1 AS card_offset FROM cards
		WHERE board_id=$1 AND list_id=$2 AND archived_at IS NULL
	), moved AS (
		UPDATE cards c SET list_id=local.id, position=local.first_position+remaining.card_offset
		FROM local,remaining WHERE c.id=remaining.id RETURNING c.list_id
	)
	UPDATE board_lists SET revision=revision+1 WHERE id IN (SELECT list_id FROM moved)`, j.BoardID, j.ReleaseListID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE board_lists SET archived_at=$3,revision=revision+1 WHERE board_id=$1 AND id=$2`,
		j.BoardID, j.ReleaseListID, snapshot.PublishedAt); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM rebuild_intents WHERE board_id=$1 AND list_id=$2`, j.BoardID, j.ReleaseListID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE boards SET revision=revision+1 WHERE id=$1`, j.BoardID)
	return err
}
