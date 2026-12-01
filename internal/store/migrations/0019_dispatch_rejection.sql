ALTER TABLE orchestration_dispatches
    ADD COLUMN rejection_code text,
    ADD CONSTRAINT orchestration_dispatch_rejection CHECK (
        rejection_code IS NULL OR (
            dispatch_started_at IS NOT NULL AND rejection_code IN ('workflow_filtered', 'jobs_filtered')
        )
    );
