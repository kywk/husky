package plugins

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCompileSnapshot(t *testing.T) {
	f := setup(t)
	tx, err := f.db.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	s := scope{tx: tx, ctx: t.Context(), workspace: strings.Split(f.w, "/")[4], board: strings.Split(f.b, "/")[4]}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err = tx.Exec(t.Context(), `INSERT INTO plugin_documents VALUES
 ($1,'','version','v',1,'{"status":"published","displayName":"Scan","schema":{
 "parameters":{"x":{"type":"integer","overridable":true,"default":80}},
 "inputs":{"upstream":[{"name":"in","mediaType":"text/plain"}]},
 "outputs":[{"name":"out","mediaType":"text/plain"},{"name":"bad","mediaType":"application/json"}]}}',$3),
 ($1,'','version','off',1,'{"status":"disabled"}',$3),
 ($1,$2,'defaults','v',1,'{"overrides":{"x":75}}',$3),
 ($1,$2,'defaults','v',2,'{"overrides":{"x":90}}',$3::timestamptz+interval '1 second')`, s.workspace, s.board, at)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, output, code string
		same               bool
	}{
		{"cross", "out", "", false},
		{"same", "out", "invalid_binding", true},
		{"media", "bad", "invalid_binding", false},
		{"disabled", "out", "version_disabled", false},
		{"empty", "", "empty_flow", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			build := func(resolved bool) object {
				step := func(id string) object {
					return object{"id": id, "versionId": "v", "enabled": true, "onError": "stop", "overrides": object{}}
				}
				a, b := step("a"), step("b")
				b["overrides"] = object{"x": float64(0)}
				b["bindings"] = []any{object{"input": "in", "stepId": "a", "output": tc.output}}
				if tc.name == "disabled" {
					b["versionId"] = "off"
				}
				if resolved {
					a["displayName"], a["effectiveValue"], a["origin"] = "Scan", object{"x": 75}, object{"x": "board"}
					if tc.name != "disabled" {
						b["displayName"], b["effectiveValue"], b["origin"] = "Scan", object{"x": float64(0)}, object{"x": "stage"}
					}
				}
				groups := []any{object{"id": "g", "steps": []any{a}}, object{"id": "h", "steps": []any{b}}}
				if tc.same {
					groups = []any{object{"id": "g", "steps": []any{a, b}}}
				}
				if tc.name == "empty" {
					groups = []any{}
				}
				return object{"enabled": true, "trigger": "manual", "source": object{"mode": "sha"}, "groups": groups}
			}
			flow := build(false)
			err := s.compile(flow, at)
			if (err == nil) != (tc.code == "") || err != nil && err.Error() != tc.code {
				t.Fatalf("want %q got %v", tc.code, err)
			}
			got, e := json.Marshal(flow)
			want, _ := json.Marshal(build(true))
			if e != nil || string(got) != string(want) {
				t.Fatalf("got %s want %s", got, want)
			}
		})
	}
}

func TestCompileSourceErrors(t *testing.T) {
	f := setup(t)
	tx, err := f.db.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	s := scope{ctx: t.Context(), tx: tx, workspace: strings.Split(f.w, "/")[4]}
	for _, tc := range []struct{ mode, path, code string }{
		{"unknown", "file", "invalid_source"},
		{"prepared", "file", "unapproved_preparation"},
		{"none", "../file", "invalid_artifact"},
	} {
		flow := object{"enabled": true, "trigger": "manual", "source": object{"mode": tc.mode, "scriptVersionId": "missing"}, "artifacts": object{"paths": []any{tc.path}}}
		before, _ := json.Marshal(flow)
		err := s.compile(flow, time.Time{})
		after, _ := json.Marshal(flow)
		if err == nil || err.Error() != tc.code || string(before) != string(after) {
			t.Fatalf("want %s, got %v, flow %s", tc.code, err, after)
		}
	}
}
