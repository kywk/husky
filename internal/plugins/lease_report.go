package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"husky/internal/pluginrunner"
	"husky/internal/plugintransport"
)

func (b Backend) Complete(ctx context.Context, runner string, l plugintransport.Lease, r plugintransport.Report) error {
	h := sha256.New()
	if err := json.NewEncoder(h).Encode(r); err != nil {
		return invalid("invalid_result")
	}
	digest := h.Sum(nil)
	return machineError(pgx.BeginFunc(ctx, b.DB.Pool(), func(tx pgx.Tx) error {
		j, err := b.lockLease(ctx, tx, runner, l, true)
		if err != nil {
			return err
		}
		if j.digest != nil {
			if bytes.Equal(j.digest, digest) {
				return nil
			}
			return conflict("result_conflict")
		}
		if (j.state == "preparing") != (r.Failure == "image_unavailable" || r.Failure == "prepare_failed") {
			return conflict("not_started")
		}
		if err = tx.QueryRow(ctx, "SELECT manifest FROM plugin_jobs WHERE id=$1", j.id).Scan(&j.plan); err != nil {
			return err
		}
		steps, err := leaseSteps(j.plan, r)
		if err != nil {
			return err
		}
		for _, step := range r.Result.Steps {
			for name, file := range step.Outputs {
				_, err = tx.Exec(ctx, `INSERT INTO plugin_outputs(id,workspace_id,run_id,step_id,name,digest,content) VALUES($1,$2,$3,$4,$5,$6,$7)`,
					uid(), j.workspace, j.id, step.ID, name, file.Digest, file.Data)
				if err != nil {
					return err
				}
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE plugin_jobs SET state=$2,report_digest=$3,expires_at=NULL,reserved_bytes=0,updated_at=clock_timestamp()
 WHERE id=$1 AND expires_at>clock_timestamp()`, j.id, r.Result.Execution, digest)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return conflict("stale_lease")
		}
		return j.publish(r.Result.Execution, steps, r.Result.Check, r.Failure)
	}))
}

// Rebuild the public projection from the snapshot. Runner-supplied free text,
// argv, inputs and output bytes must not enter run documents or log items.
func leaseSteps(plan pluginrunner.Plan, r plugintransport.Report) ([]object, error) {
	bad := invalid("invalid_result")
	if r.Failure != "" {
		switch r.Failure {
		case "prepare_failed", "image_unavailable", "invalid_manifest":
		default:
			return nil, bad
		}
		if r.Result.Execution != "failed" || len(r.Result.Steps) != 0 || r.Result.Check != "" {
			return nil, bad
		}
		return interruptedSteps(plan, "skipped", r.Failure), nil
	}
	rank := map[string]int{"skipped": 0, "succeeded": 1, "timed_out": 2, "failed": 2, "canceled": 3, "unknown": 4}
	execution, check := "skipped", ""
	rows := make([]object, 0, len(r.Result.Steps))
	stopped := false
	for _, group := range plan.Groups {
		stopAfter := false
		for _, s := range group {
			if len(rows) >= len(r.Result.Steps) {
				return nil, bad
			}
			step := r.Result.Steps[len(rows)]
			priority, ok := rank[step.Execution]
			if !ok || step.ID != s.ID || (step.Execution == "skipped") != (stopped || !s.Enabled) {
				return nil, bad
			}
			if priority > rank[execution] {
				execution = step.Execution
			}
			if priority >= 3 || priority == 2 && s.OnError == "stop" {
				stopAfter = true
			}
			if step.Check == "advisory" || check == "" {
				check = step.Check
			}
			if !leaseCheck(s, step) || !leaseFiles(s, step) {
				return nil, bad
			}
			row := leaseRow(s, step.Execution, leaseReason(step.Reason))
			row["score"], row["threshold"], row["check"] = step.Score, step.Threshold, step.Check
			for _, warning := range step.Warnings {
				if warning == "source" || warning == "artifacts" || warning == "cleanup_failed" {
					row["warnings"] = append(array(row["warnings"]), warning)
					continue
				}
				for _, binding := range s.Bindings {
					if !binding.Required && binding.Input == warning {
						row["warnings"] = append(array(row["warnings"]), binding.Input)
						break
					}
				}
			}
			rows = append(rows, row)
		}
		stopped = stopped || stopAfter
	}
	if len(rows) != len(r.Result.Steps) || execution != r.Result.Execution || check != r.Result.Check {
		return nil, bad
	}
	return rows, nil
}

func leaseCheck(s pluginrunner.Step, r pluginrunner.StepResult) bool {
	if r.Check == "" {
		return r.Score == nil && r.Threshold == nil && (s.Check == nil || r.Execution != "succeeded")
	}
	if s.Check == nil || r.Score == nil || r.Threshold == nil || s.Check.Operator != "gte" || r.Execution == "skipped" {
		return false
	}
	// The manifest is read from JSONB, so numeric parameters are float64.
	threshold, ok := s.Parameters[s.Check.Parameter].(float64)
	if !ok || threshold != *r.Threshold {
		return false
	}
	return *r.Score >= threshold && r.Check == "passed" || *r.Score < threshold && r.Check == "advisory"
}

func leaseFiles(s pluginrunner.Step, r pluginrunner.StepResult) bool {
	if r.Execution == "skipped" && len(r.Outputs) != 0 {
		return false
	}
	n, total := 0, 0
	for _, o := range s.Outputs {
		f, ok := r.Outputs[o.Name]
		if !ok {
			if o.Required && r.Execution == "succeeded" {
				return false
			}
			continue
		}
		n++
		total += len(f.Data)
		if f.Data == nil || total > 64<<20 || f.Path != o.Path || fmt.Sprintf("sha256:%x", sha256.Sum256(f.Data)) != f.Digest {
			return false
		}
	}
	return n == len(r.Outputs)
}

func leaseReason(reason string) string {
	switch reason {
	case "", "missing_input", "proxy_unavailable", "delivery_failed", "delivery_unknown", "isolation_unavailable", "invalid_input", "create_failed", "cleanup_unconfirmed", "container_failed", "exit_code", "invalid_output", "invalid_result":
		return reason
	}
	return "runner_error"
}

func leaseRow(s pluginrunner.Step, state, reason string) object {
	return object{"id": s.ID, "versionId": s.VersionID, "execution": state, "check": "", "score": nil, "threshold": nil, "reason": reason}
}

func interruptedSteps(plan pluginrunner.Plan, state, reason string) []object {
	rows := []object{}
	for _, group := range plan.Groups {
		for _, s := range group {
			execution := state
			if !s.Enabled {
				execution = "skipped"
			}
			rows = append(rows, leaseRow(s, execution, reason))
		}
	}
	return rows
}

func (j *leasedJob) publish(state string, steps []object, check, reason string) error {
	if err := j.saveState(state, steps, check, reason); err != nil {
		return err
	}
	log, err := j.get(j.board, "log", j.id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	rev := 0
	if log != nil {
		rev = number(log["revision"])
	}
	items := array(log["items"])
	items = append(items, object{"message": strings.TrimSpace(state + " " + reason)})
	for _, row := range steps {
		message := text(row["id"]) + " " + text(row["execution"])
		if code := text(row["reason"]); code != "" {
			message += " " + code
		}
		items = append(items, object{"message": message})
		for _, warning := range array(row["warnings"]) {
			items = append(items, object{"message": text(row["id"]) + " warning " + text(warning)})
		}
	}
	_, err = j.save(j.board, "log", j.id, rev, object{"items": items})
	return err
}
