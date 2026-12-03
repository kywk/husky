package domain

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestCC07TargetCIDistinguishesOmissionFromCompleteSetting(t *testing.T) {
	var target DeploymentTarget
	if err := json.Unmarshal([]byte(`{"id":"sit","name":"SIT","environment":"staging/canary"}`), &target); err != nil || target.CI != nil {
		t.Fatalf("old target = %+v, error = %v", target, err)
	}
	for _, raw := range []string{
		`null`,
		`{}`,
		`{"triggerMode":"manual","artifactPaths":[]}`,
		`{"triggerMode":"manual","deploymentJob":null,"artifactPaths":null}`,
		`{"triggerMode":"manual","deploymentJob":null,"artifactPaths":["dist/release.json"]}`,
		`{"triggerMode":"manual","deploymentJob":"deploy","artifactPaths":["/dist/release.json"]}`,
		`{"triggerMode":"manual","deploymentJob":"deploy","artifactPaths":["dist/../release.json"]}`,
		`{"triggerMode":"manual","deploymentJob":"deploy","artifactPaths":["dist/*.json"]}`,
		`{"triggerMode":"unknown","deploymentJob":null,"artifactPaths":[]}`,
	} {
		if err := json.Unmarshal([]byte(`{"id":"sit","ci":`+raw+`}`), &target); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	const body = `{"id":"sit","name":"SIT","environment":"staging/canary","ci":{
		"triggerMode":"manual","deploymentJob":"deploy: staging","artifactPaths":["dist/release.json","dist/release.json","bin/app"]}}`
	if err := json.Unmarshal([]byte(body), &target); err != nil {
		t.Fatal(err)
	}
	if target.CI.JobName() != "deploy: staging" || !slices.Equal(target.CI.ArtifactPaths, []string{"dist/release.json", "bin/app"}) {
		t.Fatalf("CI settings changed the job or kept duplicate paths: %+v", target.CI)
	}
	topology := DeploymentTopology{Targets: []DeploymentTarget{target}}
	if err := topology.ValidateTargetCI(""); err != nil {
		t.Fatal(err)
	}
	if err := topology.ValidateTargetCI("staging/canary"); err == nil {
		t.Fatal("legacy production mapping allowed manual CI")
	}
	topology.Lines = []DeploymentLine{{Stages: []DeploymentStage{{Kind: "release", TargetID: "sit"}}}}
	if err := topology.ValidateTargetCI(""); err == nil {
		t.Fatal("release stage allowed manual CI")
	}
}
