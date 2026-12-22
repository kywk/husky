package plugins

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"husky/internal/pluginsource"
	"os"
	"strings"
	"time"
)

func (b Backend) Observe(ctx context.Context, full bool) error {
	if !enabled("CATALOG") || !enabled("OBSERVE") {
		return nil
	}
	since, err := time.Parse(time.RFC3339, os.Getenv("HUSKY_PLUGINS_SINCE"))
	if err != nil || since.IsZero() {
		return invalid("cutoff_required")
	}
	cutoff := since
	if full {
		cutoff = time.Time{}
	} else if overlap := time.Now().Add(-10 * time.Minute); overlap.After(cutoff) {
		cutoff = overlap
	}
	rows, err := b.DB.Pool().Query(ctx, `SELECT DISTINCT p.board_scope FROM plugin_current p JOIN boards b ON b.id::text=p.board_scope AND b.workspace_id=p.workspace_id WHERE p.kind='flow'`)
	if err != nil {
		return err
	}
	boards, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	reader := pluginsource.Reader{DB: b.DB}
	var problems []error
	for _, board := range boards {
		events, err := reader.Poll(ctx, board, cutoff)
		if err != nil {
			problems = append(problems, err)
		}
		for _, e := range events {
			if e.BoardID != board || e.At.Before(since) {
				continue
			}
			if err = b.observe(ctx, e); err != nil {
				problems = append(problems, err)
			}
		}
	}
	return errors.Join(problems...)
}

func (b Backend) observe(ctx context.Context, e pluginsource.Event) error {
	return pgx.BeginFunc(ctx, b.DB.Pool(), func(tx pgx.Tx) error {
		s := scope{ctx: ctx, db: b.DB, tx: tx, board: e.BoardID, actor: "plugin-worker"}
		if err := tx.QueryRow(ctx, "SELECT workspace_id::text FROM boards WHERE id=$1", s.board).Scan(&s.workspace); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "plugin/"+s.workspace); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO plugin_events(workspace_id,board_scope,event_key,occurred_at,outcome) VALUES($1,$2,$3,$4,'ignored') ON CONFLICT DO NOTHING`, s.workspace, s.board, e.Key, e.At)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		f, err := s.at("flow", e.LineID+"/"+e.StageID, e.At)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if f["enabled"] != true || !(f["trigger"] == e.Kind || f["trigger"] == "pipeline.finished" && strings.HasPrefix(e.Kind, "pipeline.")) {
			return nil
		}
		outcome, id := "shadow", ""
		if enabled("AUTOMATIC") {
			if err = s.compile(f, e.At); err != nil {
				return err
			}
			plan, err := s.plan(f)
			if err != nil {
				return err
			}
			run, err := s.enqueue(plan, e, f, "automatic", "", "")
			if err != nil {
				return err
			}
			outcome, id = "queued", text(run["id"])
		}
		_, err = tx.Exec(ctx, `UPDATE plugin_events SET outcome=$4,run_id=NULLIF($5,'') WHERE workspace_id=$1 AND board_scope=$2 AND event_key=$3`, s.workspace, s.board, e.Key, outcome, id)
		return err
	})
}
