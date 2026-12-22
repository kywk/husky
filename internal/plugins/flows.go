package plugins

import (
	"errors"
	"github.com/jackc/pgx/v5"
	"husky/internal/store"
	"net/http"
	"time"
)

const flowPath = bs + "flows/{line}/{stage}"

func (a api) flows() {
	a.route("GET "+bs+"defaults/{id}", "read", defaults)
	a.route("PUT "+bs+"defaults/{id}", "edit", defaults)
	a.route("GET "+bs+"flows", "read", summary)
	a.route("GET "+flowPath, "read", flow)
	a.route("PUT "+flowPath, "edit", flow)
	a.route("POST "+flowPath+"/validate", "edit", flow)
}
func summary(s *scope, _ *http.Request, _ object) (any, error) {
	return s.items(`SELECT d.data || jsonb_build_object('latest',(
 SELECT r.data-'plan'-'evidence'-'logs' FROM plugin_current r WHERE r.workspace_id=d.workspace_id AND r.board_scope=d.board_scope AND r.kind='run' AND r.data->>'lineId'=d.data->>'lineId' AND r.data->>'stageId'=d.data->>'stageId' AND r.data->>'kind'<>'test' ORDER BY r.data->>'createdAt' DESC LIMIT 1))
 FROM plugin_current d JOIN deployment_line_stages st ON st.board_id::text=$2 AND st.line_id=d.data->>'lineId' AND st.stage_id=d.data->>'stageId' AND st.kind<>'tracking'
 WHERE d.workspace_id=$1 AND d.board_scope=$2::text AND d.kind='flow'`, s.workspace, s.board)
}
func defaults(s *scope, r *http.Request, in object) (any, error) {
	id := r.PathValue("id")
	v, err := s.get("", "version", id)
	if err != nil {
		return nil, err
	}
	if r.Method == "GET" {
		d, e := s.optional(s.board, "defaults", id)
		if e == nil && d["overrides"] == nil {
			d["overrides"] = object{}
		}
		return d, e
	}
	if !enabled("DESIGN") {
		return nil, store.ErrNotFound
	}
	_, _, err = resolve(obj(v["schema"]), obj(in["overrides"]))
	if err != nil {
		return nil, err
	}
	return s.save(s.board, "defaults", id, number(in["expectedRevision"]), object{"overrides": in["overrides"]})
}
func resolve(spec object, layers ...object) (object, object, error) {
	params := obj(spec["parameters"])
	vals, origins := object{}, object{}
	for k, p := range params {
		vals[k] = obj(p)["default"]
		origins[k] = "template"
	}
	for i, layer := range layers {
		if layer == nil {
			return nil, nil, invalid("invalid_overrides")
		}
		for k, value := range layer {
			p := obj(params[k])
			if p["overridable"] != true {
				return nil, nil, invalid("locked_parameter")
			}
			if !validValue(p, value) {
				return nil, nil, invalid("invalid_parameter_" + k)
			}
			vals[k] = value
			origins[k] = []string{"board", "stage"}[i]
		}
	}
	return vals, origins, nil
}
func (s *scope) revisions(line, stage string) (int, int, error) {
	var topo, defaults int
	e := s.tx.QueryRow(s.ctx, `SELECT config_revision,(SELECT COALESCE(sum(revision),0) FROM plugin_current WHERE workspace_id=$1 AND board_scope=$2 AND kind='defaults')
 FROM deployment_line_stages WHERE board_id::text=$2 AND line_id=$3 AND stage_id=$4 AND kind<>'tracking'`, s.workspace, s.board, line, stage).Scan(&topo, &defaults)
	return topo, defaults, e
}
func flow(s *scope, r *http.Request, in object) (any, error) {
	line, stage := r.PathValue("line"), r.PathValue("stage")
	topo, defs, e := s.revisions(line, stage)
	if e != nil {
		return nil, e
	}
	id := line + "/" + stage
	if r.Method == "GET" {
		d, err := s.optional(s.board, "flow", id)
		if err != nil {
			return nil, err
		}
		if d["groups"] == nil {
			d = object{"revision": 0, "enabled": false, "trigger": "deployment.succeeded", "groups": []any{}, "source": object{"mode": "sha"}}
		}
		d["topologyRevision"] = topo
		d["defaultsRevision"] = defs
		d["lineId"] = line
		d["stageId"] = stage
		return d, nil
	}
	if !enabled("DESIGN") {
		return nil, store.ErrNotFound
	}
	if number(in["topologyRevision"]) != topo || number(in["defaultsRevision"]) != defs {
		return nil, conflict("revision_conflict")
	}
	d := object{"lineId": line, "stageId": stage, "topologyRevision": topo, "defaultsRevision": defs}
	for _, k := range []string{"enabled", "trigger", "groups", "source", "artifacts"} {
		d[k] = in[k]
	}
	if e = s.compile(d, time.Time{}); e != nil {
		return nil, e
	}
	if r.Method == "POST" {
		return d, nil
	}
	return s.save(s.board, "flow", id, number(in["expectedRevision"]), d)
}
func (s *scope) at(kind, id string, at time.Time) (object, error) {
	if at.IsZero() {
		return s.get(s.board, kind, id)
	}
	var d object
	e := s.tx.QueryRow(s.ctx, `SELECT data FROM plugin_documents WHERE workspace_id=$1 AND board_scope=$2 AND kind=$3 AND id=$4 AND recorded_at<=$5 ORDER BY revision DESC LIMIT 1`, s.workspace, s.board, kind, id, at).Scan(&d)
	return d, e
}
func ports(v any) map[string]object {
	out := map[string]object{}
	for _, p := range array(v) {
		d := obj(p)
		out[text(d["name"])] = d
	}
	return out
}

