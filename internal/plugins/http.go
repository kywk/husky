// Package plugins manages side-effect-isolated, workspace-scoped post-CI work.
package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"husky/internal/server"
	"husky/internal/store"
)

type object = map[string]any
type scope struct {
	ctx                                   context.Context
	tx                                    pgx.Tx
	db                                    *store.Store
	workspace, board, actor               string
	platform, manage, develop, edit, read bool
}
type action func(*scope, *http.Request, object) (any, error)
type api struct {
	srv *server.Server
	db  *store.Store
}

const (
	ws = "/api/v1/workspaces/{workspaceID}/plugins/"
	bs = "/api/v1/boards/{boardID}/plugins/"
)

type problem struct {
	status int
	code   string
}

func (e problem) Error() string  { return e.code }
func invalid(code string) error  { return problem{422, code} }
func conflict(code string) error { return problem{409, code} }
func text(v any) string          { x, _ := v.(string); return x }
func number(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case float64:
		if x == float64(int(x)) {
			return int(x)
		}
	}
	return -1
}
func enabled(flag string) bool { return os.Getenv("HUSKY_PLUGINS_"+flag) == "true" }

func RegisterRoutes(srv *server.Server, db *store.Store) {
	a := api{srv, db}
	a.catalog()
	a.flows()
	a.runs()
	a.nodes()
	a.maintenance()
	for _, root := range []string{ws, bs} {
		a.route("GET "+root+"capabilities", "", func(s *scope, _ *http.Request, _ object) (any, error) {
			return object{"enabled": enabled("CATALOG") && s.read, "read": s.read, "manage": s.manage, "develop": s.develop, "edit": s.edit, "operate": s.edit && enabled("MANUAL"), "platform": s.platform, "design": enabled("DESIGN")}, nil
		})
	}
	a.route("GET "+ws+"grants", "manage", listGrants)
	a.route("PUT "+ws+"grants", "manage", grant)
	a.route("GET "+ws+"audit", "manage", listAudit)
}

func (a api) route(pattern, permission string, fn action) {
	a.srv.Handle(pattern, func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		sub, _ := server.SubjectFromContext(ctx)
		s := scope{ctx: ctx, db: a.db, actor: sub.ID, platform: platformSubject(sub.ID)}
		var err error
		if permission == "platform" {
			s.workspace = "00000000-0000-0000-0000-000000000000"
		} else if id := r.PathValue("boardID"); id != "" {
			var b store.Board
			b, err = a.srv.Board(ctx, id)
			s.workspace = b.WorkspaceID
			s.board = b.ID
		} else {
			var v store.Workspace
			v, err = a.srv.Workspace(ctx, r.PathValue("workspaceID"))
			s.workspace = v.ID
		}
		if err != nil {
			server.WriteError(w, err)
			return
		}
		if !enabled("CATALOG") {
			if permission == "" {
				server.WriteJSON(w, 200, object{"enabled": false})
			} else {
				server.WriteError(w, store.ErrNotFound)
			}
			return
		}
		input, err := routeInput(w, r, pattern)
		if err != nil {
			var issue problem
			if errors.As(err, &issue) {
				server.WriteJSON(w, issue.status, object{"code": issue.code})
				return
			}
			server.WriteError(w, err)
			return
		}
		write := r.Method != "GET"
		var result any
		status := 200
		err = pgx.BeginFunc(ctx, a.db.Pool(), func(tx pgx.Tx) error {
			s.tx = tx
			if write {
				if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "plugin/"+s.workspace); e != nil {
					return e
				}
			}
			if e := s.authorize(permission); e != nil {
				return e
			}
			path := r.Method + " " + r.URL.EscapedPath()
			key := r.Header.Get("Idempotency-Key")
			raw, e := json.Marshal(input)
			if e != nil {
				return e
			}
			digest := sha256.Sum256(raw)
			if write && key == "" && r.Method == "POST" {
				return invalid("idempotency_key_required")
			}
			if len(key) > 200 {
				return invalid("invalid_key")
			}
			if write && key != "" {
				prior, err := s.replay(path, key, digest[:])
				if err != nil {
					return err
				}
				if prior != nil {
					status, result = prior.status, prior.body
					return nil
				}
			}
			result, e = fn(&s, r, input)
			if e != nil {
				return e
			}
			if !write {
				return nil
			}
			status = writeStatus(r.Method, path)
			if key != "" {
				_, e = tx.Exec(ctx, `INSERT INTO plugin_requests(workspace_id,actor,resource,request_key,digest,status,response) VALUES($1,$2,$3,$4,$5,$6,$7)`, s.workspace, s.actor, path, key, digest[:], status, result)
				if e != nil {
					return e
				}
			}
			_, e = tx.Exec(ctx, `INSERT INTO plugin_audit(workspace_id,actor,resource) VALUES($1,$2,$3)`, s.workspace, s.actor, path)
			return e
		})
		if err != nil {
			writeRouteError(w, err)
			return
		}
		server.WriteJSON(w, status, result)
	})
}

