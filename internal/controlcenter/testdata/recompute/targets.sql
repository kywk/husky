-- 直接從部署紀錄與快照重算的基準查詢，供 TestPostgresHistoryMatchesRecompute 比對。
	SELECT t.board_id::text, t.target_id, t.target_environment,
	       CASE
	           WHEN active.status IN ('unknown','deployment_failed') THEN 'unknown'
	           WHEN active.status IN ('pending','deploying') THEN 'deploying'
	           WHEN current.operation_id IS NOT NULL THEN 'confirmed'
	           WHEN o.state = 'empty' THEN 'empty'
	           ELSE 'unknown' END,
	       CASE WHEN active.status IS NULL OR active.status NOT IN ('unknown','deployment_failed')
	            THEN current.version END,
	       latest.version,
	       CASE WHEN failure.operation_id IS NOT NULL THEN jsonb_build_object(
	            'runId', failure.run_id, 'operationId', failure.operation_id, 'status', failure.status,
	            'at', failure.activity_at, 'reason', NULLIF(failure.reason, '')) END,
	       COALESCE(run.line_id, 'default'),
	       CASE WHEN current.publication THEN COALESCE(batch.release_stage_id, 'release')
	            ELSE COALESCE(run.stage_id, lower(run.environment), '') END,
	       latest.version IS NULL AND current.operation_id IS NULL AND EXISTS (
	           SELECT 1 FROM orchestration_dispatches a JOIN orchestration_deployments d USING (operation_id)
	            WHERE (a.board_id, a.target_environment) = (t.board_id, t.target_environment)
	              AND (NOT t.production OR a.publication) AND d.status = 'succeeded')
	  FROM control_center_configured_targets t
	  LEFT JOIN control_center_target_observations o USING (board_id, target_environment)
	  -- LATERAL 讓每個目標走主鍵索引；直接 join view 時規劃器低估列數，會重複掃描全部部署紀錄。
	  LEFT JOIN LATERAL (
	      SELECT v.operation_id, v.run_id, v.publication, v.version FROM control_center_verified_deployments v
	       WHERE (v.board_id, v.target_environment, v.operation_id) =
	             (o.board_id, o.target_environment, o.current_operation_id)
	       LIMIT 1
	  ) current ON NOT t.production OR current.publication
	  LEFT JOIN orchestration_runs run ON run.id = current.run_id AND run.board_id = t.board_id
	  LEFT JOIN deployment_line_release_batches batch ON (batch.board_id, batch.list_id) = (run.board_id, run.list_id)
	  LEFT JOIN orchestration_target_reservations p ON (p.board_id, p.target_environment) = (t.board_id, t.target_environment)
	  LEFT JOIN LATERAL (
	      SELECT a.status FROM control_center_deployment_attempts a
	       WHERE (a.board_id, a.target_environment) = (t.board_id, t.target_environment)
	         AND (a.operation_id = p.operation_id OR (a.run_id = p.run_id AND NOT a.publication))
	       ORDER BY a.attempt_order DESC LIMIT 1
	  ) active ON true
	  LEFT JOIN LATERAL (
	      SELECT v.version
	        FROM control_center_verified_deployments v
	       WHERE (v.board_id, v.target_environment) = (t.board_id, t.target_environment)
	         AND (NOT t.production OR v.publication)
	       ORDER BY v.deployed_at DESC, v.attempt_order DESC, v.operation_id DESC LIMIT 1
	  ) latest ON true
	  LEFT JOIN LATERAL (
	      SELECT a.run_id, a.operation_id, a.status, a.activity_at, a.reason
	        FROM control_center_deployment_attempts a
	       WHERE (a.board_id, a.target_environment) = (t.board_id, t.target_environment)
	         AND (NOT t.production OR a.publication) AND a.status IN ('ci_failed','deployment_failed')
	       ORDER BY a.activity_at DESC, a.attempt_order DESC, a.operation_id DESC LIMIT 1
	  ) failure ON true
	 WHERE t.board_id = ANY($1::text[]::uuid[])
