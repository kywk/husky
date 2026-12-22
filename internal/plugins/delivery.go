package plugins

import (
	"context"
	"github.com/jackc/pgx/v5"
	"husky/internal/pluginrunner"
	"husky/internal/plugintransport"
	"husky/internal/secrets"
	"os"
	"slices"
	"strings"
)

func (b Backend) endpoint(ctx context.Context, runner string, l plugintransport.Lease, d pluginrunner.Delivery) (pluginrunner.Endpoint, error) {
	var ep pluginrunner.Endpoint
	denied := conflict("delivery_denied")
	err := pgx.BeginFunc(ctx, b.DB.Pool(), func(tx pgx.Tx) error {
		j, err := b.lockLease(ctx, tx, runner, l, false)
		if err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, "SELECT manifest FROM plugin_jobs WHERE id=$1", j.id).Scan(&j.plan); err != nil {
			return err
		}
		p := j.plan
		if j.state != "running" || p.DryRun || p.WorkspaceID != d.WorkspaceID || p.FamilyID != d.FamilyID || p.AttemptID != d.AttemptID {
			return denied
		}
		ok := false
		for _, g := range p.Groups {
			for _, s := range g {
				if s.Enabled && s.ID == d.StepID && s.VersionID == d.VersionID && slices.Contains(s.Connections, d.Connection) {
					ok = true
				}
			}
		}
		if !ok {
			return denied
		}
		var grant object
		err = tx.QueryRow(ctx, `SELECT data FROM plugin_current WHERE workspace_id=$1 AND board_scope='' AND kind='connection' AND data->>'alias'=$2 AND data->>'status'='active' AND EXISTS(SELECT 1 FROM plugin_current v WHERE v.workspace_id=$1 AND v.kind='version' AND v.id=$3 AND v.data->>'status'='published')`, d.WorkspaceID, d.Alias, d.VersionID).Scan(&grant)
		if err != nil {
			return denied
		}
		targets := stringList(grant["destinations"])
		ref := text(grant["secretRef"])
		if len(targets) != 1 || !allowed("DESTINATIONS", targets[0]) || !allowed("OUTBOUND_REFS", ref) || !slices.Contains(stringList(grant["versionIds"]), d.VersionID) || !slices.Contains(stringList(grant["actions"]), d.Action) {
			return denied
		}
		ep.URL = targets[0]
		ep.AllowedIPs = strings.Split(os.Getenv("HUSKY_PLUGINS_OUTBOUND_IPS"), ",")
		ep.Bearer, err = secrets.Resolve(ref)
		return err
	})
	return ep, err
}

func (b Backend) Deliver(ctx context.Context, runner string, l plugintransport.Lease, d pluginrunner.Delivery) (pluginrunner.Receipt, error) {
	if !enabled("OUTBOUND") {
		return pluginrunner.Receipt{}, conflict("delivery_disabled")
	}
	if _, err := b.endpoint(ctx, runner, l, d); err != nil {
		return pluginrunner.Receipt{}, machineError(err)
	}
	db := b.DB.Pool()
	proxy := pluginrunner.Proxy{
		// A new key, or a failed one from an earlier attempt (never dispatched),
		// is claimed for this attempt. Pending, unknown and succeeded are final:
		// an uncertain delivery is never resent automatically.
		Claim: func(ctx context.Context, key string, d pluginrunner.Delivery) (prior string, err error) {
			err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, `INSERT INTO plugin_receipts(id,run_id) VALUES($1,$2)
 ON CONFLICT (id) DO UPDATE SET status='pending',run_id=excluded.run_id
 WHERE plugin_receipts.status='failed' AND plugin_receipts.run_id<>excluded.run_id`, key, d.AttemptID)
				if err != nil {
					return err
				}
				event := "pending"
				if tag.RowsAffected() == 0 {
					if err = tx.QueryRow(ctx, `SELECT status FROM plugin_receipts WHERE id=$1`, key).Scan(&prior); err != nil {
						return err
					}
					event = "reused"
				}
				_, err = tx.Exec(ctx, `INSERT INTO plugin_receipt_events(receipt_id,run_id,status) VALUES($1,$2,$3)`, key, d.AttemptID, event)
				return err
			})
			return prior, err
		},
		Authorize: func(ctx context.Context, d pluginrunner.Delivery) (pluginrunner.Endpoint, error) {
			return b.endpoint(ctx, runner, l, d)
		},
		Finish: func(ctx context.Context, r pluginrunner.Receipt) error {
			return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, `UPDATE plugin_receipts SET status=$2 WHERE id=$1 AND status='pending' AND run_id=$3`, r.Key, r.Status, d.AttemptID)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return conflict("receipt_not_pending") // the caller reports unknown
				}
				_, err = tx.Exec(ctx, `INSERT INTO plugin_receipt_events(receipt_id,run_id,status) VALUES($1,$2,$3)`, r.Key, d.AttemptID, r.Status)
				return err
			})
		},
	}
	return proxy.Send(ctx, d), nil
}
