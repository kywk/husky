package plugins

import (
	"encoding/json"
	"net/http"
	"time"
)

// Only locally owned bytes are eligible. Unknown jobs, unrecognized states,
// outstanding leases and related work in the same retry family are protected.
const inventorySQL = `
WITH jobs AS (
 SELECT *,state NOT IN ('succeeded','failed','timed_out','skipped','canceled','completed','abandoned')
   OR reserved_bytes>0 OR expires_at>statement_timestamp()
   OR EXISTS(SELECT FROM plugin_current d WHERE d.workspace_id=$1 AND d.kind IN ('run','test')
     AND d.id=plugin_jobs.id AND d.board_scope=plugin_jobs.board_scope AND
      (d.data->>'locked'='true' OR d.data->>'execution' NOT IN ('succeeded','failed','timed_out','skipped','canceled','completed','abandoned'))) AS busy
 FROM plugin_jobs WHERE workspace_id=$1
), protected AS (
 SELECT DISTINCT family FROM jobs WHERE busy
), images AS (
 SELECT i.id,i.data,i.revision,i.recorded_at,octet_length(b.content) size,sha256(b.content) hash,
 row_number() OVER (PARTITION BY i.data->>'name' ORDER BY first.recorded_at DESC,i.id DESC) rank
 FROM plugin_current i JOIN plugin_image_data b USING(workspace_id,id)
 JOIN plugin_documents first USING(workspace_id,board_scope,kind,id)
 WHERE i.workspace_id=$1 AND i.kind='image' AND i.board_scope='' AND first.revision=1
), assets AS (
 SELECT 'image' kind,i.id,'' board,i.revision,i.size,i.hash,
 CASE WHEN i.data->>'locked' IS DISTINCT FROM 'false' THEN 'locked'
 WHEN coalesce(i.data->>'name','')='' OR coalesce(i.data->>'digest','')='' OR coalesce(i.data->>'reference','')<>'' THEN 'unverified'
 WHEN i.rank<=$3 THEN 'recent_version'
 WHEN EXISTS(SELECT FROM plugin_current d WHERE d.workspace_id=$1 AND d.kind IN ('version','draft','run','test','flow')
   AND (strpos(d.data::text,i.id)>0 OR strpos(d.data::text,i.data->>'digest')>0)) OR
 EXISTS(SELECT FROM jobs j WHERE strpos(j.manifest::text,i.id)>0 OR strpos(j.manifest::text,i.data->>'digest')>0
    OR strpos(j.evidence::text,i.id)>0 OR strpos(j.evidence::text,i.data->>'digest')>0) THEN 'referenced'
 WHEN i.recorded_at>statement_timestamp()-$2::int*interval '1 day' THEN 'retained'
 ELSE 'expired' END reason FROM images i
 UNION ALL
 SELECT 'output',o.id,j.board_scope,o.revision,octet_length(o.content),sha256(o.content),
 CASE WHEN o.locked THEN 'locked'
 WHEN j.id IS NULL OR j.family IN (SELECT family FROM protected) THEN 'in_use'
 WHEN EXISTS(SELECT FROM jobs other WHERE other.id<>j.id AND
 (strpos(other.manifest::text,o.id)>0 OR strpos(other.evidence::text,o.id)>0))
 OR EXISTS(SELECT FROM plugin_current d WHERE d.workspace_id=$1 AND d.kind IN ('run','test')
 AND d.id<>j.id AND strpos(d.data::text,o.id)>0) THEN 'referenced'
 WHEN greatest(o.created_at,j.updated_at)>statement_timestamp()-$4::int*interval '1 day' THEN 'retained'
 ELSE 'expired' END
 FROM plugin_outputs o LEFT JOIN jobs j ON j.id=o.run_id WHERE o.workspace_id=$1 AND o.content IS NOT NULL
 UNION ALL
 SELECT 'log',d.id,d.board_scope,d.revision,octet_length(d.data::text),sha256(convert_to(d.data::text,'UTF8')),
 CASE WHEN coalesce(d.data->>'locked','false')<>'false' THEN 'locked'
 WHEN j.id IS NULL OR j.family IN (SELECT family FROM protected) THEN 'in_use'
 WHEN greatest(d.recorded_at,j.updated_at)>statement_timestamp()-$5::int*interval '1 day' THEN 'retained'
 ELSE 'expired' END
 FROM plugin_documents d LEFT JOIN jobs j ON j.id=coalesce(d.data->>'runId',d.id) AND j.board_scope=d.board_scope
 WHERE d.workspace_id=$1 AND d.kind='log'
)
SELECT kind,id,coalesce(board,''),revision,size,encode(hash,'hex'),reason FROM assets ORDER BY kind,id,board,revision`

type asset struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Board    string `json:"boardId"`
	Revision int64  `json:"revision"`
	Size     int64  `json:"sizeBytes"`
	Hash     string `json:"hash"`
	Reason   string `json:"reason"`
}

