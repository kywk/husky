package plugins

import (
	"net/http"
	"regexp"
)

var fingerprint = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

func (a api) nodes() {
	const root = "/api/v1/platform/plugins/runners"
	a.route("GET "+root, "platform", func(s *scope, _ *http.Request, _ object) (any, error) {
		return s.items(`SELECT jsonb_build_object('id',id,'name',name,'platform',platform,'poolId',pool,'capacity',capacity,'revision',revision,'lastHeartbeat',heartbeat,'status',CASE WHEN draining THEN 'draining' WHEN heartbeat>now()-interval '90 seconds' THEN 'online' ELSE 'offline' END) FROM plugin_nodes ORDER BY name`)
	})
	a.route("POST "+root, "platform", func(s *scope, _ *http.Request, in object) (any, error) {
		id := text(in["fingerprint"])
		pool, err := leasePool(id)
		if err != nil || !fingerprint.MatchString(id) || pool != in["poolId"] || !allowed("POOLS", pool) || !one(in["platform"], "linux/amd64", "linux/arm64") || text(in["name"]) == "" || number(in["capacity"]) < 1 || number(in["capacity"]) > 32 {
			return nil, invalid("invalid_node")
		}
		tag, err := s.tx.Exec(s.ctx, `INSERT INTO plugin_nodes(id,name,platform,pool,capacity) VALUES($1,$2,$3,$4,$5) ON CONFLICT(id) DO UPDATE SET name=excluded.name,platform=excluded.platform,pool=excluded.pool,capacity=excluded.capacity,draining=false,revision=plugin_nodes.revision+1 WHERE plugin_nodes.draining`, id, in["name"], in["platform"], pool, number(in["capacity"]))
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != 1 {
			return nil, conflict("already_registered")
		}
		return object{"id": id}, nil
	})
	// Operators see why work waits and what needs reconciliation, without
	// payloads, secrets or credentials.
	a.route("GET /api/v1/platform/plugins/queue", "platform", func(s *scope, _ *http.Request, _ object) (any, error) {
		out, err := s.items(queueSQL, enabled("CATALOG") && enabled("AUTOMATIC"), enabled("CATALOG") && enabled("MANUAL"))
		if err != nil {
			return nil, err
		}
		var summary object
		err = s.tx.QueryRow(s.ctx, `SELECT jsonb_build_object(
 'queued',count(*) FILTER (WHERE state='queued'),
 'oldestQueuedAt',min(created_at) FILTER (WHERE state='queued'),
 'active',count(*) FILTER (WHERE state IN ('preparing','running')),
 'unknown',count(*) FILTER (WHERE state='unknown'),
 'pendingReceipts',(SELECT count(*) FROM plugin_receipts WHERE status IN ('pending','unknown')),
 'offlineNodes',(SELECT count(*) FROM plugin_nodes WHERE NOT draining AND (heartbeat IS NULL OR heartbeat<=now()-interval '90 seconds')),
 'drainingNodes',(SELECT count(*) FROM plugin_nodes WHERE draining)) FROM plugin_jobs`).Scan(&summary)
		out["summary"] = summary
		return out, err
	})
	a.route("POST "+root+"/{id}/drain", "platform", func(s *scope, r *http.Request, in object) (any, error) {
		id := r.PathValue("id")
		tag, err := s.tx.Exec(s.ctx, `UPDATE plugin_nodes SET draining=true,revision=revision+1 WHERE id=$1 AND revision=$2`, id, number(in["expectedRevision"]))
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != 1 {
			return nil, conflict("revision_conflict")
		}
		return object{"id": id}, nil
	})
}

// queueSQL explains each queued job with the first blocking condition, in the
// order the claim query checks them.
const queueSQL = `
WITH usage_by_ws AS (
 SELECT workspace_id,count(*) FILTER (WHERE state IN ('preparing','running')) active FROM plugin_jobs GROUP BY workspace_id
), nodes AS (
 SELECT n.pool,count(*) total,count(*) FILTER (WHERE NOT n.draining) usable,
 count(*) FILTER (WHERE NOT n.draining AND n.heartbeat>now()-interval '90 seconds') online,
 count(*) FILTER (WHERE NOT n.draining AND n.heartbeat>now()-interval '90 seconds'
  AND NOT EXISTS (SELECT 1 FROM plugin_jobs b WHERE b.runner=n.id AND b.state IN ('preparing','running'))) idle
 FROM plugin_nodes n GROUP BY n.pool
)
SELECT jsonb_build_object('runId',j.id,'workspaceId',j.workspace_id,'boardId',j.board_scope,'queuedSince',j.created_at,'generation',j.generation,
 'reason',CASE
  WHEN NOT CASE WHEN r.data->>'kind'='automatic' THEN $1::boolean ELSE $2::boolean END THEN 'dispatch_paused'
  WHEN pool.id IS NULL OR COALESCE(pool.data->>'status','bound')<>'bound' THEN 'no_runner_binding'
  WHEN COALESCE(n.total,0)=0 THEN 'no_compatible_node'
  WHEN n.usable=0 THEN 'nodes_draining'
  WHEN n.online=0 THEN 'nodes_offline'
  WHEN COALESCE(u.active,0)>=(pool.data->>'concurrency')::bigint THEN 'workspace_concurrency_full'
  WHEN j.generation>0 AND j.updated_at+CASE WHEN j.generation=1 THEN interval '15 seconds' ELSE interval '60 seconds' END>clock_timestamp() THEN 'retry_backoff'
  WHEN n.idle=0 THEN 'nodes_busy'
  ELSE 'waiting_for_claim' END)
FROM plugin_jobs j
LEFT JOIN plugin_current r ON r.workspace_id=j.workspace_id AND r.board_scope=j.board_scope AND r.kind='run' AND r.id=j.id
LEFT JOIN LATERAL (SELECT id,data FROM plugin_current p WHERE p.workspace_id=j.workspace_id AND p.board_scope='' AND p.kind='runner' ORDER BY id LIMIT 1) pool ON true
LEFT JOIN nodes n ON n.pool=pool.id
LEFT JOIN usage_by_ws u ON u.workspace_id=j.workspace_id
WHERE j.state='queued'
ORDER BY j.created_at,j.id LIMIT 200`
