package release

import (
	"testing"

	"husky/internal/contractsample"
)

func TestAPIContractSamples(t *testing.T) {
	values := contractsample.Values{"Publish.Status": string(Queued), "Rollback.Status": string(RollbackQueued)}
	contractsample.Check(t, "release", map[string][]string{
		"contracts": {"Approval", "Archive", "ConfiguredReleaseCandidates", "LegacyReleaseCandidates", "PublishJob",
			"Rollback", "RollbackPage", "RollbackVersions"},
	}, []contractsample.Sample{
		{Name: "candidates", TSType: "ConfiguredReleaseCandidates", Value: contractsample.Of[candidateView](values)},
		{Name: "legacyCandidates", TSType: "LegacyReleaseCandidates", Value: contractsample.Of[legacyCandidateView](values)},
		{Name: "approval", TSType: "Approval", Value: contractsample.Of[Approval](values)},
		{Name: "publishJob", TSType: "PublishJob", Value: contractsample.Of[Publish](values)},
		{Name: "archive", TSType: "Archive", Value: contractsample.Of[Archive](values)},
		{Name: "rollback", TSType: "Rollback", Value: contractsample.Of[Rollback](values)},
		{Name: "rollbackPage", TSType: "RollbackPage", Value: contractsample.Of[RollbackPage](values)},
		{Name: "rollbackVersions", TSType: "RollbackVersions", Value: contractsample.Of[RollbackVersions](values)},
	})
}
