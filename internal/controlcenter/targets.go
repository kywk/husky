package controlcenter

import (
	"cmp"
	"slices"
	"strings"

	"husky/internal/domain"
)

const legacyProduction = "@legacy-prod"

var roleOrder = []string{"DEV", "SIT", "UAT", "PROD"}

type boardTopology struct {
	Service
	domain.DeploymentTopology
	DEV, SIT, UAT, PROD string
}

type stagePosition struct {
	lineID, stageID string
}

type deploymentTarget struct {
	Target
	Column       Column
	stages       []stagePosition
	lineID       string
	stageID      string
	members      versionMembers
	last         versionMembers
	unattributed bool
}

type targetScope struct {
	boardID  string
	targetID string
}

func (b boardTopology) targetColumns() map[string]Column {
	roles := make(map[string]map[string]bool)
	addRole := func(target, role string) {
		if roles[target] == nil {
			roles[target] = make(map[string]bool)
		}
		roles[target][role] = true
	}
	for _, line := range b.Lines {
		for _, stage := range line.Stages {
			switch {
			case stage.Kind == "release":
				addRole(stage.TargetID, "PROD")
			case line.ID == "default" && stage.Kind == "deploy":
				role := strings.ToUpper(stage.ID)
				if slices.Contains(roleOrder, role) {
					addRole(stage.TargetID, role)
				}
			}
		}
	}
	columns := make(map[string]Column)
	for _, target := range b.Targets {
		if target.Environment != "" {
			for i, environment := range []string{b.DEV, b.SIT, b.UAT, b.PROD} {
				if target.Environment == environment {
					addRole(target.ID, roleOrder[i])
				}
			}
		}
		columns[target.ID] = b.targetColumn(target, roles[target.ID])
	}
	columns[legacyProduction] = roleColumn("PROD")
	return columns
}

func (b boardTopology) targetColumn(target domain.DeploymentTarget, roles map[string]bool) Column {
	if len(roles) == 1 {
		for role := range roles {
			return roleColumn(role)
		}
	}
	if len(roles) == 0 && target.Environment != "" {
		return Column{ID: "env:" + target.Environment, Label: target.Environment, Kind: "environment", Environment: target.Environment}
	}
	label := target.Environment
	if label == "" {
		label = target.Name
	}
	return Column{ID: "target:" + b.BoardID + ":" + target.ID, Label: label, Kind: "target", BoardID: b.BoardID,
		TargetID: target.ID, Environment: target.Environment}
}

func roleColumn(role string) Column {
	return Column{ID: "role:" + role, Label: role, Kind: "role", Role: role}
}

func matrixColumns(targets map[targetScope]*deploymentTarget) []Column {
	local := Column{ID: "local", Label: "LOCAL", Kind: "local"}
	byID := map[string]Column{local.ID: local}
	for _, target := range targets {
		byID[target.Column.ID] = target.Column
	}
	columns := make([]Column, 0, len(byID))
	for _, column := range byID {
		columns = append(columns, column)
	}
	slices.SortFunc(columns, func(a, b Column) int {
		return cmp.Or(cmp.Compare(columnRank(a), columnRank(b)), strings.Compare(a.ID, b.ID))
	})
	return columns
}

func columnRank(column Column) int {
	switch column.Kind {
	case "local":
		return 0
	case "role":
		return 1 + slices.Index(roleOrder, column.Role)
	case "environment":
		return 5
	default:
		return 6
	}
}

func (b boardTopology) targetStages(targetID string) []stagePosition {
	var stages []stagePosition
	for _, line := range b.Lines {
		for _, stage := range line.Stages {
			if stage.TargetID == targetID || (targetID == legacyProduction && line.ID == "default" && stage.Kind == "release" && stage.TargetID == "") {
				stages = append(stages, stagePosition{line.ID, stage.ID})
			}
		}
	}
	return stages
}

func (target deploymentTarget) position() Position {
	position := Position{ColumnID: target.Column.ID, TargetID: target.Target.TargetID, Version: target.Current}
	for _, stage := range target.stages {
		if stage.lineID == target.lineID && stage.stageID == target.stageID {
			position.LineID, position.StageID = stage.lineID, stage.stageID
			return position
		}
	}
	if len(target.stages) == 1 {
		position.LineID, position.StageID = target.stages[0].lineID, target.stages[0].stageID
	}
	return position
}

type targetPair struct{ from, to string }

// Promotions require a shared line and an ordering supported by an explicit
// dependency or by distinct environment roles. Parallel slots keep both positions.
func (b boardTopology) promotions(targets []*deploymentTarget) map[string]map[targetPair]bool {
	byID := make(map[string]*deploymentTarget)
	for _, target := range targets {
		byID[target.Target.TargetID] = target
	}
	promotions := make(map[string]map[targetPair]bool)
	for _, line := range b.Lines {
		dependencies := make(map[string][]string)
		for _, stage := range line.Stages {
			if stage.UpstreamTargetID != "" {
				dependencies[stage.TargetID] = append(dependencies[stage.TargetID], stage.UpstreamTargetID)
			}
		}
		upstream := make(map[string]map[string]bool)
		for _, stage := range line.Stages {
			if stage.TargetID != "" && upstream[stage.TargetID] == nil {
				upstream[stage.TargetID] = upstreamTargets(dependencies, stage.TargetID)
			}
		}
		pairs := make(map[targetPair]bool)
		for i, stage := range line.Stages {
			from := byID[stage.TargetID]
			if from == nil {
				continue
			}
			for _, following := range line.Stages[i+1:] {
				toID := following.TargetID
				if toID == "" && line.ID == "default" && following.Kind == "release" {
					toID = legacyProduction
				}
				to := byID[toID]
				if to == nil || from == to {
					continue
				}
				sequentialRoles := from.Column.Kind == "role" && to.Column.Kind == "role" && columnRank(from.Column) < columnRank(to.Column)
				if upstream[stage.TargetID][toID] || upstream[toID][stage.TargetID] || sequentialRoles {
					pairs[targetPair{from.Target.TargetID, toID}] = true
				}
			}
		}
		promotions[line.ID] = pairs
	}
	return promotions
}

func upstreamTargets(dependencies map[string][]string, start string) map[string]bool {
	visited := map[string]bool{start: true}
	queue := []string{start}
	for len(queue) != 0 {
		target := queue[0]
		queue = queue[1:]
		for _, adjacent := range dependencies[target] {
			if !visited[adjacent] {
				visited[adjacent] = true
				queue = append(queue, adjacent)
			}
		}
	}
	return visited
}
