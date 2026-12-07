package board

import (
	"testing"

	"husky/internal/contractsample"
	"husky/internal/domain"
	"husky/internal/governance"
	"husky/internal/orchestration"
)

func TestAPIContractSamples(t *testing.T) {
	values := contractsample.Values{
		"cardConflict.Kind":           "card",
		"cardPosition.Role":           "DEV",
		"cardMergeRequestPage.State":  "ready",
		"EnvironmentFailure.Status":   "ci_failed",
		"RollbackHold.RollbackStatus": "succeeded",
	}
	contractsample.Check(t, "board", map[string][]string{
		"cardDetailContracts": {"CardComment", "CardDetail", "CardMergeRequestPage", "CardPage", "CardScope"},
		"contracts":           {"ArchiveSummaryPage", "Board", "BoardRunSummary", "EnvironmentRunFailure", "Run", "RunHistoryPage", "TicketEntry"},
		"governanceContracts": {"Freeze", "FreezeList", "GovernanceEventPage", "GovernancePolicy"},
	}, []contractsample.Sample{
		{Name: "board", TSType: "Board", Value: contractsample.Of[domain.Board](values)},
		{Name: "run", TSType: "Run", Value: contractsample.Of[domain.Run](values)},
		{Name: "runSummary", TSType: "BoardRunSummary", Value: contractsample.Of[runSummaryResponse](values)},
		{Name: "runHistory", TSType: "RunHistoryPage", Value: contractsample.Of[orchestration.RunHistoryPage](values)},
		{Name: "runFailure", TSType: "EnvironmentRunFailure", Value: contractsample.Of[environmentFailureResponse](values)},
		{Name: "ticket", TSType: "TicketEntry[]", Value: contractsample.Of[[]ticketEntry](values)},
		{Name: "archives", TSType: "ArchiveSummaryPage", Value: contractsample.Of[archivePage](values)},
		{Name: "cardDetail", TSType: "CardDetail", Value: contractsample.Of[cardDetail](values)},
		{Name: "cardComments", TSType: "CardScope & CardPage<CardComment>", Value: contractsample.Of[cardCommentPage](values)},
		{Name: "cardMergeRequests", TSType: "CardMergeRequestPage", Value: contractsample.Of[cardMergeRequestPage](values)},
		{Name: "governanceEvents", TSType: "GovernanceEventPage", Value: contractsample.Of[governancePage](values)},
		{Name: "governancePolicy", TSType: "GovernancePolicy", Value: contractsample.Of[governancePolicy](values)},
		{Name: "freeze", TSType: "Freeze", Value: contractsample.Of[governance.Freeze](values)},
		{Name: "freezes", TSType: "FreezeList", Value: contractsample.Of[freezeList](values)},
	})
}
