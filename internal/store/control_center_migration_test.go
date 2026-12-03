package store

import (
	"io/fs"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestPostgresUpgradeControlCenterFrom0021(t *testing.T) {
	db := openPostgresSchema(t)
	ctx := t.Context()
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(ctx, db.Pool(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `CREATE TABLE schema_migrations (
			name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
			return err
		}
		for _, file := range files {
			if file >= "migrations/0022_control_center.sql" {
				break
			}
			if file == "migrations/0006_environment_names.sql" {
				if _, err := tx.Exec(ctx, legacyEnvironmentData); err != nil {
					return err
				}
			}
			if err := applyMigration(ctx, tx, file); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `
			WITH author AS (
			    INSERT INTO users (display_name,email) VALUES ('CC03 migration','cc03@example.test') RETURNING id
			)
			INSERT INTO user_identities (issuer,subject,user_id)
			SELECT 'https://issuer.example.test','cc03',id FROM author;

			INSERT INTO deployment_line_configs (board_id,revision,topology)
			SELECT board_id,2,'{
			    "lines":[{"id":"staging","name":"Staging","stages":[{"id":"canary","name":"Canary",
			              "kind":"deploy","targetId":"canary"}]}],
			    "targets":[{"id":"canary","name":"Canary","environment":"staging/canary"}]
			}'::jsonb FROM deployment_line_configs WHERE revision=1;
			UPDATE boards SET lines_config_revision=2;

			WITH run AS (
			    INSERT INTO orchestration_runs (board_id, environment, target_environment, created_at, snapshot,
			        base_ref, preview_ref, candidate_sha, status, line_id, stage_id, target_id, config_revision)
			    SELECT id,'staging/canary','staging/canary',now(),'{"baseSha":"base"}'::jsonb,
			        'refs/heads/main','refs/heads/test/cc03-upgrade','candidate','succeeded','staging','canary','canary',2
			      FROM boards RETURNING *
			), dispatch AS (
			    INSERT INTO orchestration_dispatches (operation_id,board_id,run_id,candidate_ref,candidate_sha,
			        environment,target_environment,explicit_target,dispatch_started_at,closed_at)
			    SELECT 'old-configured', board_id,id,preview_ref,candidate_sha,environment,target_environment,true,now(),now()
			      FROM run RETURNING *
			)
			INSERT INTO orchestration_deployments (operation_id,status,started_at,finished_at,pipeline_id,deployment_id,evidence)
			SELECT operation_id,'succeeded',now(),now(),'301','401',jsonb_build_object(
			    'environment',environment,'sha',candidate_sha,'artifactId','old-artifact',
			    'pipeline',jsonb_build_object('id','301'),'deploymentId','401','deployedAt',now())
			  FROM dispatch;
		`)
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
	var historical, fabricatedCurrent, legacyArchive, namedUser, migrated bool
	err = db.Pool().QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM control_center_verified_deployments WHERE operation_id='old-configured'),
		       EXISTS (SELECT 1 FROM control_center_target_observations WHERE target_environment='staging/canary' AND state='confirmed'),
		       EXISTS (SELECT 1 FROM release_archive_ticket_cards WHERE ticket_key='REG-42'),
		       EXISTS (SELECT 1 FROM user_identities WHERE subject='cc03'),
		       EXISTS (SELECT 1 FROM schema_migrations WHERE name='0022_control_center.sql')
	`).Scan(&historical, &fabricatedCurrent, &legacyArchive, &namedUser, &migrated)
	if err != nil || !historical || fabricatedCurrent || !legacyArchive || !namedUser || !migrated {
		t.Fatalf("upgrade history=%v current=%v archive=%v named=%v migration=%v err=%v",
			historical, fabricatedCurrent, legacyArchive, namedUser, migrated, err)
	}
}
