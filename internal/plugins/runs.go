package plugins

import (
	"errors"
	"github.com/jackc/pgx/v5"
	pr "husky/internal/pluginrunner"
	ps "husky/internal/pluginsource"
	"husky/internal/server"
	"husky/internal/store"
	"net/http"
	"time"
)

func (a api) runs() {
	a.route("GET "+bs+"runs", "read", history)
	a.route("GET "+bs+"runs/{id}", "read", detail)
	a.route("GET "+bs+"runs/{id}/logs", "edit", logs)
	a.route("POST "+flowPath+"/runs", "edit", manual)
	a.route("POST "+flowPath+"/test", "edit", testFlow)
	a.route("POST "+ws+"drafts/{id}/test", "develop", testDraft)
	a.route("GET "+ws+"tests/{id}", "read", testResult)
	for _, cmd := range []string{"retry", "cancel", "reconcile"} {
		a.route("POST "+bs+"runs/{id}/"+cmd, "edit", command(cmd))
	}
	const out = bs + "runs/{id}/outputs/{output}"
	a.route("PUT "+out+"/lock", "manage", lockOutput)
	a.srv.Handle("GET "+out+"/download", a.download)
}
func stringList(v any) []string {
	var out []string
	for _, x := range array(v) {
		out = append(out, text(x))
	}
	return out
}
func makeStep(x, spec object, image string) pr.Step {
	rt, i, c := obj(spec["runtime"]), obj(spec["inputs"]), obj(spec["completion"])
	step := pr.Step{ID: text(x["id"]), VersionID: text(x["versionId"]), Enabled: x["enabled"] == true, Image: image, Command: stringList(rt["command"]), Args: stringList(rt["args"]), Parameters: obj(x["effectiveValue"]), TimeoutSeconds: number(rt["timeoutSeconds"]), CPUMillis: number(rt["cpuMillis"]), MemoryMiB: number(rt["memoryMiB"]), ScratchMiB: number(rt["scratchMiB"]), Source: text(i["source"]), Artifacts: text(i["artifacts"]), ResultFile: text(c["resultFile"]), OnError: text(x["onError"])}
	for _, v := range array(c["successExitCodes"]) {
		step.SuccessExitCodes = append(step.SuccessExitCodes, number(v))
	}
	if q := obj(c["check"]); q != nil {
		step.Check = &pr.Check{Metric: text(q["metric"]), Operator: text(q["operator"]), Parameter: text(q["parameter"])}
	}
	for _, v := range array(spec["outputs"]) {
		o := obj(v)
		step.Outputs = append(step.Outputs, pr.Output{Name: text(o["name"]), Path: text(o["path"]), MediaType: text(o["mediaType"]), Required: o["required"] == true})
	}
	for _, v := range array(spec["connections"]) {
		o := obj(v)
		step.Connections = append(step.Connections, pr.Connection{Alias: text(o["alias"]), Action: text(o["action"])})
	}
	for _, v := range array(x["bindings"]) {
		b := obj(v)
		name := text(b["input"])
		port := ports(i["upstream"])[name]
		step.Bindings = append(step.Bindings, pr.Binding{Input: name, StepID: text(b["stepId"]), Output: text(b["output"]), MediaType: text(port["mediaType"]), Required: port["required"] == true})
	}
	return step
}
func (s *scope) plan(f object) (pr.Plan, error) {
	p := pr.Plan{WorkspaceID: s.workspace}
	groups := array(f["groups"])
	if src := obj(f["source"]); src["mode"] == "prepared" {
		// A preparation script is an approved, read-only validation step; it cannot replace source.
		groups = append([]any{object{"steps": []any{object{"id": "@prepare", "versionId": src["scriptVersionId"], "enabled": true, "onError": "stop"}}}}, groups...)
	}
	for _, g := range groups {
		group := []pr.Step{}
		for _, v := range array(obj(g)["steps"]) {
			x := obj(v)
			if x["enabled"] != true {
				group = append(group, pr.Step{ID: text(x["id"])})
				continue
			}
			version, err := s.get("", "version", text(x["versionId"]))
			if err != nil || version["status"] != "published" {
				return p, conflict("version_disabled")
			}
			schema := obj(version["schema"])
			if x["id"] == "@prepare" {
				x["effectiveValue"], _, err = resolve(schema)
				if err != nil || len(array(schema["connections"])) != 0 {
					return p, invalid("invalid_preparation")
				}
			}
			group = append(group, makeStep(x, schema, text(version["digest"])))
		}
		p.Groups = append(p.Groups, group)
	}
	return p, nil
}
func (s *scope) enqueue(p pr.Plan, e ps.Event, f object, kind, parent, reason string) (object, error) {
	id := uid()
	p.AttemptID = id
	if p.FamilyID == "" {
		p.FamilyID = id
	}
	p.DryRun = kind == "test"
	if !enabled("MANUAL") && kind != "automatic" {
		return nil, problem{503, "dispatch_paused"}
	}
	var reserved int64
	steps := []object{}
	for _, group := range p.Groups {
		for _, x := range group {
			if x.Enabled && len(x.Outputs) > 0 {
				reserved += 64 << 20
			}
			steps = append(steps, object{"id": x.ID, "versionId": x.VersionID, "execution": "queued"})
		}
	}
	if len(steps) == 0 {
		return nil, invalid("empty_flow")
	}
	d := object{"boardId": s.board, "workspaceId": s.workspace, "runId": id, "parentRunId": parent, "lineId": e.LineID, "stageId": e.StageID, "targetId": e.TargetID, "sourceRunId": e.SourceRunID, "attemptId": e.AttemptID, "pipelineId": e.PipelineID, "sha": e.SHA, "kind": kind, "execution": "queued", "actor": s.actor, "reason": reason, "createdAt": time.Now().UTC().Format(time.RFC3339Nano), "flowRevision": f["revision"], "steps": steps}
	if p.DryRun {
		d["testRunId"] = id
	}
	if err := s.reserve(reserved); err != nil {
		return nil, err
	}
	inputs := object{"source": f["source"], "artifacts": f["artifacts"]}
	_, err := s.tx.Exec(s.ctx, `INSERT INTO plugin_jobs(id,workspace_id,board_scope,family,state,manifest,evidence,inputs,reserved_bytes) VALUES($1,$2,$3,$4,'queued',$5,$6,$7,$8)`, id, s.workspace, s.board, p.FamilyID, p, e, inputs, reserved)
	if err != nil {
		return nil, err
	}
	return s.save(s.board, "run", id, 0, d)
}
func manual(s *scope, r *http.Request, in object) (any, error) {
	line, stage := r.PathValue("line"), r.PathValue("stage")
	f, err := s.get(s.board, "flow", line+"/"+stage)
	if err != nil {
		return nil, err
	}
	if f["enabled"] != true || number(in["expectedRevision"]) != number(f["revision"]) {
		return nil, conflict("revision_conflict")
	}
	if text(in["reason"]) == "" {
		return nil, invalid("reason_required")
	}
	if _, _, err = s.revisions(line, stage); err != nil {
		return nil, err
	}
	if err = s.compile(f, time.Time{}); err != nil {
		return nil, err
	}
	p, err := s.plan(f)
	if err != nil {
		return nil, err
	}
	e, err := (ps.Reader{DB: s.db}).Manual(s.ctx, s.board, line, stage, text(in["sourceRunId"]), text(in["attemptId"]))
	if err != nil {
		return nil, invalid("source_mismatch")
	}
	return s.enqueue(p, e, f, "manual", "", text(in["reason"]))
}
func testFlow(s *scope, r *http.Request, in object) (any, error) {
	v, err := flow(s, r, in)
	if err != nil {
		return nil, err
	}
	f := obj(v)
	p, err := s.plan(f)
	if err != nil {
		return nil, err
	}
	return s.enqueue(p, ps.Event{LineID: r.PathValue("line"), StageID: r.PathValue("stage")}, f, "test", "", "")
}
func testDraft(s *scope, r *http.Request, in object) (any, error) {
	v, err := publish(false)(s, r, in)
	if err != nil {
		return nil, err
	}
	spec := obj(obj(v)["schema"])
	vals, _, err := resolve(spec)
	if err != nil {
		return nil, err
	}
	image, _ := s.get("", "image", text(obj(spec["runtime"])["imageId"]))
	step := makeStep(object{"id": "draft", "versionId": "draft:" + r.PathValue("id"), "effectiveValue": vals, "enabled": true}, spec, text(image["digest"]))
	return s.enqueue(pr.Plan{WorkspaceID: s.workspace, Groups: [][]pr.Step{{step}}}, ps.Event{}, object{}, "test", "", "")
}
func testResult(s *scope, r *http.Request, _ object) (any, error) {
	var d object
	err := s.tx.QueryRow(s.ctx, `SELECT data FROM plugin_current WHERE workspace_id=$1 AND kind='run' AND id=$2 AND data->>'kind'='test' AND data->>'actor'=$3`, s.workspace, r.PathValue("id"), s.actor).Scan(&d)
	return d, err
}
func history(s *scope, r *http.Request, _ object) (any, error) {
	q := r.URL.Query()
	rows, e := s.items(`SELECT data FROM plugin_current WHERE workspace_id=$1 AND board_scope=$2 AND kind='run'
 AND ($3='' OR data->>'lineId'=$3) AND ($4='' OR data->>'stageId'=$4) AND ($5='' OR data->>'sourceRunId'=$5)
 AND ($6='' OR data->>'execution'=$6) AND ($7='' OR data->>'kind'=$7) AND ($8='' OR data->>'createdAt'<$8)
 ORDER BY data->>'createdAt' DESC LIMIT 51`, s.workspace, s.board, q.Get("lineId"), q.Get("stageId"), q.Get("sourceRunId"), q.Get("status"), q.Get("kind"), q.Get("cursor"))
	if e != nil {
		return nil, e
	}
	items := rows["items"].([]object)
	if len(items) > 50 {
		rows["nextCursor"] = items[49]["createdAt"]
		rows["items"] = items[:50]
	}
	return rows, nil
}
func detail(s *scope, r *http.Request, _ object) (any, error) {
	id := r.PathValue("id")
	d, e := s.get(s.board, "run", id)
	if e != nil {
		return nil, e
	}
	files, e := s.items(`SELECT jsonb_build_object('id',id,'name',name,'stepId',step_id,'locked',locked,'revision',revision,'expired',content IS NULL,'digest',digest) FROM plugin_outputs WHERE workspace_id=$1 AND run_id=$2 ORDER BY id`, s.workspace, id)
	if e != nil {
		return nil, e
	}
	d["outputs"] = files["items"]
	return d, nil
}
func logs(s *scope, r *http.Request, _ object) (any, error) {
	d, e := s.get(s.board, "log", r.PathValue("id"))
	if errors.Is(e, pgx.ErrNoRows) {
		return object{"items": []any{}}, nil
	}
	return d, e
}
func lockOutput(s *scope, r *http.Request, in object) (any, error) {
	tag, err := s.tx.Exec(s.ctx, `UPDATE plugin_outputs o SET locked=$1,revision=revision+1 FROM plugin_jobs j WHERE j.id=o.run_id AND j.board_scope=$2 AND o.workspace_id=$3 AND o.run_id=$4 AND o.id=$5 AND o.revision=$6 AND content IS NOT NULL`, in["locked"], s.board, s.workspace, r.PathValue("id"), r.PathValue("output"), number(in["expectedRevision"]))
	if err == nil && tag.RowsAffected() != 1 {
		return nil, conflict("revision_conflict")
	}
	return object{"updated": true}, err
}
func (a api) download(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	b, err := a.srv.Board(ctx, r.PathValue("boardID"))
	if err != nil {
		server.WriteError(w, err)
		return
	}
	sub, _ := server.SubjectFromContext(ctx)
	var data []byte
	var digest string
	err = pgx.BeginFunc(ctx, a.db.Pool(), func(tx pgx.Tx) error {
		s := scope{ctx: ctx, tx: tx, workspace: b.WorkspaceID, board: b.ID, actor: sub.ID, platform: platformSubject(sub.ID)}
		if !enabled("CATALOG") {
			return store.ErrNotFound
		}
		if e := s.authorize("read"); e != nil {
			return e
		}
		return tx.QueryRow(ctx, `SELECT content,digest FROM plugin_outputs o JOIN plugin_jobs j ON j.id=o.run_id WHERE j.board_scope=$1 AND o.workspace_id=$2 AND o.run_id=$3 AND o.id=$4`, b.ID, b.WorkspaceID, r.PathValue("id"), r.PathValue("output")).Scan(&data, &digest)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = store.ErrNotFound
		}
		server.WriteError(w, err)
		return
	}
	if data == nil {
		server.WriteJSON(w, 410, object{"code": "output_expired"})
		return
	}
	if digest != checksum(data) {
		server.WriteError(w, errors.New("output mismatch"))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("X-Content-SHA256", digest)
	_, _ = w.Write(data)
}
