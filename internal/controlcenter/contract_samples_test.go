package controlcenter

import (
	"testing"

	"husky/internal/contractsample"
)

func TestAPIContractSamples(t *testing.T) {
	values := contractsample.Values{
		"Column.Kind": "target", "Column.Role": "DEV", "Cell.Coverage": "complete",
		"Target.State": "confirmed", "Failure.Status": "ci_failed", "Warning.Kind": "merge_conflict",
		"BranchProgress.State": "confirmed", "RelatedService.State": relatedDeployed,
	}
	contractsample.Check(t, "controlcenter", map[string][]string{
		"controlCenterContracts": {"CellTicketPage", "Overview", "TicketIndexPage", "RelatedServices"},
	}, []contractsample.Sample{
		{Name: "overview", TSType: "Overview", Value: contractsample.Of[Overview](values)},
		{Name: "cellTickets", TSType: "CellTicketPage", Value: contractsample.Of[CellPage](values)},
		{Name: "ticketIndex", TSType: "TicketIndexPage", Value: contractsample.Of[TicketPage](values)},
		{Name: "relatedServices", TSType: "RelatedServices", Value: contractsample.Of[RelatedServices](values)},
	})
}
