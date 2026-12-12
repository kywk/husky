package controlcenter

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"husky/internal/domain"
	"husky/internal/orchestration"
)

type versionMembers struct {
	branches []branchIdentity
	complete bool
}

type candidateContents struct {
	runID, sha string
	snapshot   json.RawMessage
	verified   bool
	steps      []domain.MergeStep
	activeKeys map[string]string
}

func readMembers(ctx context.Context, db orchestration.Queryer, targets map[targetScope]*deploymentTarget) error {
	unique := make(map[string]bool)
	var operations []string
	for _, target := range targets {
		for _, version := range []*Version{target.Current, target.LastSuccessful} {
			if version != nil && !unique[version.OperationID] {
				unique[version.OperationID] = true
				operations = append(operations, version.OperationID)
			}
		}
	}
	slices.Sort(operations)
	rows, err := db.Query(ctx, lineageSQL, operations)
	if err != nil {
		return err
	}
	defer rows.Close()
	lineages := make(map[string][]candidateContents)
	for rows.Next() {
		var operation string
		var candidate candidateContents
		if err := rows.Scan(&operation, &candidate.runID, &candidate.sha, &candidate.snapshot,
			&candidate.verified, &candidate.steps, &candidate.activeKeys); err != nil {
			return err
		}
		lineages[operation] = append(lineages[operation], candidate)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	members := make(map[string]versionMembers, len(lineages))
	for operation, lineage := range lineages {
		members[operation] = collectMembers(lineage)
	}
	for _, target := range targets {
		if target.Current != nil {
			target.members = members[target.Current.OperationID]
		}
		if target.LastSuccessful != nil {
			target.last = members[target.LastSuccessful.OperationID]
		}
	}
	return nil
}

type mergeInput struct{ cardID, sha string }

func collectMembers(lineage []candidateContents) versionMembers {
	var members versionMembers
	var groups [][]branchIdentity
	complete := true
	for i, candidate := range lineage {
		var snapshot struct {
			BaseSHA  string                   `json:"baseSha"`
			Cards    json.RawMessage          `json:"cards"`
			Upstream *domain.UpstreamSnapshot `json:"upstream"`
		}
		if !candidate.verified || json.Unmarshal(candidate.snapshot, &snapshot) != nil || snapshot.BaseSHA == "" {
			break
		}
		var cards []domain.CardSnapshot
		cardsValid := json.Unmarshal(snapshot.Cards, &cards) == nil
		cardSteps := make(map[mergeInput]int)
		upstreamCount := 0
		upstreamMerged := false
		stepCount := 0
		for _, step := range candidate.steps {
			switch step.Kind {
			case domain.StepCard:
				stepCount++
				if step.Status == domain.StepMerged {
					cardSteps[mergeInput{step.CardID, step.InputSHA}]++
				}
			case domain.StepUpstream:
				upstreamCount++
				upstreamMerged = step.Status == domain.StepMerged && snapshot.Upstream != nil && step.InputSHA == snapshot.Upstream.SHA
			}
		}
		complete = complete && cardsValid && stepCount == len(cards)
		var direct []branchIdentity
		for _, card := range cards {
			key := mergeInput{card.CardID, card.SHA}
			if card.CardID == "" || card.SHA == "" || !strings.HasPrefix(card.BranchRef, "refs/heads/") || cardSteps[key] != 1 {
				complete = false
				continue
			}
			delete(cardSteps, key)
			// 活動卡的單號可以回溯重算，部署證據仍取自原始快照與合併步驟。
			if current, ok := candidate.activeKeys[card.CardID]; ok {
				card.TicketKey = current
			}
			if card.TicketKey != "" {
				direct = append(direct, branchIdentity{card.CardID, card.TicketKey, card.BranchRef})
			}
		}
		groups = append(groups, direct)
		if snapshot.Upstream == nil {
			members.complete = complete && upstreamCount == 0 && i == len(lineage)-1
			break
		}
		if upstreamCount != 1 || !upstreamMerged || i+1 == len(lineage) || lineage[i+1].runID != snapshot.Upstream.RunID ||
			lineage[i+1].sha != snapshot.Upstream.SHA {
			break
		}
	}
	seen := make(map[branchIdentity]bool)
	for _, group := range slices.Backward(groups) {
		for _, branch := range group {
			if !seen[branch] {
				seen[branch] = true
				members.branches = append(members.branches, branch)
			}
		}
	}
	return members
}
