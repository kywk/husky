package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"husky/internal/message"
)

type TriggerMode string

const (
	TriggerAfterMerge   TriggerMode = "after_merge"
	TriggerManual       TriggerMode = "manual"
	TriggerApprovalOnly TriggerMode = "approval_only"
)

type TargetCI struct {
	TriggerMode   TriggerMode `json:"triggerMode"`
	DeploymentJob *string     `json:"deploymentJob"`
	ArtifactPaths []string    `json:"artifactPaths"`
}

// UnmarshalJSON distinguishes an omitted ci (inherit by target ID) from a
// complete replacement. In a replacement only deploymentJob may be null.
func (t *DeploymentTarget) UnmarshalJSON(data []byte) error {
	type target DeploymentTarget
	value := struct {
		target
		CI json.RawMessage `json:"ci"`
	}{}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	*t = DeploymentTarget(value.target)
	if value.CI == nil {
		return nil
	}
	var ci TargetCI
	if err := json.Unmarshal(value.CI, &ci); err != nil {
		return err
	}
	t.CI = &ci
	return nil
}

func (ci *TargetCI) UnmarshalJSON(data []byte) error {
	var value struct {
		TriggerMode   TriggerMode     `json:"triggerMode"`
		DeploymentJob json.RawMessage `json:"deploymentJob"`
		ArtifactPaths []string        `json:"artifactPaths"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	if value.DeploymentJob == nil || value.ArtifactPaths == nil {
		return message.CIFieldsRequired.Err()
	}
	var job *string
	if err := json.Unmarshal(value.DeploymentJob, &job); err != nil {
		return err
	}
	paths := make([]string, 0, len(value.ArtifactPaths))
	seen := make(map[string]bool, len(value.ArtifactPaths))
	for _, path := range value.ArtifactPaths {
		if !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	*ci = TargetCI{TriggerMode: value.TriggerMode, DeploymentJob: job, ArtifactPaths: paths}
	return ci.validateFields()
}

func (ci TargetCI) validateFields() error {
	switch ci.TriggerMode {
	case TriggerAfterMerge, TriggerManual, TriggerApprovalOnly:
	default:
		return message.CITriggerInvalid.Err()
	}
	if ci.DeploymentJob != nil {
		job := *ci.DeploymentJob
		if job == "" || strings.TrimSpace(job) != job || strings.ContainsFunc(job, unicode.IsControl) {
			return message.CIJobInvalid.Err()
		}
	} else if len(ci.ArtifactPaths) > 0 {
		return message.CIPathsNeedJob.Err()
	}
	if ci.ArtifactPaths == nil {
		return message.CIPathsNotList.Err()
	}
	for _, path := range ci.ArtifactPaths {
		if path == "." || !fs.ValidPath(path) || strings.TrimSpace(path) != path ||
			strings.ContainsAny(path, `\:*?[]`) || strings.ContainsFunc(path, unicode.IsControl) {
			return message.CIPathInvalid.With("path", strconv.Quote(path)).Err()
		}
	}
	return nil
}

func (t DeploymentTopology) FormalTargets(productionEnvironment string) map[string]bool {
	formal := make(map[string]bool)
	for _, line := range t.Lines {
		for _, stage := range line.Stages {
			if stage.Kind == "release" && stage.TargetID != "" {
				formal[stage.TargetID] = true
			}
		}
	}
	for _, target := range t.Targets {
		if target.Environment == productionEnvironment {
			formal[target.ID] = true
		}
	}
	return formal
}

func (t DeploymentTopology) ValidateTargetCI(productionEnvironment string) error {
	formal := t.FormalTargets(productionEnvironment)
	for _, target := range t.Targets {
		if target.CI == nil {
			continue
		}
		if err := target.CI.validateFields(); err != nil {
			var problem message.Error
			if errors.As(err, &problem) {
				return message.InTarget(strconv.Quote(target.ID), problem.Message).Err()
			}
			return err
		}
		if (target.CI.TriggerMode == TriggerApprovalOnly) != formal[target.ID] {
			return message.CITriggerMismatch.With("target", strconv.Quote(target.ID)).Err()
		}
	}
	return nil
}

type TargetConfig struct {
	TargetID              string   `json:"targetId"`
	Environment           string   `json:"environment"`
	SuccessRef            string   `json:"successRef,omitempty"`
	ConfigurationRevision Revision `json:"configurationRevision,omitempty"`
	CI                    TargetCI `json:"ci"`
}

func (ci TargetCI) JobName() string {
	if ci.DeploymentJob == nil {
		return ""
	}
	return *ci.DeploymentJob
}

func (a TargetCI) Matches(b TargetCI) bool {
	return a.TriggerMode == b.TriggerMode && a.JobName() == b.JobName() && slices.Equal(a.ArtifactPaths, b.ArtifactPaths)
}

// Compatible compares the effective target across topology revisions.
func (a *TargetConfig) Compatible(b *TargetConfig) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.TargetID == b.TargetID && a.Environment == b.Environment && a.SuccessRef == b.SuccessRef && a.CI.Matches(b.CI)
}

func (a *TargetConfig) Equal(b *TargetConfig) bool {
	return a.Compatible(b) && (a == nil || a.ConfigurationRevision == b.ConfigurationRevision)
}