func (s *scope) cleanupPlan(p object, execute bool) (object, error) {
	// API writers already serialize by workspace. Also keep terminal job rows
	// stable against a worker renewing a lease during the eligibility check.
	if execute {
		if _, err := s.tx.Exec(s.ctx, `SELECT id FROM plugin_jobs WHERE workspace_id=$1 AND state IN
 ('succeeded','failed','timed_out','skipped','canceled','completed','abandoned') ORDER BY id FOR SHARE NOWAIT`, s.workspace); err != nil {
			return nil, err
		}
	}
	rows, err := s.tx.Query(s.ctx, inventorySQL, s.workspace, number(p["imageDays"]), number(p["imageVersions"]), number(p["outputDays"]), number(p["logDays"]))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	included, excluded := []asset{}, []asset{}
	for rows.Next() {
		var a asset
		if err = rows.Scan(&a.Kind, &a.ID, &a.Board, &a.Revision, &a.Size, &a.Hash, &a.Reason); err != nil {
			return nil, err
		}
		if a.Reason == "expired" {
			included = append(included, a)
		} else {
			excluded = append(excluded, a)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return object{"status": "preview", "policyRevision": number(p["revision"]), "included": included, "excluded": excluded, "reclaimableBytes": reclaimable(included, excluded)}, nil
}

func reclaimable(included, excluded []asset) int64 {
	seen := map[string]bool{}
	for _, a := range excluded {
		seen[a.Hash] = true
	}
	var total int64
	for _, a := range included {
		if !seen[a.Hash] {
			total += a.Size
			seen[a.Hash] = true
		}
	}
	return total
}

func executeCleanup(s *scope, _ *http.Request, in object) (any, error) {
	id := text(in["previewId"])
	prev, err := s.get("", "cleanup", id)
	if err != nil {
		return nil, err
	}
	rev := number(prev["revision"])
	if prev["status"] != "preview" || number(in["expectedRevision"]) != number(prev["policyRevision"]) {
		return nil, conflict("revision_conflict")
	}
	expires, err := time.Parse(time.RFC3339Nano, text(prev["expiresAt"]))
	if err != nil || !time.Now().Before(expires) {
		return nil, conflict("preview_expired")
	}
	p, err := s.policy()
	if err != nil {
		return nil, err
	}
	if number(p["revision"]) != number(prev["policyRevision"]) {
		return nil, conflict("revision_conflict")
	}
	// JSONB results from plugin_current are decoded into generic maps.
	raw, err := json.Marshal(prev["included"])
	if err != nil {
		return nil, err
	}
	var selected []asset
	if err = json.Unmarshal(raw, &selected); err != nil {
		return nil, err
	}
	current, err := s.cleanupPlan(p, true)
	if err != nil {
		return nil, err
	}
	wanted := make(map[asset]bool, len(selected))
	for _, a := range selected {
		wanted[a] = true
	}
	excluded := current["excluded"].([]asset)
	for _, a := range current["included"].([]asset) {
		if wanted[a] {
			delete(wanted, a)
		} else {
			a.Reason = "not_previewed"
			excluded = append(excluded, a)
		}
	}
	if len(wanted) != 0 {
		return nil, conflict("preview_changed")
	}
	current["included"], current["excluded"] = selected, excluded
	current["previewId"] = id
	current["reclaimableBytes"] = reclaimable(selected, excluded)
	return s.applyCleanup(current, rev)
}

func (s *scope) applyCleanup(plan object, rev int) (object, error) {
	for _, a := range plan["included"].([]asset) {
		var sql string
		var args []any
		switch a.Kind {
		case "output":
			sql = `UPDATE plugin_outputs SET content=NULL,revision=revision+1 WHERE workspace_id=$1 AND id=$2 AND NOT locked AND revision=$3 AND sha256(content)=decode($4,'hex')`
			args = []any{s.workspace, a.ID, a.Revision, a.Hash}
		case "log":
			sql = `DELETE FROM plugin_documents WHERE workspace_id=$1 AND kind='log' AND board_scope=$2 AND id=$3 AND revision=$4 AND sha256(convert_to(data::text,'UTF8'))=decode($5,'hex')`
			args = []any{s.workspace, a.Board, a.ID, a.Revision, a.Hash}
		case "image":
			d, err := s.get("", "image", a.ID)
			if err != nil {
				return nil, err
			}
			if d["locked"] != false {
				return nil, conflict("preview_changed")
			}
			d["status"] = "deleted"
			if _, err = s.save("", "image", a.ID, int(a.Revision), d); err != nil {
				return nil, err
			}
			sql = `DELETE FROM plugin_image_data WHERE workspace_id=$1 AND id=$2 AND sha256(content)=decode($3,'hex')`
			args = []any{s.workspace, a.ID, a.Hash}
		default:
			return nil, invalid("invalid_cleanup")
		}
		tag, err := s.tx.Exec(s.ctx, sql, args...)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != 1 {
			return nil, conflict("preview_changed")
		}
	}
	plan["status"] = "completed"
	plan["completedAt"] = time.Now().UTC()
	plan["reclaimedBytes"] = plan["reclaimableBytes"]
	return s.save("", "cleanup", text(plan["previewId"]), rev, plan)
}
