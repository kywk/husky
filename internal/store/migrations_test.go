package store

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func openPostgresSchema(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("HUSKY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set HUSKY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := t.Context()
	admin, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("husky_store_test_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Pool().Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Pool().Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config := admin.Pool().Config()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	db := &Store{pool: pool}
	t.Cleanup(db.Close)
	return db
}

func TestPostgresUpgradeEnvironmentNames(t *testing.T) {
	ctx := t.Context()
	db := openPostgresSchema(t)
	pool := db.Pool()
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `CREATE TABLE schema_migrations (
			name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
			return err
		}
		for _, file := range files {
			if file >= "migrations/0006_environment_names.sql" {
				break
			}
			if err := applyMigration(ctx, tx, file); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, legacyEnvironmentData)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := db.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}

	checks := []struct{ name, query, want string }{
		{"list and card", `SELECT l.kind || ':' || c.branch_ref
			FROM board_lists l JOIN cards c ON c.list_id = l.id WHERE l.position = 2`, "sit:refs/heads/ticket/REG-42"},
		{"queued environment", `SELECT environment FROM orchestration_queue`, "SIT"},
		{"upstream", `SELECT upstream || ':' || upstream_operation_id FROM orchestration_targets WHERE environment = 'SIT'`, "UAT:legacy-reg"},
		{"wait for upstream", `SELECT upstream_wait FROM orchestration_targets WHERE environment = 'DEV'`, "等待 SIT"},
		{"custom mapping", `SELECT state || ':' || target_environment FROM orchestration_targets WHERE environment = 'SIT'`, "confirmed:stage/qa"},
		{"legacy default mapping", `SELECT state || ':' || target_environment FROM orchestration_targets WHERE environment = 'UAT'`, "confirmed:REG"},
		{"new database defaults", `SELECT column_default FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'boards' AND column_name = 'uat_environment'`, "'UAT'::text"},
		{"deployment line mapping", `SELECT concat_ws(':', b.lines_config_revision, config.topology#>>'{lines,0,id}', t->>'environment')
			FROM boards b JOIN deployment_line_configs config ON (config.board_id, config.revision) = (b.id, b.lines_config_revision)
			CROSS JOIN LATERAL jsonb_array_elements(config.topology->'targets') t WHERE t->>'id' = 'sit'`, "1:default:stage/qa"},
		{"legacy assignment identity", `SELECT concat_ws(':', a.line_id, a.stage_id, a.position, c.branch_ref)
			FROM deployment_line_assignments a JOIN cards c ON (c.board_id, c.id, c.list_id) = (a.board_id, a.card_id, a.legacy_list_id)`,
			"default:sit:0:refs/heads/ticket/REG-42"},
		{"legacy batch scope", `SELECT concat_ws(':', l.release_key, batch.line_id, batch.stage_id, batch.release_stage_id)
			FROM deployment_line_release_batches batch JOIN board_lists l ON (l.board_id, l.id) = (batch.board_id, batch.list_id)`,
			"v1:default:uat:release"},
		{"historical run provenance", `SELECT count(*)::text FROM orchestration_runs WHERE config_revision IS NULL`, "2"},
		{"historical runs and dispatches use the legacy CI protocol", `SELECT CONCAT(
			(SELECT count(*) FROM orchestration_runs WHERE target_config IS NULL), ':',
			(SELECT count(*) FROM orchestration_dispatches WHERE target_config IS NULL), ':',
			(SELECT count(*) FROM release_approvals WHERE target_configs IS NULL))`, "2:2:1"},
		{"no retroactive webhook delivery", `SELECT concat_ws(':', (SELECT count(*) FROM deployment_webhook_endpoints),
			(SELECT count(*) FROM deployment_webhook_events), (SELECT count(*) FROM deployment_webhook_deliveries))`, "0:0:0"},
		{"open ref sync", `SELECT concat_ws(':', environment, preview_ref, success_ref, fixed_ref_expected_sha)
			FROM orchestration_runs WHERE status = 'ref_sync_pending'`, "SIT:refs/heads/preview/qas/legacy:refs/heads/husky/qas:previous-sha"},
		{"GitLab scan schedule backfill", `SELECT count(*)::text FROM gitlab_sync_state s JOIN boards b ON b.id = s.board_id
			WHERE b.name = 'Legacy board' AND s.next_scan_at <= now() AND s.last_successful_scan_at IS NULL`, "1"},
		{"pinned dispatch", `SELECT environment || ':' || target_environment || ':' || candidate_ref FROM orchestration_dispatches
			WHERE operation_id = 'legacy-qas' AND dispatch_started_at IS NOT NULL`, "SIT:stage/qa:refs/heads/preview/qas/legacy"},
		{"previously claimed dispatch has unknown outcome", `SELECT count(*)::text FROM orchestration_dispatches
			WHERE operation_id = 'legacy-qas' AND dispatch_started_at IS NOT NULL AND rejection_code IS NULL`, "1"},
		{"SIT deployment proof", `SELECT version->>'environment' FROM orchestration_versions WHERE operation_id = 'legacy-qas'`, "SIT"},
		{"UAT deployment proof", `SELECT version->>'environment' FROM orchestration_versions WHERE operation_id = 'legacy-reg'`, "UAT"},
		{"approval proof", `SELECT uat_deployment->>'environment' FROM release_approvals`, "UAT"},
		{"legacy rollback-capable current pointer", `SELECT string_agg(
			concat_ws(':', target_environment, state, current_operation_id), ',' ORDER BY target_environment COLLATE "C")
			FROM control_center_target_observations WHERE source = 'legacy'`, "REG:confirmed:legacy-reg,stage/qa:confirmed:legacy-qas"},
		{"archive without a matching production dispatch", `SELECT count(*)::text FROM control_center_verified_deployments
			WHERE publication`, "0"},
		{"historical card move actor", `SELECT actor_id FROM card_moves`, "development-admin"},
		{"historical approval actor", `SELECT actor_id FROM release_approvals`, "qa"},
		{"historical publish requester", `SELECT requested_by FROM release_publish_jobs`, "development-admin"},
		{"historical archive actors", `SELECT concat_ws(':', snapshot#>>'{approval,actorId}', snapshot->>'publishedBy')
			FROM release_archives`, "qa:development-admin"},
		{"publish candidate", `SELECT candidate#>>'{uatDeployment,environment}' FROM release_publish_jobs
			WHERE NOT (candidate ? 'regDeployment')`, "UAT"},
		{"archive evidence", `SELECT concat_ws(':', snapshot#>>'{uatDeployment,environment}', snapshot#>>'{uatDeployment,artifactId}',
			 snapshot#>>'{productionDeployment,environment}') FROM release_archives WHERE NOT (snapshot ? 'regDeployment')`, "UAT:artifact-REG:PROD"},
		{"historical archive ticket cards", `SELECT string_agg(concat_ws(':', c.position, c.ticket_key, c.branch_ref), ',' ORDER BY c.position)
			FROM release_archive_ticket_cards c JOIN release_archives a ON (a.board_id, a.id) = (c.board_id, c.archive_id)`,
			"1:REG-42:refs/heads/ticket/REG-42-web,3:REG-42:refs/heads/ticket/REG-42-worker"},
		{"historical cards start without comments", `SELECT count(*)::text FROM card_comments`, "0"},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			var got string
			err := pool.QueryRow(t.Context(), check.query).Scan(&got)
			if err != nil || got != check.want {
				t.Fatalf("got %q, want %q (error: %v)", got, check.want, err)
			}
		})
	}
}

const legacyEnvironmentData = `
WITH workspace AS (
    INSERT INTO workspaces (name) VALUES ('Upgrade') RETURNING id
), instance AS (
    INSERT INTO provider_instances (provider, base_url) VALUES ('gitlab', 'https://gitlab.example') RETURNING id
), connection AS (
    INSERT INTO connections (workspace_id, instance_id, credential_ref)
    SELECT workspace.id, instance.id, 'env:TEST_GITLAB_TOKEN' FROM workspace, instance RETURNING *
), repo AS (
    INSERT INTO repositories (workspace_id, instance_id, connection_id, project_id)
    SELECT workspace_id, instance_id, id, '42' FROM connection RETURNING *
)
INSERT INTO boards (workspace_id, repository_id, name, qas_environment)
SELECT workspace_id, id, 'Legacy board', 'stage/qa' FROM repo;

INSERT INTO board_lists (board_id, kind, position, release_key)
SELECT b.id, l.kind, l.position, l.release_key FROM boards b
CROSS JOIN (VALUES ('local', 0, NULL), ('dev', 1, NULL), ('qas', 2, NULL), ('release', 3, 'v1')) l(kind, position, release_key);

INSERT INTO cards (board_id, list_id, branch_ref, sha, position)
SELECT board_id, id, 'refs/heads/ticket/REG-42', 'card-sha', 0 FROM board_lists WHERE kind = 'qas';
INSERT INTO card_moves (board_id, board_revision, card_id, actor_id, from_list_id, to_list_id, from_position, to_position, moved_at)
SELECT c.board_id, 1, c.id, 'development-admin', l.id, c.list_id, 0, c.position, now()
FROM cards c JOIN board_lists l ON l.board_id = c.board_id AND l.kind = 'local';
INSERT INTO rebuild_intents (board_id, list_id, target_revision, first_changed_at, last_changed_at, ready_at)
SELECT board_id, id, revision, now(), now(), now() FROM board_lists WHERE kind = 'qas';

INSERT INTO orchestration_runs (board_id, list_id, release_key, environment, created_at, snapshot, base_ref,
    preview_ref, candidate_sha, status, fixed_ref_expected_sha)
SELECT board_id, id, COALESCE(release_key, ''), r.environment, now(), '{"listRevision":1,"baseSha":"base","cards":[]}',
       'refs/heads/main', r.preview_ref, r.sha, r.status, r.expected_sha
FROM board_lists
JOIN (VALUES
    ('qas', 'QAS', 'refs/heads/preview/qas/legacy', 'sit-sha', 'ref_sync_pending', 'previous-sha'),
    ('release', 'REG', 'refs/heads/preview/release/v1/legacy', 'uat-sha', 'succeeded', NULL)
) r(kind, environment, preview_ref, sha, status, expected_sha) USING (kind);

INSERT INTO orchestration_dispatches (operation_id, board_id, run_id, candidate_ref, candidate_sha,
    environment, target_environment, dispatch_started_at, closed_at)
SELECT 'legacy-' || lower(environment), board_id, id, preview_ref, candidate_sha,
       environment, CASE environment WHEN 'QAS' THEN 'stage/qa' ELSE 'REG' END, now(), now()
FROM orchestration_runs;

INSERT INTO orchestration_deployments (operation_id, status, started_at, deployment_id, evidence)
SELECT operation_id, 'succeeded', now(), operation_id, jsonb_build_object(
    'environment', environment, 'sha', candidate_sha, 'artifactId', 'artifact-REG', 'deploymentId', operation_id,
    'pipeline', jsonb_build_object('id', '1', 'url', 'https://gitlab.example/pipelines/1'), 'deployedAt', now())
FROM orchestration_dispatches;

INSERT INTO orchestration_environments (board_id, environment, state, current_operation_id, last_success_operation_id,
    active_run_id, observed_target, observation_at)
SELECT board_id, environment, 'confirmed', operation_id, operation_id,
       CASE WHEN environment = 'QAS' THEN run_id END, target_environment, NULL
FROM orchestration_dispatches;

INSERT INTO release_approvals (board_id, list_id, release_key, run_id, candidate_sha, artifact_id, actor_id, reg_deployment)
SELECT r.board_id, r.list_id, r.release_key, r.id::text, r.candidate_sha, d.evidence->>'artifactId', 'qa', d.evidence
FROM orchestration_runs r JOIN orchestration_dispatches op ON r.id = op.run_id
JOIN orchestration_deployments d USING (operation_id) WHERE r.environment = 'REG';

INSERT INTO release_publish_jobs (board_id, list_id, approval_id, run_id, artifact_id, requested_by, candidate, phase, main_sha)
SELECT board_id, list_id, id, run_id, artifact_id, 'development-admin', jsonb_build_object('regDeployment', reg_deployment),
       'complete', candidate_sha FROM release_approvals;

INSERT INTO release_archives (id, board_id, list_id, published_at, snapshot)
SELECT j.id, j.board_id, j.list_id, now(), j.candidate || jsonb_build_object(
    'publishedBy', j.requested_by, 'approval', jsonb_build_object('actorId', a.actor_id)
) || '{
    "releaseKey":"v1", "productionDeployment":{"environment":"PROD"},
    "cards":[
        {"ticketKey":"REG-42","branchRef":"refs/heads/ticket/REG-42-web","sha":"archived-web"},
        {"branchRef":"refs/heads/ticket/unidentified","sha":"archived-unknown"},
        {"ticketKey":"REG-42","branchRef":"refs/heads/ticket/REG-42-worker","sha":"archived-worker"}
    ]
}'
FROM release_publish_jobs j JOIN release_approvals a ON a.id = j.approval_id;
`
