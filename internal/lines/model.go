// Package lines manages versioned deployment topology and card assignments.
package lines

import (
	"fmt"
	"regexp"
	"strings"

	"husky/internal/domain"
	"husky/internal/store"
)

const (
	tracking = "tracking"
	deploy   = "deploy"
	release  = "release"
)

var stableID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

type Topology struct {
	Lines   []Line   `json:"lines"`
	Targets []Target `json:"targets"`
}

type Line struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Stages []Stage `json:"stages"`
}

type Stage struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Kind             string `json:"kind"`
	TargetID         string `json:"targetId,omitempty"`
	UpstreamTargetID string `json:"upstreamTargetId,omitempty"`
}

type Target struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Environment   string `json:"environment"`
	SuccessBranch string `json:"successBranch,omitempty"`
}

type Destination struct {
	LineID        string `json:"lineId"`
	StageID       string `json:"stageId"`
	ReleaseListID string `json:"releaseListId,omitempty"`
}

func (d Destination) isReleaseBatch() bool { return d.LineID == "default" && d.StageID == "uat" }

func (d Destination) stage() Destination { return Destination{LineID: d.LineID, StageID: d.StageID} }

type Assignment struct {
	ID     string `json:"id"`
	CardID string `json:"cardId"`
	Destination
	Position     int64 `json:"position"`
	legacyListID string
}

type ReleaseBatch struct {
	ID             string `json:"id"`
	ReleaseKey     string `json:"releaseKey"`
	Position       int64  `json:"position"`
	LineID         string `json:"lineId"`
	StageID        string `json:"stageId"`
	ReleaseStageID string `json:"releaseStageId"`
}

type View struct {
	BoardID        string          `json:"boardId"`
	Revision       domain.Revision `json:"revision"`
	ConfigRevision domain.Revision `json:"configRevision"`
	LocalListID    string          `json:"localListId"`
	Topology
	ReleaseBatches []ReleaseBatch `json:"releaseBatches"`
	Assignments    []Assignment   `json:"assignments"`
}

type configRequest struct {
	ExpectedRevision domain.Revision `json:"expectedRevision"`
	Topology
}

type assignmentRequest struct {
	ExpectedRevision domain.Revision        `json:"expectedRevision"`
	Operation        string                 `json:"operation"`
	CardID           string                 `json:"cardId"`
	AssignmentID     string                 `json:"assignmentId,omitempty"`
	Destinations     []requestedDestination `json:"destinations"`
}

type requestedDestination struct {
	Destination
	BeforeAssignmentID string `json:"beforeAssignmentId,omitempty"`
}

func invalid(message string, args ...any) error {
	return fmt.Errorf("%w: %s", store.ErrInvalid, fmt.Sprintf(message, args...))
}

func (t Topology) stages() map[Destination]Stage {
	stages := make(map[Destination]Stage)
	for _, line := range t.Lines {
		for _, stage := range line.Stages {
			stages[Destination{LineID: line.ID, StageID: stage.ID}] = stage
		}
	}
	return stages
}

func (t Topology) environments() map[string]string {
	environments := make(map[string]string, len(t.Targets))
	for _, target := range t.Targets {
		environments[target.ID] = target.Environment
	}
	return environments
}

// ValidateTopology checks a topology independently of any board or its assignments.
func ValidateTopology(t Topology) error { return validateTopology(t) }

func validateTopology(t Topology) error {
	if len(t.Lines) == 0 || t.Targets == nil {
		return invalid("lines must contain at least one line and targets must be an array")
	}
	environments, err := validateTargets(t.Targets)
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	dependencies := make(map[string][]string)
	for _, line := range t.Lines {
		if !stableID.MatchString(line.ID) || seen[line.ID] || !nonblank(line.Name) || len(line.Stages) == 0 {
			return invalid("each line needs a unique valid ID, a name, and at least one stage")
		}
		seen[line.ID] = true
		stageIDs := make(map[string]bool)
		for _, stage := range line.Stages {
			if !stableID.MatchString(stage.ID) || stageIDs[stage.ID] || !nonblank(stage.Name) {
				return invalid("each stage in line %q needs a unique valid ID and a name", line.ID)
			}
			stageIDs[stage.ID] = true
			if err := validateStage(line.ID, stage, environments); err != nil {
				return err
			}
			if stage.UpstreamTargetID != "" {
				dependencies[stage.TargetID] = append(dependencies[stage.TargetID], stage.UpstreamTargetID)
			}
		}
	}
	if hasCycle(dependencies) {
		return invalid("upstream targets must be acyclic")
	}
	return ValidateSuccessBranches(t, "", "")
}

func validateTargets(targets []Target) (map[string]string, error) {
	environments := make(map[string]string, len(targets))
	seen := make(map[string]bool, len(targets))
	for _, target := range targets {
		if !stableID.MatchString(target.ID) || environments[target.ID] != "" || !nonblank(target.Name) ||
			!nonblank(target.Environment) || seen[target.Environment] {
			return nil, invalid("each target needs a unique valid ID, a name, and a unique physical environment")
		}
		environments[target.ID], seen[target.Environment] = target.Environment, true
	}
	return environments, nil
}

func nonblank(value string) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsRune(value, 0)
}

func validateStage(lineID string, s Stage, targets map[string]string) error {
	if lineID == "default" {
		switch s.ID {
		case "dev", "sit", "uat":
			if s.Kind != deploy {
				return invalid("default/%s must be a deploy stage", s.ID)
			}
		case "release":
			if s.Kind != release {
				return invalid("default/release must be a release stage")
			}
		}
	}
	if (s.TargetID != "" && targets[s.TargetID] == "") || (s.UpstreamTargetID != "" && targets[s.UpstreamTargetID] == "") {
		return invalid("stage %s/%s references an unknown target", lineID, s.ID)
	}
	switch s.Kind {
	case tracking:
		if s.TargetID == "" && s.UpstreamTargetID == "" {
			return nil
		}
	case deploy:
		if s.TargetID != "" {
			return nil
		}
	case release:
		if s.UpstreamTargetID == "" {
			return nil
		}
	}
	return invalid("stage %s/%s has an invalid kind or target configuration", lineID, s.ID)
}

func hasCycle(dependencies map[string][]string) bool {
	visiting, visited := make(map[string]bool), make(map[string]bool)
	var visit func(string) bool
	visit = func(target string) bool {
		if visiting[target] {
			return true
		}
		if visited[target] {
			return false
		}
		visiting[target] = true
		for _, upstream := range dependencies[target] {
			if visit(upstream) {
				return true
			}
		}
		delete(visiting, target)
		visited[target] = true
		return false
	}
	for target := range dependencies {
		if visit(target) {
			return true
		}
	}
	return false
}
