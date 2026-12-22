package plugins

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/http"
)

func uid() string       { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func obj(v any) object  { m, _ := v.(object); return m }
func array(v any) []any { a, _ := v.([]any); return a }
func (s *scope) get(board, kind, id string) (object, error) {
	var d object
	err := s.tx.QueryRow(s.ctx, `SELECT data FROM plugin_current WHERE workspace_id=$1 AND board_scope=$2 AND kind=$3 AND id=$4`, s.workspace, board, kind, id).Scan(&d)
	return d, err
}
func (s *scope) save(board, kind, id string, rev int, d object) (object, error) {
	d["id"] = id
	d["revision"] = rev + 1
	tag, err := s.tx.Exec(s.ctx, `INSERT INTO plugin_documents(workspace_id,board_scope,kind,id,revision,data)
 SELECT $1,$2,$3,$4,$5::bigint+1,$6 WHERE $5::bigint=COALESCE((SELECT revision FROM plugin_current WHERE workspace_id=$1 AND board_scope=$2 AND kind=$3 AND id=$4),0)
 ON CONFLICT DO NOTHING`, s.workspace, board, kind, id, rev, d)
	if err == nil && tag.RowsAffected() != 1 {
		err = conflict("revision_conflict")
	}
	return d, err
}
func list(kind string) action {
	return func(s *scope, _ *http.Request, _ object) (any, error) {
		return s.items(`SELECT data - 'secretRef' FROM plugin_current WHERE workspace_id=$1 AND board_scope=$2 AND kind=$3 AND data->>'status' IS DISTINCT FROM 'deleted' ORDER BY recorded_at DESC`, s.workspace, s.board, kind)
	}
}
func read(kind string) action {
	return func(s *scope, r *http.Request, _ object) (any, error) { return s.get(s.board, kind, r.PathValue("id")) }
}
func change(kind string, fields ...string) action {
	return func(s *scope, r *http.Request, in object) (any, error) {
		id := r.PathValue("id")
		d, err := s.get(s.board, kind, id)
		if err != nil {
			return nil, err
		}
		for _, field := range fields {
			if v, ok := in[field]; ok {
				d[field] = v
			}
		}
		return s.save(s.board, kind, id, number(in["expectedRevision"]), d)
	}
}
func (s *scope) optional(board, kind, id string) (object, error) {
	d, err := s.get(board, kind, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return object{"revision": 0}, nil
	}
	return d, err
}
