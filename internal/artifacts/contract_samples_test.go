package artifacts

import (
	"testing"

	"husky/internal/contractsample"
)

func TestAPIContractSamples(t *testing.T) {
	contractsample.Check(t, "artifacts", map[string][]string{
		"artifactContracts": {"RunArtifactPage"},
	}, []contractsample.Sample{
		{Name: "runArtifacts", TSType: "RunArtifactPage", Value: contractsample.Of[artifactPage](contractsample.Values{"Artifact.State": "available"})},
	})
}