// compile freezes resolved parameters. Only prior enabled groups contribute output ports.
func (s *scope) compile(f object, at time.Time) error {
	if _, ok := f["enabled"].(bool); !ok || !one(f["trigger"], "manual", "deployment.succeeded", "deployment.failed", "pipeline.succeeded", "pipeline.failed", "pipeline.finished") {
		return invalid("invalid_trigger")
	}
	if err := s.validateSource(f); err != nil {
		return err
	}
	c := flowCompiler{scope: s, at: at, mode: text(obj(f["source"])["mode"]), seen: map[string]bool{}, before: stepOutputs{}}
	if array(f["groups"]) == nil {
		return invalid("invalid_groups")
	}
	for _, group := range array(f["groups"]) {
		g := obj(group)
		gid := text(g["id"])
		if !identifier.MatchString(gid) || c.seen[gid] || len(array(g["steps"])) == 0 {
			return invalid("invalid_group")
		}
		c.seen[gid] = true
		next := stepOutputs{}
		for _, step := range array(g["steps"]) {
			if err := c.compileStep(obj(step), next); err != nil {
				return err
			}
		}
		for k, v := range next {
			c.before[k] = v
		}
	}
	if f["enabled"] == true && len(c.before) == 0 {
		return invalid("empty_flow")
	}
	return nil
}

func (s *scope) validateSource(f object) error {
	src := obj(f["source"])
	if !one(src["mode"], "sha", "none", "prepared") {
		return invalid("invalid_source")
	}
	if src["mode"] == "prepared" {
		v, err := s.get("", "version", text(src["scriptVersionId"]))
		if err != nil || v["status"] != "published" || len(array(obj(v["schema"])["connections"])) > 0 {
			return invalid("unapproved_preparation")
		}
	}
	for _, p := range array(obj(f["artifacts"])["paths"]) {
		if !safePath(text(p)) {
			return invalid("invalid_artifact")
		}
	}
	return nil
}

type stepOutputs map[string]map[string]object

type flowCompiler struct {
	scope  *scope
	at     time.Time
	mode   string
	seen   map[string]bool
	before stepOutputs
}

func (c *flowCompiler) compileStep(x object, next stepOutputs) error {
	id := text(x["id"])
	ver := text(x["versionId"])
	on, ok := x["enabled"].(bool)
	if !ok || c.seen[id] || !identifier.MatchString(id) || len(c.seen) > 128 || !one(x["onError"], "continue", "stop") {
		return invalid("invalid_step")
	}
	c.seen[id] = true
	v, err := c.scope.get("", "version", ver)
	if err != nil {
		return err
	}
	if on && v["status"] != "published" {
		return conflict("version_disabled")
	}
	spec := obj(v["schema"])
	inputs := obj(spec["inputs"])
	if on && inputs["source"] == "required" && c.mode == "none" {
		return invalid("missing_source")
	}
	if err := c.resolveStep(x, v, ver); err != nil {
		return err
	}
	if err := bindInputs(x, inputs, c.before, on); err != nil {
		return err
	}
	if on {
		next[id] = ports(spec["outputs"])
	}
	return nil
}

func (c *flowCompiler) resolveStep(x, v object, ver string) error {
	def, err := c.scope.at("defaults", ver, c.at)
	if errors.Is(err, pgx.ErrNoRows) {
		def = object{"overrides": object{}}
	} else if err != nil {
		return err
	}
	values, origins, err := resolve(obj(v["schema"]), obj(def["overrides"]), obj(x["overrides"]))
	if err != nil {
		return err
	}
	x["effectiveValue"] = values
	x["origin"] = origins
	x["displayName"] = v["displayName"]
	return nil
}

func bindInputs(x, inputs object, before stepOutputs, on bool) error {
	needs := ports(inputs["upstream"])
	for _, b := range array(x["bindings"]) {
		m := obj(b)
		input := text(m["input"])
		out := before[text(m["stepId"])][text(m["output"])]
		if out == nil || needs[input] == nil || needs[input]["mediaType"] != out["mediaType"] {
			return invalid("invalid_binding")
		}
		delete(needs, input)
	}
	if on {
		for _, p := range needs {
			if p["required"] == true {
				return invalid("missing_binding")
			}
		}
	}
	return nil
}
