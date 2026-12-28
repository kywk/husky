-- 直接從部署紀錄與快照重算的基準查詢，供 TestPostgresHistoryMatchesRecompute 比對。
	WITH past_targets AS (
	    SELECT DISTINCT a.board_id, COALESCE(r.candidate_run_id, r.id) AS candidate_id, a.target_environment,
	           proof.operation_id IS NOT NULL AS succeeded
	      FROM control_center_deployment_attempts a
	      LEFT JOIN control_center_verified_deployments proof USING (operation_id)
	      JOIN orchestration_runs r ON (r.board_id, r.id) = (a.board_id, a.run_id)
	     WHERE a.board_id = ANY($1::text[]::uuid[])
	       AND (a.status = 'succeeded' OR (a.dispatch_started_at IS NOT NULL AND a.status <> 'ci_failed'))
	), historical_cards AS (
	    -- A long-lived branch can be merged into hundreds of candidates. Collapse
	    -- identical evidence before looking up today's ticket key, but only AFTER
	    -- matching both the card and the SHA against that candidate's merge steps.
	    SELECT DISTINCT p.board_id, m.card_id, card->>'ticketKey' AS ticket_key,
	           card->>'branchRef' AS branch_ref, p.succeeded, p.target_environment
	      FROM past_targets p
	      JOIN orchestration_runs candidate ON (candidate.board_id, candidate.id) = (p.board_id, p.candidate_id)
	      CROSS JOIN LATERAL jsonb_array_elements(
	          CASE WHEN jsonb_typeof(candidate.snapshot->'cards') = 'array' THEN candidate.snapshot->'cards' ELSE '[]'::jsonb END
	      ) card
	      JOIN orchestration_merge_steps m ON m.run_id = p.candidate_id AND m.kind = 'card' AND m.status = 'merged'
	         AND m.card_id::text = card->>'cardId' AND m.input_sha = card->>'sha'
	     WHERE card->>'branchRef' LIKE 'refs/heads/_%'
	), sources AS (
	    SELECT c.board_id, c.id::text AS card_id, c.ticket_key, c.branch_ref,
	           true AS active, false AS archived, NULL::text AS deployed, NULL::text AS possible
	      FROM cards c JOIN board_lists l ON (l.board_id, l.id) = (c.board_id, c.list_id)
	     WHERE c.board_id = ANY($1::text[]::uuid[]) AND c.archived_at IS NULL AND l.archived_at IS NULL
	       AND c.ticket_key <> ''
	    UNION ALL
	    SELECT a.board_id, COALESCE(c.id::text, ''), a.ticket_key, a.branch_ref,
	           false, true, NULL, NULL
	      FROM release_archive_ticket_cards a
	      JOIN release_archives archive ON (archive.board_id, archive.id) = (a.board_id, a.archive_id)
	      LEFT JOIN cards c ON c.board_id = a.board_id AND c.branch_ref = a.branch_ref
	         AND c.id::text = archive.snapshot->'cards'->((a.position - 1)::int)->>'cardId'
	     WHERE a.board_id = ANY($1::text[]::uuid[]) AND a.ticket_key <> '' AND a.branch_ref <> ''
	    UNION ALL
	    SELECT p.board_id, p.card_id::text, resolved.ticket_key, p.branch_ref,
	           false, false,
	           CASE WHEN p.succeeded THEN p.target_environment END, CASE WHEN NOT p.succeeded THEN p.target_environment END
	      FROM historical_cards p
	      LEFT JOIN cards source ON source.id = p.card_id
	     CROSS JOIN LATERAL (SELECT CASE WHEN source.id IS NOT NULL AND source.archived_at IS NULL
	          THEN source.ticket_key ELSE p.ticket_key END AS ticket_key) resolved
	     WHERE (source.id IS NULL OR source.board_id = p.board_id) AND resolved.ticket_key <> ''
	)
	SELECT board_id::text, card_id, ticket_key, branch_ref, bool_or(active), bool_or(archived),
	       array_agg(DISTINCT deployed) FILTER (WHERE deployed IS NOT NULL),
	       array_agg(DISTINCT possible) FILTER (WHERE possible IS NOT NULL)
	  FROM sources GROUP BY board_id, card_id, ticket_key, branch_ref
