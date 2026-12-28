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

type candidateSnapshot struct {
	BaseSHA  string                   `json:"baseSha"`
	Cards    json.RawMessage          `json:"cards"`
	Upstream *domain.UpstreamSnapshot `json:"upstream"`
}

// 由候選沿上游往回收集分支。任一層無法核對時停止，並標記成員不完整。
func collectMembers(lineage []candidateContents) versionMembers {
	var members versionMembers
	var groups [][]branchIdentity
	complete := true
	for i, candidate := range lineage {
		var snapshot candidateSnapshot
		if !candidate.verified || json.Unmarshal(candidate.snapshot, &snapshot) != nil || snapshot.BaseSHA == "" {
			break
		}
		direct, proven := candidate.directMembers(snapshot.Cards)
		groups = append(groups, direct)
		complete = complete && proven
		upstreamSteps, upstreamMerged := candidate.upstreamSteps(snapshot.Upstream)
		if snapshot.Upstream == nil {
			members.complete = complete && upstreamSteps == 0 && i == len(lineage)-1
			break
		}
		if upstreamSteps != 1 || !upstreamMerged || i+1 == len(lineage) || lineage[i+1].runID != snapshot.Upstream.RunID ||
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

// 每張卡須恰有一個輸入相符的已合入步驟，才算證實在候選內。
func (c candidateContents) directMembers(raw json.RawMessage) (members []branchIdentity, proven bool) {
	var cards []domain.CardSnapshot
	proven = json.Unmarshal(raw, &cards) == nil
	merged := make(map[mergeInput]int)
	steps := 0
	for _, step := range c.steps {
		if step.Kind != domain.StepCard {
			continue
		}
		steps++
		if step.Status == domain.StepMerged {
			merged[mergeInput{step.CardID, step.InputSHA}]++
		}
	}
	proven = proven && steps == len(cards)
	for _, card := range cards {
		key := mergeInput{card.CardID, card.SHA}
		if card.CardID == "" || card.SHA == "" || !strings.HasPrefix(card.BranchRef, "refs/heads/") || merged[key] != 1 {
			proven = false
			continue
		}
		delete(merged, key)
		// 活動卡的單號可以回溯重算，部署證據仍取自原始快照與合併步驟。
		if current, ok := c.activeKeys[card.CardID]; ok {
			card.TicketKey = current
		}
		if card.TicketKey != "" {
			members = append(members, branchIdentity{card.CardID, card.TicketKey, card.BranchRef})
		}
	}
	return members, proven
}

// merged 表示最後一個上游步驟已合入，且輸入與快照記錄的上游相符。
func (c candidateContents) upstreamSteps(upstream *domain.UpstreamSnapshot) (count int, merged bool) {
	for _, step := range c.steps {
		if step.Kind == domain.StepUpstream {
			count++
			merged = step.Status == domain.StepMerged && upstream != nil && step.InputSHA == upstream.SHA
		}
	}
	return count, merged
}
