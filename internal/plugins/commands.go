package plugins

import (
	"husky/internal/pluginrunner"
	"husky/internal/pluginsource"
	"net/http"
	"strings"
)

func command(cmd string) action {
	return func(s *scope, r *http.Request, in object) (any, error) {
		id := r.PathValue("id")
		reason := strings.TrimSpace(text(in["reason"]))
		if reason == "" {
			return nil, invalid("reason_required")
		}
		var p pluginrunner.Plan
		var e pluginsource.Event
		var f object
		var state string
		if err := s.tx.QueryRow(s.ctx, `SELECT manifest,evidence,inputs,state FROM plugin_jobs WHERE id=$1 AND workspace_id=$2 AND board_scope=$3 FOR UPDATE`, id, s.workspace, s.board).Scan(&p, &e, &f, &state); err != nil {
			return nil, err
		}
		d, err := s.get(s.board, "run", id)
		if err != nil {
			return nil, err
		}
		if number(d["revision"]) != number(in["expectedRevision"]) {
			return nil, conflict("revision_conflict")
		}
		switch cmd {
		case "retry":
			if !one(state, "failed", "timed_out") || p.DryRun {
				return nil, conflict("retry_unavailable")
			}
			var pending bool
			err = s.tx.QueryRow(s.ctx, `SELECT EXISTS(SELECT 1 FROM plugin_jobs WHERE family=$1 AND id<>$2 AND (state IN ('unknown','queued','preparing','running') OR created_at>(SELECT created_at FROM plugin_jobs WHERE id=$2)))`, p.FamilyID, id).Scan(&pending)
			if err != nil {
				return nil, err
			}
			if pending {
				return nil, conflict("result_unknown")
			}
			f["revision"] = d["flowRevision"]
			return s.enqueue(p, e, f, "retry", id, reason)
		case "reconcile":
			if state != "unknown" {
				return nil, conflict("not_unknown")
			}
			switch in["decision"] {
			case "confirm":
				if strings.TrimSpace(text(in["evidence"])) == "" {
					return nil, invalid("evidence_required")
				}
				d["resolution"] = in["evidence"]
				state = "succeeded"
			case "abandon":
				state = "canceled"
			default:
				return nil, invalid("invalid_decision")
			}
		case "cancel":
			switch state {
			case "queued", "preparing":
				state = "canceled"
			case "running":
				state = "unknown"
			default:
				return nil, conflict("cancel_unavailable")
			}
		}
		_, err = s.tx.Exec(s.ctx, `UPDATE plugin_jobs SET state=$2,generation=generation+1,expires_at=NULL,updated_at=now(),reserved_bytes=CASE WHEN $2='unknown' THEN reserved_bytes ELSE 0 END WHERE id=$1`, id, state)
		if err != nil {
			return nil, err
		}
		d["execution"] = state
		d["reason"] = reason
		d["resolvedBy"] = s.actor
		return s.save(s.board, "run", id, number(d["revision"]), d)
	}
}
