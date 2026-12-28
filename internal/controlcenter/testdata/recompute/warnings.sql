-- 直接從部署紀錄與快照重算的基準查詢，供 TestPostgresHistoryMatchesRecompute 比對。
	WITH latest AS (
	    SELECT DISTINCT ON (r.board_id, r.line_id, r.stage_id, r.list_id) r.*
	      FROM orchestration_runs r
	     WHERE r.board_id = ANY($1::text[]::uuid[]) AND r.candidate_run_id IS NULL
	     ORDER BY r.board_id, r.line_id, r.stage_id, r.list_id, r.created_at DESC, r.id DESC
	)
	SELECT r.board_id::text, c.id::text, c.branch_ref,
	       COALESCE(c.ticket_key, ''), r.id::text, m.ordinal,
	       target.target_id, a.line_id, a.stage_id
	  FROM latest r
	  JOIN orchestration_merge_steps m ON m.run_id = r.id AND m.kind = 'card' AND m.status = 'conflict'
	  JOIN cards c ON (c.board_id, c.id, c.sha) = (r.board_id, m.card_id, m.input_sha)
	  LEFT JOIN orchestration_legacy_bindings binding
	    ON r.line_id IS NULL AND (binding.board_id, binding.list_id) = (r.board_id, r.list_id)
	  LEFT JOIN board_lists l ON (l.board_id, l.id) = (binding.board_id, binding.list_id)
	  JOIN deployment_line_assignments a ON (a.board_id, a.card_id) = (c.board_id, c.id)
	   AND (a.line_id, a.stage_id) = (COALESCE(r.line_id, binding.line_id), COALESCE(r.stage_id, binding.stage_id))
	   AND a.release_list_id IS NOT DISTINCT FROM CASE WHEN r.line_id IS NULL THEN binding.release_list_id ELSE r.list_id END
	  JOIN deployment_line_stages stage ON (stage.board_id, stage.line_id, stage.stage_id) = (a.board_id, a.line_id, a.stage_id)
	  JOIN control_center_configured_targets target ON (target.board_id, target.target_id) = (a.board_id, stage.target_id)
	   AND (target.target_id, target.target_environment) = (COALESCE(r.target_id, binding.target_id), r.target_environment)
	 WHERE r.status = 'blocked' AND c.archived_at IS NULL AND c.branch_present
	   AND (r.line_id IS NOT NULL OR r.snapshot->>'listRevision' = l.revision::text)
	   AND EXISTS (
	       SELECT 1 FROM jsonb_array_elements(
	           CASE WHEN jsonb_typeof(r.snapshot->'cards') = 'array' THEN r.snapshot->'cards' ELSE '[]'::jsonb END
	       ) card
	       WHERE card->>'cardId' = c.id::text AND card->>'branchRef' = c.branch_ref AND card->>'sha' = c.sha
	   )
	 ORDER BY r.board_id, r.created_at DESC, r.id, m.ordinal
