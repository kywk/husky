package plugins

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"husky/internal/server"
	"husky/internal/store"
)

func (a api) maintenance() {
	a.route("GET "+ws+"usage", "manage", func(s *scope, _ *http.Request, _ object) (any, error) { return s.usage() })
	a.route("GET "+ws+"retention", "manage", func(s *scope, _ *http.Request, _ object) (any, error) { return s.policy() })
	a.route("PUT "+ws+"retention", "manage", putRetention)
	a.route("POST "+ws+"cleanup/preview", "manage", func(s *scope, _ *http.Request, in object) (any, error) {
		p, err := s.policy()
		if err != nil {
			return nil, err
		}
		if v, ok := in["expectedRevision"]; ok && number(v) != number(p["revision"]) {
			return nil, conflict("revision_conflict")
		}
		plan, err := s.cleanupPlan(p, false)
		if err != nil {
			return nil, err
		}
		id := uid()
		plan["previewId"] = id
		plan["expiresAt"] = time.Now().UTC().Add(10 * time.Minute)
		return s.save("", "cleanup", id, 0, plan)
	})
	a.route("POST "+ws+"cleanup/execute", "manage", executeCleanup)
	a.route("GET "+ws+"cleanup/{id}", "manage", read("cleanup"))
	a.srv.Handle("GET /api/v1/platform/plugins/usage", a.platformUsage)
}

func (a api) platformUsage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sub, _ := server.SubjectFromContext(ctx)
	if !enabled("CATALOG") {
		server.WriteError(w, store.ErrNotFound)
		return
	}
	if !platformSubject(sub.ID) {
		server.WriteError(w, server.ErrForbidden)
		return
	}
	items := []object{}
	err := pgx.BeginFunc(ctx, a.db.Pool(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT id::text FROM workspaces ORDER BY id")
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range ids {
			s := scope{ctx: ctx, tx: tx, workspace: id}
			u, err := s.usage()
			if err != nil {
				return err
			}
			items = append(items, u)
		}
		return nil
	})
	if err != nil {
		server.WriteError(w, err)
		return
	}
	server.WriteJSON(w, 200, object{"items": items})
}

// Zero means the platform has not configured a limit. Never silently apply a
// demo quota to production workspaces.
func (s *scope) policy() (object, error) {
	p, err := s.optional("", "retention", "policy")
	if err != nil {
		return nil, err
	}
	delete(p, "id")
	if number(p["revision"]) == 0 {
		p = object{"revision": 0, "timeZone": "Asia/Taipei", "imageDays": 30, "imageVersions": 3, "outputDays": 90, "logDays": 30, "quotaBytes": 0}
	}
	if raw := os.Getenv("HUSKY_PLUGINS_QUOTA_BYTES"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 1<<53-1 {
			return nil, invalid("invalid_quota")
		}
		if limit := number(p["quotaBytes"]); limit == 0 || limit > n {
			p["quotaBytes"] = n
		}
	}
	return p, nil
}

func putRetention(s *scope, _ *http.Request, in object) (any, error) {
	p, err := s.policy()
	if err != nil {
		return nil, err
	}
	rev := number(in["expectedRevision"])
	if rev != number(p["revision"]) {
		return nil, conflict("revision_conflict")
	}
	for key, val := range in {
		switch key {
		case "expectedRevision", "revision":
			continue
		case "timeZone":
			if zone := text(val); zone == "" || zone == "Local" {
				return nil, invalid("invalid_timezone")
			} else if _, err := time.LoadLocation(zone); err != nil {
				return nil, invalid("invalid_timezone")
			}
		case "imageDays", "outputDays", "logDays", "imageVersions":
			if number(val) < 1 || number(val) > 3650 {
				return nil, invalid("invalid_retention")
			}
		case "quotaBytes":
			if number(val) != number(p[key]) && !s.platform {
				return nil, server.ErrForbidden
			}
			if number(val) < 0 || number(val) > 1<<53-1 {
				return nil, invalid("invalid_quota")
			}
			if raw := os.Getenv("HUSKY_PLUGINS_QUOTA_BYTES"); raw != "" {
				max, _ := strconv.Atoi(raw)
				if number(val) == 0 || number(val) > max {
					return nil, invalid("invalid_quota")
				}
			}
		default:
			return nil, invalid("invalid_retention")
		}
		p[key] = val
	}
	saved, err := s.save("", "retention", "policy", rev, p)
	delete(saved, "id")
	return saved, err
}

