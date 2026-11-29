CREATE INDEX orchestration_runs_legacy_list_latest
    ON orchestration_runs (board_id, list_id, created_at DESC, id DESC)
    WHERE line_id IS NULL;

CREATE INDEX orchestration_failed_deployments_activity
    ON orchestration_deployments ((COALESCE(finished_at, started_at)) DESC, attempt_order DESC)
    WHERE status IN ('ci_failed', 'deployment_failed');

CREATE INDEX orchestration_runs_legacy_release_candidates
    ON orchestration_runs (board_id, list_id, (snapshot->>'listRevision'), created_at DESC, id DESC)
    WHERE line_id IS NULL AND environment = 'UAT';
