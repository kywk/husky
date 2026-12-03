package artifacts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path"
	"time"

	"github.com/jackc/pgx/v5"
)

type Artifact struct {
	ID                   string    `json:"id"`
	BoardID              string    `json:"boardId"`
	RunID                string    `json:"runId"`
	CandidateID          string    `json:"candidateId"`
	TargetID             string    `json:"targetId"`
	OperationID          string    `json:"operationId"`
	PipelineID           string    `json:"pipelineId"`
	JobID                string    `json:"jobId"`
	CandidateSHA         string    `json:"candidateSha"`
	DeploymentArtifactID string    `json:"deploymentArtifactId,omitempty"`
	Path                 string    `json:"path"`
	Filename             string    `json:"filename"`
	SizeBytes            int64     `json:"sizeBytes"`
	SHA256               string    `json:"sha256"`
	ReceivedAt           time.Time `json:"receivedAt"`
	ExpiresAt            time.Time `json:"expiresAt"`
	State                string    `json:"state"`
}

type record struct {
	Artifact
	key string
}

const artifactProjection = `SELECT a.id::text, a.board_id::text, a.run_id::text, a.candidate_id::text,
	a.target_id, a.operation_id, a.pipeline_id, a.job_id, a.candidate_sha, a.path,
	a.size_bytes, a.sha256, a.received_at, a.expires_at,
	CASE WHEN a.expires_at <= statement_timestamp() THEN 'expired' ELSE a.state END,
	COALESCE(a.object_key::text, ''), COALESCE(d.evidence->>'artifactId', '')
	FROM deployment_artifacts a LEFT JOIN orchestration_deployments d
	ON d.operation_id = a.operation_id AND d.pipeline_id = a.pipeline_id AND d.status = 'succeeded'`

func readRecord(row pgx.Row) (record, error) {
	var r record
	err := row.Scan(&r.ID, &r.BoardID, &r.RunID, &r.CandidateID, &r.TargetID, &r.OperationID,
		&r.PipelineID, &r.JobID, &r.CandidateSHA, &r.Path, &r.SizeBytes, &r.SHA256,
		&r.ReceivedAt, &r.ExpiresAt, &r.State, &r.key, &r.DeploymentArtifactID)
	r.Filename = path.Base(r.Path)
	r.ReceivedAt, r.ExpiresAt = r.ReceivedAt.UTC(), r.ExpiresAt.UTC()
	return r, err
}

type upload struct {
	Artifact
	requestID string
}

const transferTimeout = 5 * time.Minute

func (s *Service) receive(ctx context.Context, u upload, src io.Reader) (result Artifact, created bool, err error) {
	var key string
	// Commit the lease before touching storage so a process crash leaves a known key.
	err = s.pool.QueryRow(ctx, `INSERT INTO deployment_artifact_staging (lease_until)
		VALUES (clock_timestamp() + INTERVAL '10 minutes') RETURNING object_key::text`).Scan(&key)
	if err != nil {
		return
	}
	defer func() {
		// A promoted key has no staging row, including when commit was ambiguous.
		if err == nil && created {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, _ = s.pool.Exec(cleanupCtx, `UPDATE deployment_artifact_staging SET lease_until = clock_timestamp() WHERE object_key = $1`, key)
	}()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var locked bool
		// Skip-locked cleanup cannot delete a key while its writer owns the row.
		if err := tx.QueryRow(ctx, `SELECT true FROM deployment_artifact_staging
			WHERE object_key = $1 AND lease_until > clock_timestamp() FOR UPDATE`, key).Scan(&locked); err != nil {
			return err
		}
		if err := s.stage(ctx, u, key, src); err != nil {
			return err
		}
		// Serialize identity resolution for uploads on the same operation, after streaming.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM orchestration_dispatches WHERE operation_id = $1 FOR NO KEY UPDATE`, u.OperationID); err != nil {
			return err
		}
		id, err := matchingReceipt(ctx, tx, u)
		if err != nil {
			return err
		}
		created = id == ""
		if created {
			id, err = s.promote(ctx, tx, u, key)
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO deployment_artifact_upload_ids (operation_id, job_id, upload_id, artifact_id)
			VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, u.OperationID, u.JobID, u.requestID, id); err != nil {
			return err
		}
		saved, err := readRecord(tx.QueryRow(ctx, artifactProjection+` WHERE a.id = $1`, id))
		result = saved.Artifact
		return err
	})
	return
}

type countedBody struct {
	io.Reader
	bytes int64
	err   error
}

func (r *countedBody) Read(buf []byte) (int, error) {
	n, err := r.Reader.Read(buf)
	r.bytes += int64(n)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}

func (s *Service) stage(ctx context.Context, u upload, key string, src io.Reader) error {
	hash := sha256.New()
	body := &countedBody{Reader: io.TeeReader(io.LimitReader(src, u.SizeBytes+1), hash)}
	err := s.objects.Put(ctx, key, body)
	if body.err != nil {
		return errChecksum
	}
	if err != nil {
		return errors.Join(errStorage, err)
	}
	if body.bytes > s.maxBytes {
		return errTooLarge
	}
	if body.bytes != u.SizeBytes || hex.EncodeToString(hash.Sum(nil)) != u.SHA256 {
		return errChecksum
	}
	return nil
}

func matchingReceipt(ctx context.Context, tx pgx.Tx, u upload) (string, error) {
	rows, err := tx.Query(ctx, `SELECT a.id::text, a.path, a.size_bytes, a.sha256
		FROM deployment_artifacts a LEFT JOIN deployment_artifact_upload_ids receipt
		ON (receipt.operation_id, receipt.job_id, receipt.artifact_id) = (a.operation_id, a.job_id, a.id) AND receipt.upload_id = $3
		WHERE a.operation_id = $1 AND a.job_id = $2 AND (a.path = $4 OR receipt.upload_id IS NOT NULL)`,
		u.OperationID, u.JobID, u.requestID, u.Path)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var id string
	for rows.Next() {
		var oldPath, digest string
		var size int64
		if err := rows.Scan(&id, &oldPath, &size, &digest); err != nil {
			return "", err
		}
		if oldPath != u.Path || size != u.SizeBytes || digest != u.SHA256 {
			return "", errContentConflict
		}
	}
	return id, rows.Err()
}

func (s *Service) promote(ctx context.Context, tx pgx.Tx, u upload, key string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `WITH received AS (SELECT clock_timestamp() AS at)
		INSERT INTO deployment_artifacts (board_id, run_id, candidate_id, target_id, operation_id, pipeline_id, job_id,
		candidate_sha, path, size_bytes, sha256, received_at, expires_at, state, object_key)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, at, at + $12 * INTERVAL '1 second', 'available', $13
		FROM received RETURNING id::text`, u.BoardID, u.RunID, u.CandidateID, u.TargetID, u.OperationID,
		u.PipelineID, u.JobID, u.CandidateSHA, u.Path, u.SizeBytes, u.SHA256, s.retention.Seconds(), key).Scan(&id)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `DELETE FROM deployment_artifact_staging WHERE object_key = $1`, key)
	return id, err
}
