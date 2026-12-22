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
