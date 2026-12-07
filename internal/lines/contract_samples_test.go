package lines

import (
	"testing"

	"husky/internal/contractsample"
)

func TestAPIContractSamples(t *testing.T) {
	values := contractsample.Values{"Stage.Kind": "deploy", "DeploymentStage.Kind": "deploy"}
	contractsample.Check(t, "lines", map[string][]string{
		"deploymentLineContracts": {"DeploymentLines"},
	}, []contractsample.Sample{
		{Name: "deploymentLines", TSType: "DeploymentLines", Value: contractsample.Of[View](values)},
	})
}
