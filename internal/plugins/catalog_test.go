package plugins

import (
	"strings"
	"testing"
)

func (f fixture) version() string {
	f.t.Helper()
	f.t.Setenv("HUSKY_PLUGINS_REGISTRIES", "registry.example")
	img := f.call("POST", f.w+"images", object{"reference": "registry.example/tools/scan@sha256:" + strings.Repeat("a", 64)}, 201)
	id := text(img["id"])
	f.call("POST", f.w+"images/"+id+"/approve", object{"expectedRevision": 1}, 201)
	raw := `apiVersion: husky/v1
kind: Plugin
metadata: {name: scan, displayName: 掃描, category: review, version: 1.0.0}
runtime: {command: [/app/scan], imageId: "` + id + `", timeoutSeconds: 60, cpuMillis: 1000, memoryMiB: 64, scratchMiB: 16}
inputs: {source: none, artifacts: none}
parameters:
  threshold: {type: integer, min: 0, max: 100, label: 分數, default: 80, overridable: true}
completion: {successExitCodes: [0]}
connections: [{alias: mail, action: notify}]
`
	draft := f.call("POST", f.w+"templates", object{"name": "scan", "yaml": raw}, 201)
	path := f.w + "drafts/" + text(draft["draftId"])
	f.call("POST", path+"/validate", object{"expectedRevision": 1, "yaml": raw + "unknown: true"}, 422)
	v := f.call("POST", path+"/publish", object{"expectedRevision": 1, "yaml": raw}, 201)
	return text(v["versionId"])
}
func TestCatalog(t *testing.T) {
	f := setup(t)
	id := f.version()
	if id == "" || len(array(f.call("GET", f.w+"templates", nil, 200)["items"])) != 1 {
		t.Fatal("version missing")
	}
	f.call("POST", f.w+"versions/"+id+"/disable", object{"expectedRevision": 0}, 409)
	f.call("POST", f.w+"versions/"+id+"/disable", object{"expectedRevision": 1}, 201)
}
