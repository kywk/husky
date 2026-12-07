package release

import (
	"testing"

	"husky/internal/contractsample"
)

func TestAPIContractSamples(t *testing.T) {
	values := contractsample.Values{"Publish.Status": string(Queued)}
	contractsample.Check(t, "release", map[string][]string{
		"contracts": {"Approval", "Archive", "ConfiguredReleaseCandidates", "LegacyReleaseCandidates", "PublishJob"},
	}, []contractsample.Sample{
		{Name: "candidates", TSType: "ConfiguredReleaseCandidates", Value: contractsample.Of[candidateView](values)},
		{Name: "legacyCandidates", TSType: "LegacyReleaseCandidates", Value: contractsample.Of[legacyCandidateView](values)},
		{Name: "approval", TSType: "Approval", Value: contractsample.Of[Approval](values)},
		{Name: "publishJob", TSType: "PublishJob", Value: contractsample.Of[Publish](values)},
		{Name: "archive", TSType: "Archive", Value: contractsample.Of[Archive](values)},
	})
}
