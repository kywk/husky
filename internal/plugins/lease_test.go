package plugins

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"husky/internal/pluginrunner"
	"husky/internal/plugintransport"
)

func TestLeasePoolAndExpiry(t *testing.T) {
	t.Setenv("HUSKY_PLUGINS_RUNNERS", `{"cert":"pool"}`)
	if v, err := leasePool("cert"); err != nil || v != "pool" {
		t.Fatal(v, err)
	}
	if _, err := leasePool("other"); err == nil {
		t.Fatal("unregistered runner")
	}
	t.Setenv("HUSKY_PLUGINS_RUNNERS", "invalid")
	if _, err := leasePool("cert"); err == nil {
		t.Fatal("invalid runner config")
	}
	if expiredState("preparing", 1) != "queued" || expiredState("preparing", 2) != "queued" || expiredState("preparing", 3) != "failed" || expiredState("running", 1) != "unknown" {
		t.Fatal("unsafe replay")
	}
}

func TestLeaseProjection(t *testing.T) {
	s := pluginrunner.Step{ID: "scan", VersionID: "v", Enabled: true, OnError: "stop", Check: &pluginrunner.Check{Parameter: "min", Operator: "gte"}, Parameters: map[string]any{"min": 85.0}, Outputs: []pluginrunner.Output{{Name: "report", Path: "a.txt", Required: true}}}
	plan := pluginrunner.Plan{Groups: [][]pluginrunner.Step{{s}, {{ID: "mail", Enabled: true}}}}
	score, minScore := 72.0, 85.0
	data := []byte("ok")
	file := pluginrunner.File{Path: "a.txt", Data: data, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}
	r := plugintransport.Report{Result: pluginrunner.Result{Execution: "succeeded", Check: "advisory", Steps: []pluginrunner.StepResult{
		{ID: "scan", Execution: "succeeded", Score: &score, Threshold: &minScore, Check: "advisory", Outputs: map[string]pluginrunner.File{"report": file}},
		{ID: "mail", Execution: "succeeded", Warnings: []string{"source", "secret"}},
	}}}
	rows, err := leaseSteps(plan, r)
	if err != nil || len(rows) != 2 || rows[0]["versionId"] != "v" || rows[0]["check"] != "advisory" || rows[0]["outputs"] != nil || len(array(rows[1]["warnings"])) != 1 {
		t.Fatal(rows, err)
	}
	deny := func() {
		t.Helper()
		if _, err := leaseSteps(plan, r); err == nil {
			t.Fatal("accepted inconsistent report")
		}
	}
	score = 85
	deny()
	score = 72
	r.Result.Steps[1].ID = "foreign"
	deny()
	r.Result.Steps[1].ID = "mail"
	files := r.Result.Steps[0].Outputs
	files["extra"] = file
	deny()
	delete(files, "extra")
	data[0] = 'x'
	deny()
	delete(files, "report")
	deny()
	r.Result.Steps[0] = pluginrunner.StepResult{ID: "scan", Execution: "unknown", Reason: "sensitive value"}
	r.Result.Check = ""
	r.Result.Execution = "unknown"
	deny()
	r.Result.Steps[1].Execution = "skipped"
	rows, err = leaseSteps(plan, r)
	if err != nil || rows[0]["reason"] != "runner_error" {
		t.Fatal(rows, err)
	}
	failure := plugintransport.Report{Failure: "prepare_failed", Result: pluginrunner.Result{Execution: "failed"}}
	rows, err = leaseSteps(plan, failure)
	if err != nil || len(rows) != 2 || rows[0]["execution"] != "skipped" {
		t.Fatal(rows, err)
	}
}
