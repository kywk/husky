package plugins

import (
	"testing"
)

func (f fixture) flow() object {
	f.t.Helper()
	f.t.Setenv("HUSKY_PLUGINS_DESIGN", "true")
	f.call("PUT", f.w+"grants", object{"role": "operator", "subject": "development-admin"}, 200)
	id := f.version()
	path := f.b + "flows/default/sit"
	d := f.call("GET", path, nil, 200)
	d["expectedRevision"] = 0
	d["enabled"] = true
	step := object{"id": "scan", "versionId": id, "enabled": true, "onError": "continue", "overrides": object{"threshold": 0}}
	d["groups"] = []any{object{"id": "g1", "steps": []any{step}}}
	f.call("PUT", f.b+"defaults/"+id, object{"expectedRevision": 0, "overrides": object{"threshold": 75}}, 200)
	f.call("PUT", path, d, 409)
	d["defaultsRevision"] = 1
	step["bindings"] = []any{object{"input": "report", "stepId": "scan", "output": "out"}}
	f.call("PUT", path, d, 422)
	delete(step, "bindings")
	return f.call("PUT", path, d, 200)
}
func TestFlow(t *testing.T) {
	f := setup(t)
	d := f.flow()
	step := obj(array(obj(array(d["groups"])[0])["steps"])[0])
	if number(obj(step["effectiveValue"])["threshold"]) != 0 {
		t.Fatal("lost zero override")
	}
	f.call("GET", f.b+"flows/default/local", nil, 404)
	if len(array(f.call("GET", f.b+"flows", nil, 200)["items"])) != 1 {
		t.Fatal("summary")
	}
}
