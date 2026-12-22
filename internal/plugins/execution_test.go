package plugins

import (
	"context"
	"husky/internal/pluginrunner"
	"husky/internal/plugintransport"
	"strings"
	"testing"
)

func TestFlowToWorker(t *testing.T) {
	f := setup(t)
	d := f.flow()
	t.Setenv("HUSKY_PLUGINS_MANUAL", "true")
	t.Setenv("HUSKY_PLUGINS_POOLS", "local")
	t.Setenv("HUSKY_PLUGINS_RUNNERS", `{"sha256:`+strings.Repeat("a", 64)+`":"local"}`)
	node := "sha256:" + strings.Repeat("a", 64)
	f.call("POST", "/api/v1/platform/plugins/runners", object{"name": "test", "fingerprint": node, "poolId": "local", "capacity": 1, "platform": "linux/amd64"}, 201)
	f.call("PUT", f.w+"runner-bindings", object{"poolId": "local", "capacity": 2, "concurrency": 1, "expectedRevision": 0}, 200)
	d["expectedRevision"] = 1
	id := text(f.call("POST", f.b+"flows/default/sit/test", d, 202)["testRunId"])
	backend := Backend{DB: f.db}
	backend.Prepare = backend.prepare
	ctx := context.Background()
	job, err := backend.Claim(ctx, node, plugintransport.ClaimRequest{PoolID: "local", Platform: "linux/amd64", Capacity: 1})
	if err != nil || job == nil || job.AttemptID != id || !job.Plan.DryRun || len(job.Images) != 1 {
		t.Fatalf("claim %v %v", job, err)
	}
	if err := backend.Started(ctx, node, job.Lease); err != nil {
		t.Fatal(err)
	}
	f.call("POST", "/api/v1/platform/plugins/runners/"+node+"/drain", object{"expectedRevision": 1}, 201)
	zero := 0
	report := plugintransport.Report{Result: pluginrunner.Result{Execution: "succeeded", Steps: []pluginrunner.StepResult{{ID: "scan", Execution: "succeeded", ExitCode: &zero}}}}
	for range 2 {
		if err := backend.Complete(ctx, node, job.Lease, report); err != nil {
			t.Fatal(err)
		}
	}
	if f.call("GET", f.b+"runs/"+id, nil, 200)["execution"] != "succeeded" {
		t.Fatal("not completed")
	}
	if len(array(f.call("GET", f.b+"runs", nil, 200)["items"])) != 1 {
		t.Fatal("duplicate run")
	}
	f.call("GET", f.b+"runs/"+id+"/logs", nil, 200)
}
