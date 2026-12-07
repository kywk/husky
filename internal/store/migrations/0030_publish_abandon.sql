-- 放棄正式部署：abandoned 是結案狀態。main 已快轉，因此保留 main_sha；不建立封存。
ALTER TABLE release_publish_jobs
    DROP CONSTRAINT release_publish_jobs_phase_check,
    DROP CONSTRAINT release_publish_jobs_check,
    ADD CONSTRAINT release_publish_jobs_phase_check CHECK (phase IN (
        'queued', 'applying_main', 'main_applied', 'deploying', 'archiving', 'complete', 'revalidation_required',
        'abandoned'
    )),
    ADD CONSTRAINT release_publish_jobs_check CHECK (
        (main_sha <> '') = (phase IN ('main_applied', 'deploying', 'archiving', 'complete', 'abandoned'))
    );

DROP INDEX release_publish_one_open_board;
CREATE UNIQUE INDEX release_publish_one_open_board ON release_publish_jobs (board_id)
    WHERE phase NOT IN ('complete', 'revalidation_required', 'abandoned');
