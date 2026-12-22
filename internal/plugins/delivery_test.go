package plugins

import (
	"context"
	"husky/internal/pluginrunner"
	"husky/internal/pluginsource"
	"husky/internal/plugintransport"
	"strings"
	"testing"
)

func TestDeliveryGrant(t *testing.T) {
	f := setup(t)
	flow := f.flow()
	step := obj(array(obj(array(flow["groups"])[0])["steps"])[0])
	ver := text(step["versionId"])
	node := "sha256:" + strings.Repeat("a", 64)
	const url = "https://notify.example.com/approved"
	t.Setenv("HUSKY_PLUGINS_POOLS", "local")
	t.Setenv("HUSKY_PLUGINS_RUNNERS", `{"`+node+`":"local"}`)
	t.Setenv("HUSKY_PLUGINS_AUTOMATIC", "true")
	t.Setenv("HUSKY_PLUGINS_DESTINATIONS", url)
	t.Setenv("HUSKY_PLUGINS_OUTBOUND_REFS", "env:PL_TEST")
	t.Setenv("PL_TEST", uid())
	f.call("POST", "/api/v1/platform/plugins/runners", object{"name": "test", "fingerprint": node, "poolId": "local", "capacity": 1, "platform": "linux/amd64"}, 201)
	f.call("PUT", f.w+"runner-bindings", object{"poolId": "local", "capacity": 2, "concurrency": 1, "expectedRevision": 0}, 200)
	grant := f.call("POST", f.w+"credentials", object{"alias": "mail", "versionIds": []string{ver}, "actions": []string{"notify"}, "destinations": []string{url}, "secretRef": "env:PL_TEST", "expectedRevision": 0}, 201)
	ctx := context.Background()
	b := Backend{DB: f.db, Prepare: func(context.Context, *plugintransport.Job, pluginsource.Event) error { return nil }}
	if err := b.observe(ctx, pluginsource.Event{BoardID: strings.Split(f.b, "/")[4], LineID: "default", StageID: "sit", At: f.eventTime(), Kind: "deployment.succeeded", Key: "deploy"}); err != nil {
		t.Fatal(err)
	}
	job, err := b.Claim(ctx, node, plugintransport.ClaimRequest{PoolID: "local", Platform: "linux/amd64", Capacity: 1})
	if err != nil || job == nil {
		t.Fatal("claim", err)
	}
	if err = b.Started(ctx, node, job.Lease); err != nil {
		t.Fatal(err)
	}
	d := pluginrunner.Delivery{WorkspaceID: job.Plan.WorkspaceID, FamilyID: job.Plan.FamilyID, AttemptID: job.AttemptID, StepID: "scan", VersionID: ver, Connection: pluginrunner.Connection{Alias: "mail", Action: "notify"}}
	check := func(want bool) {
		t.Helper()
		ep, err := b.endpoint(ctx, node, job.Lease, d)
		if (err == nil && ep.URL == url && ep.Bearer != "") != want {
			t.Fatalf("authorization want %v, error %v", want, err)
		}
	}
	check(true)
	d.Action = "other"
	check(false)
	d.Action = "notify"
	f.call("POST", f.w+"credentials/"+text(grant["id"])+"/revoke", object{"expectedRevision": 1}, 201)
	check(false)
}
