package artifacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"husky/internal/domain"
	"husky/internal/server"
)

const (
	defaultMaxBytes  = 100 << 20
	defaultRetention = 30 * 24 * time.Hour
)

var (
	errStorage         = errors.New("artifact storage unavailable")
	errPending         = errors.New("artifact operation pending")
	errPlatform        = errors.New("artifact platform unavailable")
	errChecksum        = errors.New("artifact length or digest mismatch")
	errContentConflict = errors.New("artifact content conflict")
	errTooLarge        = errors.New("artifact too large")
	errExpired         = errors.New("artifact expired")
	uuidText           = regexp.MustCompile(`(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	digestText         = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type JobIdentity struct {
	ProjectID   string
	PipelineID  string
	JobID       string
	Ref         string
	SHA         string
	Environment string
}

type Runner interface {
	Authenticate(ctx context.Context, issuer, audience, raw string) (JobIdentity, error)
	MatchesJob(ctx context.Context, repo domain.RepositoryID, issuer string, job JobIdentity, name string) (bool, error)
}

type Service struct {
	pool      *pgxpool.Pool
	objects   Objects
	runner    Runner
	audience  string
	maxBytes  int64
	retention time.Duration
	replica   string
}

func FromEnvironment(pool *pgxpool.Pool, runner Runner) (*Service, error) {
	s := &Service{pool: pool, runner: runner, maxBytes: defaultMaxBytes, retention: defaultRetention}
	s.audience = strings.TrimSpace(os.Getenv("HUSKY_ARTIFACT_AUDIENCE"))
	if raw := os.Getenv("HUSKY_ARTIFACT_MAX_BYTES"); raw != "" {
		size, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || size <= 0 || size == 1<<63-1 {
			return nil, errors.New("HUSKY_ARTIFACT_MAX_BYTES must be a positive byte count")
		}
		s.maxBytes = size
	}
	if raw := os.Getenv("HUSKY_ARTIFACT_RETENTION"); raw != "" {
		retention, err := time.ParseDuration(raw)
		if err != nil || retention < time.Second {
			return nil, errors.New("HUSKY_ARTIFACT_RETENTION must be a Go duration of at least 1s")
		}
		s.retention = retention
	}
	if dir := os.Getenv("HUSKY_ARTIFACT_DIRECTORY"); dir != "" {
		rootID := strings.TrimSpace(os.Getenv("HUSKY_ARTIFACT_ROOT_ID"))
		if rootID == "" && os.Getenv("HUSKY_HA_ENABLED") == "true" {
			return nil, errors.New("HUSKY_HA_ENABLED requires HUSKY_ARTIFACT_ROOT_ID for the shared artifact root")
		}
		objects, err := openRoot(dir, rootID)
		if err != nil {
			return nil, fmt.Errorf("open artifact storage: %w", err)
		}
		s.objects = objects
		s.replica = replicaName()
		if rootID != "" && pool != nil {
			if err := s.publishProbe(context.Background(), objects); err != nil {
				return nil, fmt.Errorf("artifact root probe: %w", err)
			}
		}
	} else if s.audience != "" {
		return nil, errors.New("HUSKY_ARTIFACT_AUDIENCE requires HUSKY_ARTIFACT_DIRECTORY")
	}
	return s, nil
}

type scope struct {
	boardID, runID, candidateID, ref, sha, environment, pipelineID, issuer string
	repo                                                                   domain.RepositoryID
	started, rejected                                                      bool
	target                                                                 struct {
		TargetID    string `json:"targetId"`
		Environment string `json:"environment"`
		CI          struct {
			DeploymentJob string   `json:"deploymentJob"`
			ArtifactPaths []string `json:"artifactPaths"`
		} `json:"ci"`
	}
}

func (s *Service) scope(ctx context.Context, operationID string) (scope, error) {
	var op scope
	var target []byte
	// A publication may still only have a pipeline in the persisted release job.
	// An ordinary configured run can resolve its immutable topology revision.
	err := s.pool.QueryRow(ctx, `
		SELECT d.board_id::text, d.run_id::text, COALESCE(r.candidate_run_id, r.id)::text,
		       d.candidate_ref, d.candidate_sha, d.target_environment, instance.base_url,
		       instance.provider, instance.id::text, repo.project_id,
		       d.dispatch_started_at IS NOT NULL, d.rejection_code IS NOT NULL,
		       COALESCE(NULLIF(attempt.pipeline_id, ''), publication.pipeline_id, ''),
		       COALESCE(NULLIF(to_jsonb(d)->'target_config', 'null'::jsonb), pinned.target, '{}'::jsonb)
		  FROM orchestration_dispatches d
		  JOIN orchestration_runs r ON (r.board_id, r.id) = (d.board_id, d.run_id)
		  JOIN boards b ON b.id = d.board_id
		  JOIN repositories repo ON repo.id = b.repository_id
		  JOIN provider_instances instance ON instance.id = repo.instance_id
		  LEFT JOIN orchestration_deployments attempt ON attempt.operation_id = d.operation_id
		  LEFT JOIN LATERAL (
		      SELECT entry.attempt->'pipeline'->>'id' AS pipeline_id
		        FROM release_publish_jobs AS job CROSS JOIN LATERAL jsonb_array_elements(job.deployments) AS entry(attempt)
		       WHERE job.board_id = d.board_id AND job.list_id = r.list_id AND job.run_id = d.run_id::text
		         AND entry.attempt->>'operationId' = d.operation_id
		  ) publication ON d.publication AND COALESCE(attempt.pipeline_id, '') = ''
		  LEFT JOIN LATERAL (
		      SELECT jsonb_build_object('targetId', r.target_id, 'environment', item.data->>'environment', 'ci', item.data->'ci') AS target
		        FROM deployment_line_configs cfg CROSS JOIN LATERAL jsonb_array_elements(cfg.topology->'targets') item(data)
		       WHERE (cfg.board_id, cfg.revision) = (d.board_id, r.config_revision) AND item.data->>'id' = r.target_id
		  ) pinned ON NOT d.publication AND NOT (to_jsonb(d) ? 'target_config')
		 WHERE d.operation_id = $1`, operationID).Scan(&op.boardID, &op.runID, &op.candidateID, &op.ref,
		&op.sha, &op.environment, &op.issuer, &op.repo.Provider, &op.repo.Instance, &op.repo.ProjectID,
		&op.started, &op.rejected, &op.pipelineID, &target)
	if err != nil {
		return op, err
	}
	return op, json.Unmarshal(target, &op.target)
}

func (s *Service) authorizeUpload(ctx context.Context, opID, raw, filePath string) (scope, JobIdentity, error) {
	op, err := s.scope(ctx, opID)
	if errors.Is(err, pgx.ErrNoRows) {
		return op, JobIdentity{}, server.ErrUnauthenticated
	}
	if err != nil {
		return op, JobIdentity{}, err
	}
	identity, err := s.runner.Authenticate(ctx, op.issuer, s.audience, raw)
	if err != nil {
		return op, identity, server.ErrUnauthenticated
	}
	if op.repo.Provider != "gitlab" || op.rejected || identity.ProjectID != op.repo.ProjectID || identity.Ref != op.ref ||
		!strings.EqualFold(identity.SHA, op.sha) || identity.Environment != op.environment ||
		op.target.Environment != op.environment || op.target.TargetID == "" || op.target.CI.DeploymentJob == "" ||
		!slices.Contains(op.target.CI.ArtifactPaths, filePath) {
		return op, identity, server.ErrForbidden
	}
	if !op.started || op.pipelineID == "" {
		return op, identity, errPending
	}
	if identity.PipelineID != op.pipelineID {
		return op, identity, server.ErrForbidden
	}
	matches, err := s.runner.MatchesJob(ctx, op.repo, op.issuer, identity, op.target.CI.DeploymentJob)
	if err != nil {
		return op, identity, errors.Join(errPlatform, err)
	}
	if !matches {
		return op, identity, server.ErrForbidden
	}
	return op, identity, nil
}

func validPath(name string) bool {
	if name == "" || len(name) > 1024 || !utf8.ValidString(name) || strings.ContainsRune(name, '\\') ||
		strings.ContainsFunc(name, unicode.IsControl) || (len(name) >= 2 && name[1] == ':') {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}
