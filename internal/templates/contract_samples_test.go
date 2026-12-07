package templates

import (
	"testing"

	"husky/internal/contractsample"
)

func TestAPIContractSamples(t *testing.T) {
	values := contractsample.Values{"DeploymentStage.Kind": "deploy"}
	contractsample.Check(t, "templates", map[string][]string{
		"deploymentTemplateContracts": {"BoardTemplateState", "DeploymentTemplateCatalog", "DeploymentTemplateVersion"},
	}, []contractsample.Sample{
		{Name: "templateCatalog", TSType: "DeploymentTemplateCatalog", Value: contractsample.Of[catalog](values)},
		{Name: "templateVersions", TSType: "DeploymentTemplateVersion[]", Value: contractsample.Of[[]Version](values)},
		{Name: "boardTemplate", TSType: "BoardTemplateState", Value: contractsample.Of[boardState](values)},
	})
}
