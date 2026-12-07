package orchestration

import (
	"testing"

	"husky/internal/contractsample"
)

func TestAPIContractSamples(t *testing.T) {
	contractsample.Check(t, "orchestration", map[string][]string{
		"deploymentLineContracts": {"TargetRuntime"},
	}, []contractsample.Sample{
		{Name: "targetRuntime", TSType: "TargetRuntime", Value: contractsample.Of[TargetRuntime]()},
	})
}