func routeInput(w http.ResponseWriter, r *http.Request, pattern string) (object, error) {
	if r.Method == "GET" {
		return object{}, nil
	}
	if pattern == "POST "+ws+"images" && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return readUpload(w, r)
	}
	return server.ReadJSON[object](w, r)
}

type storedResponse struct {
	status int
	body   any
}

// The workspace lock and authorization must precede replay.
func (s *scope) replay(path, key string, digest []byte) (*storedResponse, error) {
	var same bool
	var prior storedResponse
	err := s.tx.QueryRow(s.ctx, `SELECT digest=$5,status,response FROM plugin_requests WHERE workspace_id=$1 AND actor=$2 AND resource=$3 AND request_key=$4`, s.workspace, s.actor, path, key, digest).Scan(&same, &prior.status, &prior.body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !same {
		return nil, conflict("idempotency_conflict")
	}
	return &prior, nil
}

func writeStatus(method, path string) int {
	if method != "POST" {
		return 200
	}
	if strings.HasSuffix(path, "/runs") || strings.HasSuffix(path, "/test") || strings.HasSuffix(path, "/retry") {
		return 202
	}
	return 201
}

func writeRouteError(w http.ResponseWriter, err error) {
	var p problem
	if errors.As(err, &p) {
		server.WriteJSON(w, p.status, object{"code": p.code, "message": p.code})
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = store.ErrNotFound
	}
	server.WriteError(w, err)
}

func platformSubject(actor string) bool {
	for _, id := range strings.Split(os.Getenv("HUSKY_PLUGINS_PLATFORM_SUBJECTS"), ",") {
		if actor != "" && actor == strings.TrimSpace(id) {
			return true
		}
	}
	return false
}
func (s *scope) authorize(need string) error {
	rows, err := s.tx.Query(s.ctx, `SELECT role,board_scope FROM plugin_grants WHERE workspace_id=$1 AND subject=$2 AND (board_scope='' OR board_scope=$3 OR $3='')`, s.workspace, s.actor, s.board)
	if err != nil {
		return err
	}
	defer rows.Close()
	s.manage = s.platform
	for rows.Next() {
		var role, b string
		if err := rows.Scan(&role, &b); err != nil {
			return err
		}
		s.read = true
		switch role {
		case "manager":
			s.manage = true
		case "operator":
			s.edit = s.edit || b == "" || b == s.board
		case "developer":
			s.develop = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.develop = s.develop || s.manage
	s.read = s.read || s.manage
	if !map[string]bool{"": true, "read": s.read, "manage": s.manage, "edit": s.edit, "develop": s.develop, "platform": s.platform}[need] {
		return server.ErrForbidden
	}
	return nil
}
func grant(s *scope, _ *http.Request, in object) (any, error) {
	actor, role, b := text(in["subject"]), text(in["role"]), text(in["boardId"])
	if actor == "" || actor == s.actor && !s.platform || !(role == "operator" || role == "reader" || role == "manager" && s.platform || role == "developer") {
		return nil, server.ErrForbidden
	}
	if b != "" {
		if role == "manager" || role == "developer" {
			return nil, invalid("invalid_scope")
		}
		var ok bool
		if err := s.tx.QueryRow(s.ctx, `SELECT EXISTS(SELECT 1 FROM boards WHERE workspace_id=$1 AND id::text=$2)`, s.workspace, b).Scan(&ok); err != nil {
			return nil, err
		}
		if !ok {
			return nil, store.ErrNotFound
		}
	}
	sql := `INSERT INTO plugin_grants(workspace_id,subject,board_scope,role) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`
	if in["revoke"] == true {
		sql = `DELETE FROM plugin_grants WHERE workspace_id=$1 AND subject=$2 AND board_scope=$3 AND role=$4`
	}
	_, err := s.tx.Exec(s.ctx, sql, s.workspace, actor, b, role)
	return object{"updated": true}, err
}
func listGrants(s *scope, _ *http.Request, _ object) (any, error) {
	return s.items(`SELECT jsonb_build_object('subject',subject,'boardId',board_scope,'role',role) FROM plugin_grants WHERE workspace_id=$1 ORDER BY subject,role`, s.workspace)
}
func listAudit(s *scope, _ *http.Request, _ object) (any, error) {
	return s.items(`SELECT jsonb_build_object('id',id,'actor',actor,'resource',resource,'createdAt',created_at) FROM plugin_audit WHERE workspace_id=$1 ORDER BY id DESC LIMIT 100`, s.workspace)
}
func (s *scope) items(sql string, args ...any) (object, error) {
	rows, err := s.tx.Query(s.ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	result, err := pgx.CollectRows(rows, pgx.RowTo[object])
	if result == nil {
		result = []object{}
	}
	return object{"items": result}, err
}