// Count payloads, not their append-only metadata. SQL byte lengths avoid
// loading file contents into the API process.
const usageSQL = `
WITH blobs AS (
 SELECT 'image' kind,sha256(content) digest,octet_length(content) size FROM plugin_image_data WHERE workspace_id=$1
 UNION ALL SELECT 'output',sha256(content),octet_length(content) FROM plugin_outputs WHERE workspace_id=$1 AND content IS NOT NULL
 UNION ALL SELECT 'log',sha256(convert_to(data::text,'UTF8')),octet_length(data::text) FROM plugin_documents WHERE workspace_id=$1 AND kind='log'
), unique_blobs AS (SELECT digest,min(kind) kind,max(size) size FROM blobs GROUP BY digest)
SELECT coalesce(sum(size) filter(where kind='image'),0),coalesce(sum(size) filter(where kind='output'),0),
 coalesce(sum(size) filter(where kind='log'),0),
 (SELECT coalesce(sum(reserved_bytes),0) FROM plugin_jobs WHERE workspace_id=$1 AND reserved_bytes>0)
FROM unique_blobs`

func (s *scope) usage() (object, error) {
	p, err := s.policy()
	if err != nil {
		return nil, err
	}
	return s.usageFor(int64(number(p["quotaBytes"])))
}

func (s *scope) usageFor(quota int64) (object, error) {
	var image, output, log, reserved int64
	if err := s.tx.QueryRow(s.ctx, usageSQL, s.workspace).Scan(&image, &output, &log, &reserved); err != nil {
		return nil, err
	}
	used := image + output + log
	status := "ok"
	if quota > 0 {
		switch {
		case used+reserved >= quota-quota/20:
			status = "blocked"
		case used+reserved >= quota-quota/5:
			status = "warning"
		}
	}
	return object{"workspaceId": s.workspace, "usedBytes": used, "reservedBytes": reserved, "quotaBytes": quota, "imageBytes": image, "outputBytes": output, "logBytes": log, "sourceBytes": 0, "status": status, "warning": status != "ok", "blocked": status == "blocked"}, nil
}

// Admission check. Persist the job reservation or uploaded bytes in this
// same transaction. Finishing a previously reserved job needs no new check.
func (s *scope) reserve(bytes int64) error {
	if bytes < 0 {
		return invalid("invalid_size")
	}
	if _, err := s.tx.Exec(s.ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "plugin/"+s.workspace); err != nil {
		return err
	}
	p, err := s.policy()
	if err != nil {
		return err
	}
	quota := int64(number(p["quotaBytes"]))
	if quota == 0 {
		return nil
	}
	u, err := s.usageFor(quota)
	if err != nil {
		return err
	}
	if u["blocked"] == true || bytes > quota-u["usedBytes"].(int64)-u["reservedBytes"].(int64) {
		return problem{429, "quota_exceeded"}
	}
	return nil
}

// Maintenance is a single sweep. A workspace transaction either commits all
// local changes plus its daily receipt, or is eligible for the next sweep.
func Maintenance(ctx context.Context, db *store.Store) error {
	if !enabled("CATALOG") {
		return nil
	}
	rows, err := db.Pool().Query(ctx, `SELECT DISTINCT workspace_id::text FROM plugin_documents WHERE kind IN ('retention','run','test','image','log') ORDER BY 1`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var result error
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = pgx.BeginFunc(ctx, db.Pool(), func(tx pgx.Tx) error {
			var acquired bool
			if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1,0))`, "plugin/"+id).Scan(&acquired); err != nil || !acquired {
				return err
			}
			s := scope{ctx: ctx, tx: tx, workspace: id, actor: "plugin-maintenance"}
			return s.daily(time.Now())
		})
		result = errors.Join(result, err)
	}
	return result
}

func (s *scope) daily(now time.Time) error {
	p, err := s.policy()
	if err != nil {
		return err
	}
	zone, err := time.LoadLocation(text(p["timeZone"]))
	if err != nil {
		return err
	}
	local := now.In(zone)
	if local.Hour() < 2 {
		return nil
	}
	id := "daily-" + local.Format("2006-01-02")
	if _, err = s.get("", "cleanup", id); !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	plan, err := s.cleanupPlan(p, true)
	if err != nil {
		return err
	}
	plan["previewId"] = id
	// Do not duplicate every retained object's metadata in each daily receipt.
	plan["excludedCount"] = len(plan["excluded"].([]asset))
	delete(plan, "excluded")
	if _, err = s.applyCleanup(plan, 0); err != nil {
		return err
	}
	_, err = s.tx.Exec(s.ctx, `INSERT INTO plugin_audit(workspace_id,actor,resource) VALUES($1,$2,$3)`, s.workspace, s.actor, "cleanup/"+id)
	return err
}
