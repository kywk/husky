package server

import (
	"testing"

	"husky/internal/contractsample"
	"husky/internal/domain"
	"husky/internal/store"
)

func TestAPIContractSamples(t *testing.T) {
	values := contractsample.Values{"workspaceGitLabResponse.Authentication": "token"}
	contractsample.Check(t, "server", map[string][]string{
		"api":       {"NamedSession"},
		"contracts": {"BoardConfiguration", "BoardSummary", "BoardSyncStatus", "GitLabProjectPage", "Workspace", "WorkspaceGitLab"},
	}, []contractsample.Sample{
		{Name: "workspaces", TSType: "Workspace[]", Value: contractsample.Of[[]workspaceResponse]()},
		{Name: "boards", TSType: "BoardSummary[]", Value: contractsample.Of[[]store.Board]()},
		{Name: "boardSettings", TSType: "BoardConfiguration", Value: contractsample.Of[boardSettingsResponse]()},
		{Name: "workspaceGitLab", TSType: "WorkspaceGitLab", Value: contractsample.Of[workspaceGitLabResponse](values)},
		{Name: "gitLabProjects", TSType: "GitLabProjectPage", Value: contractsample.Of[gitLabProjectPage]()},
		{Name: "boardSync", TSType: "BoardSyncStatus", Value: contractsample.Of[store.GitLabSyncStatus]()},
		{Name: "session", TSType: "NamedSession", Value: contractsample.Of[domain.Session]()},
	})
}
