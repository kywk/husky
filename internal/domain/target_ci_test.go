package domain

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"husky/internal/message"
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
	err := topology.ValidateTargetCI("staging/canary")
	var problem message.Error
	if !errors.As(err, &problem) || problem.ReasonCode != "target_ci_trigger_mismatch" || problem.ReasonParams["target"] != `"sit"` ||
		err.Error() != `部署目標 "sit" 的 CI 觸發時機與發版用途不符` {
		t.Fatalf("legacy production mapping: %v, %+v", err, problem)
	}
	broken := DeploymentTopology{Targets: []DeploymentTarget{{ID: "sit", CI: &TargetCI{TriggerMode: TriggerManual, ArtifactPaths: []string{"dist"}}}}}
	if err := broken.ValidateTargetCI(""); !errors.As(err, &problem) || problem.ReasonCode != "target_ci_paths_need_job" ||
		err.Error() != `部署目標 "sit"：設定產物收集路徑時須填寫部署 Job` {
		t.Fatalf("incomplete CI settings: %v, %+v", err, problem)
	}
	topology.Lines = []DeploymentLine{{Stages: []DeploymentStage{{Kind: "release", TargetID: "sit"}}}}
	if err := topology.ValidateTargetCI(""); err == nil {
		t.Fatal("release stage allowed manual CI")
	}
}
