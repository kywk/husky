package plugins

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGrantAndAuditListing(t *testing.T) {
	f := setup(t)
	board := strings.Split(f.b, "/")[4]
	f.call("PUT", f.w+"grants", object{"role": "operator", "subject": "dev-b", "boardId": board}, 200)
	f.call("PUT", f.w+"grants", object{"role": "developer", "subject": "dev-a"}, 200)
	items := array(f.call("GET", f.w+"grants", nil, 200)["items"])
	if len(items) != 2 || obj(items[0])["subject"] != "dev-a" || obj(items[1])["boardId"] != board {
		t.Fatalf("grants: %v", items)
	}
	f.call("PUT", f.w+"grants", object{"role": "developer", "subject": "dev-a", "revoke": true}, 200)
	if items = array(f.call("GET", f.w+"grants", nil, 200)["items"]); len(items) != 1 {
		t.Fatalf("revoke: %v", items)
	}
	audit := array(f.call("GET", f.w+"audit", nil, 200)["items"])
	if len(audit) != 3 || obj(audit[0])["actor"] != "development-admin" ||
		number(obj(audit[0])["id"]) <= number(obj(audit[2])["id"]) {
		t.Fatalf("audit: %v", audit)
	}
	t.Setenv("HUSKY_PLUGINS_PLATFORM_SUBJECTS", "")
	f.call("GET", f.w+"audit", nil, 403)
}

func TestOutputLockAndDownload(t *testing.T) {
	f := setup(t)
	workspace, board := strings.Split(f.w, "/")[4], strings.Split(f.b, "/")[4]
	content := []byte("report")
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO plugin_jobs(id,workspace_id,board_scope,family,state,manifest,evidence,reserved_bytes) VALUES('run',$1,$2,'run','succeeded','{}','{}',0)`, []any{workspace, board}},
		{`INSERT INTO plugin_outputs(id,workspace_id,run_id,step_id,name,digest,content) VALUES('ok',$1,'run','scan','report',$2,$3)`, []any{workspace, checksum(content), content}},
		{`INSERT INTO plugin_outputs(id,workspace_id,run_id,step_id,name,digest) VALUES('gone',$1,'run','scan','old','x')`, []any{workspace}},
		{`INSERT INTO plugin_outputs(id,workspace_id,run_id,step_id,name,digest,content) VALUES('bad',$1,'run','scan','bad','x',$2)`, []any{workspace, content}},
	} {
		if _, err := f.db.Pool().Exec(t.Context(), stmt.sql, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
	path := f.b + "runs/run/outputs/"
	f.call("PUT", path+"ok/lock", object{"locked": true, "expectedRevision": 1}, 200)
	f.call("PUT", path+"ok/lock", object{"locked": false, "expectedRevision": 1}, 409)
	f.call("PUT", path+"gone/lock", object{"locked": true, "expectedRevision": 1}, 409)

	r := httptest.NewRequest("GET", path+"ok/download", nil)
	r.Header.Set("Authorization", "Bearer plugin-test-only")
	w := httptest.NewRecorder()
	f.srv.ServeHTTP(w, r)
	if w.Code != 200 || w.Body.String() != "report" || w.Header().Get("X-Content-SHA256") != checksum(content) ||
		w.Header().Get("Content-Disposition") != "attachment" || w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("download %d %v %q", w.Code, w.Header(), w.Body.String())
	}
	if got := f.call("GET", path+"gone/download", nil, 410); got["code"] != "output_expired" {
		t.Fatal(got)
	}
	f.call("GET", path+"missing/download", nil, 404)
	f.call("GET", path+"bad/download", nil, 500)
	t.Setenv("HUSKY_PLUGINS_PLATFORM_SUBJECTS", "")
	f.call("GET", path+"ok/download", nil, 403)
	t.Setenv("HUSKY_PLUGINS_CATALOG", "false")
	f.call("GET", path+"ok/download", nil, 404)
}

func TestDraftTestIsDryRunAndPrivate(t *testing.T) {
	f := setup(t)
	d := f.flow()
	id := f.versionYAML()
	draft := f.call("POST", f.w+"templates", object{"name": "scan2", "yaml": id}, 201)
	path := f.w + "drafts/" + text(draft["draftId"]) + "/test"
	in := object{"expectedRevision": 1, "yaml": id}
	f.call("POST", path, in, 503)
	t.Setenv("HUSKY_PLUGINS_MANUAL", "true")
	run := text(f.call("POST", path, in, 202)["testRunId"])
	got := f.call("GET", f.w+"tests/"+run, nil, 200)
	if got["kind"] != "test" || got["execution"] != "queued" || len(array(got["steps"])) != 1 {
		t.Fatalf("test result: %v", got)
	}
	f.call("GET", f.w+"tests/missing", nil, 404)
	f.call("POST", f.b+"flows/default/sit/runs", object{"expectedRevision": number(d["revision"]) + 1, "reason": "x"}, 409)
	f.call("POST", f.b+"flows/default/sit/runs", object{"expectedRevision": d["revision"], "reason": ""}, 422)
	f.call("POST", f.b+"flows/default/sit/runs", object{"expectedRevision": d["revision"], "reason": "x", "sourceRunId": "missing"}, 422)

	step := obj(array(obj(array(d["groups"])[0])["steps"])[0])
	refs := array(f.call("GET", f.w+"versions/"+text(step["versionId"])+"/references", nil, 200)["items"])
	if len(refs) != 1 || obj(refs[0])["stageId"] != "sit" {
		t.Fatalf("references: %v", refs)
	}
}

// versionYAML 沿用已核准映像產生第二個範本的 YAML。
func (f fixture) versionYAML() string {
	f.t.Helper()
	images := array(f.call("GET", f.w+"images", nil, 200)["items"])
	return `apiVersion: husky/v1
kind: Plugin
metadata: {name: scan2, displayName: 掃描二, category: review, version: 1.0.0}
runtime: {command: [/app/scan], imageId: "` + text(obj(images[0])["id"]) + `", timeoutSeconds: 60, cpuMillis: 1000, memoryMiB: 64, scratchMiB: 16}
inputs: {source: none, artifacts: none}
completion: {successExitCodes: [0]}
`
}
