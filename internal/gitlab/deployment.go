package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
)

const evidencePath = "husky-deployment.json"

var _ provider.TargetObserver = (*CI)(nil)

type deployment struct {
	ID          int64
	Ref         string
	SHA         string
	Status      string
	Environment struct {
		ID   int64
		Name string
	}
	Deployable struct {
		ID         int64
		Name       string
		Status     string
		StartedAt  time.Time `json:"started_at"`
		FinishedAt time.Time `json:"finished_at"`
		Pipeline   struct {
			ID  int64
			SHA string
		}
	}
}

func (d deployment) skippedJobID() int64 {
	if d.Status == "skipped" && d.Deployable.Status == "skipped" && d.Deployable.StartedAt.IsZero() && d.Deployable.ID > 0 {
		return d.Deployable.ID
	}
	return 0
}

type deploymentArtifact struct {
	OperationID    string          `json:"operation_id"`
	RunID          string          `json:"run_id"`
	CandidateSHA   string          `json:"candidate_sha"`
	Environment    string          `json:"environment"`
	ArtifactID     string          `json:"artifact_id"`
	ArtifactSHA256 string          `json:"artifact_sha256"`
	Routing        json.RawMessage `json:"routing"`
}

func (p project) checkDeployment(ctx context.Context, op operation, attempt *domain.DeploymentAttempt) error {
	result, err := p.deploymentForPipeline(ctx, op)
	if err != nil {
		return err
	}
	if result == nil {
		switch op.pipeline.Status {
		case "created", "pending", "preparing", "running", "scheduled", "waiting_for_resource", "manual":
			attempt.Status = domain.DeploymentPending
			return nil
		}
		return p.checkUnstartedPipeline(ctx, op.pipeline, op.deploymentJob(), 0, attempt)
	}
	if !result.matches(op) {
		return errors.New("GitLab deployment does not match the pipeline candidate, target and deployment job")
	}
	attempt.DeploymentID = strconv.FormatInt(result.ID, 10)
	if !result.Deployable.FinishedAt.IsZero() {
		attempt.FinishedAt = &result.Deployable.FinishedAt
	}
	switch result.Status {
	case "created", "blocked":
		attempt.Status = domain.DeploymentPending
	case "running":
		attempt.Status = domain.DeploymentDeploying
	case "failed", "canceled":
		attempt.Status, attempt.Reason = domain.DeploymentFailed, "GitLab deployment ended unsuccessfully"
	case "skipped":
		jobID := result.skippedJobID()
		if jobID == 0 {
			return errors.New("GitLab skipped deployment has no matching unstarted job")
		}
		return p.checkUnstartedPipeline(ctx, op.pipeline, op.deploymentJob(), jobID, attempt)
	case "success":
		if op.pipeline.Status != "success" {
			return errors.New("GitLab deployment job reported success while pipeline success is unconfirmed")
		}
		evidence, err := p.readEvidence(ctx, op, *result)
		if err != nil {
			return err
		}
		attempt.Status, attempt.Evidence = domain.DeploymentSucceeded, evidence
	default:
		return errors.New("GitLab deployment returned an unconfirmed status")
	}
	return nil
}

func (p project) checkUnstartedPipeline(ctx context.Context, pipeline pipeline, name string, skippedJobID int64, attempt *domain.DeploymentAttempt) error {
	ended, err := p.pipelineEndedBeforeDeployment(ctx, pipeline, name, skippedJobID)
	if err != nil {
		return err
	}
	if !ended {
		return errors.New("GitLab did not confirm a deployment from the pipeline")
	}
	attempt.Status, attempt.Reason = domain.DeploymentCIFailed, "GitLab pipeline ended before deployment"
	return nil
}

func (p project) deploymentForPipeline(ctx context.Context, op operation) (*deployment, error) {
	if op.pipeline.CreatedAt.IsZero() {
		return nil, errors.New("GitLab pipeline is missing its creation time")
	}
	query := url.Values{
		"environment": {op.environment}, "order_by": {"updated_at"}, "sort": {"desc"},
		"updated_after": {op.pipeline.CreatedAt.Add(-time.Second).Format(time.RFC3339Nano)},
	}
	var found *deployment
	for number := 1; number != 0; {
		items, next, err := getPage[deployment](ctx, p, "/deployments", query, number)
		if err != nil {
			return nil, fmt.Errorf("list GitLab deployments: %w", err)
		}
		for _, item := range items {
			if item.Deployable.Pipeline.ID != op.pipeline.ID {
				continue
			}
			if found != nil && found.ID != item.ID {
				return nil, errors.New("multiple GitLab deployments match the same pipeline and target")
			}
			found = &item
		}
		number = next
	}
	return found, nil
}

func (op operation) deploymentJob() string {
	if op.request.TargetConfig == nil {
		return ""
	}
	return op.request.TargetConfig.CI.JobName()
}

func (item deployment) matches(op operation) bool {
	job := op.deploymentJob()
	return item.ID > 0 && item.Environment.Name == op.environment && fullBranch(item.Ref) == op.request.CandidateRef &&
		strings.EqualFold(item.SHA, op.request.CandidateSHA) && item.Deployable.Pipeline.ID == op.pipeline.ID &&
		(job == "" || (item.Deployable.ID > 0 && item.Deployable.Name == job &&
			(item.Deployable.Pipeline.SHA == "" || strings.EqualFold(item.Deployable.Pipeline.SHA, op.request.CandidateSHA))))
}

func (p project) pipelineEndedBeforeDeployment(ctx context.Context, pipeline pipeline, name string, skippedJobID int64) (bool, error) {
	switch pipeline.Status {
	case "failed", "canceled", "skipped", "success":
	default:
		return false, nil
	}
	path := "/pipelines/" + strconv.FormatInt(pipeline.ID, 10) + "/jobs"
	type job struct {
		Name      string
		ID        int64
		Stage     string
		Status    string
		StartedAt json.RawMessage `json:"started_at"`
	}
	succeeded := pipeline.Status == "success"
	requireSkippedJob := succeeded || skippedJobID != 0
	foundSkippedJob := false
	for number := 1; number != 0; {
		items, next, err := getPage[job](ctx, p, path, url.Values{"include_retried": {"true"}}, number)
		if err != nil {
			return false, fmt.Errorf("list GitLab pipeline jobs: %w", err)
		}
		for _, item := range items {
			if (name == "" && item.Stage != "deploy") || (name != "" && item.Name != name) {
				continue
			}
			// Confirm a skip only with explicit start information for every matching job.
			if len(item.StartedAt) == 0 && !requireSkippedJob {
				continue
			}
			if string(item.StartedAt) != "null" {
				return false, nil
			}
			// A successful pipeline can still have jobs that are runnable.
			if succeeded && item.Status != "skipped" && item.Status != "canceled" {
				return false, nil
			}
			if item.Status == "skipped" && item.ID > 0 && (skippedJobID == 0 || item.ID == skippedJobID) {
				foundSkippedJob = true
			}
		}
		number = next
	}
	return !requireSkippedJob || foundSkippedJob, nil
}

func (p project) readEvidence(ctx context.Context, op operation, item deployment) (*domain.DeploymentEvidence, error) {
	if !item.matches(op) || item.Status != "success" ||
		item.Deployable.ID <= 0 || item.Deployable.Status != "success" || item.Deployable.FinishedAt.IsZero() {
		return nil, errors.New("GitLab deployment record has no matching successful job")
	}
	var artifact deploymentArtifact
	path := "/jobs/" + strconv.FormatInt(item.Deployable.ID, 10) + "/artifacts/" + evidencePath
	if _, err := p.request(ctx, http.MethodGet, path, nil, nil, &artifact); err != nil {
		return nil, fmt.Errorf("read GitLab deployment artifact: %w", err)
	}
	if artifact.OperationID != op.request.OperationID || artifact.RunID != op.request.RunID ||
		!strings.EqualFold(artifact.CandidateSHA, op.request.CandidateSHA) || artifact.Environment != op.environment ||
		!validArtifactID(artifact.ArtifactID) || artifact.ArtifactID != "sha256:"+artifact.ArtifactSHA256 ||
		(op.request.ArtifactID != "" && artifact.ArtifactID != op.request.ArtifactID) {
		return nil, errors.New("GitLab deployment artifact does not match the expected operation, candidate, target or digest")
	}
	return &domain.DeploymentEvidence{
		Environment: op.request.Environment, SHA: strings.ToLower(item.SHA), ArtifactID: artifact.ArtifactID,
		Routing:  artifact.routingObservation(op.pipeline.CreatedAt, item.Deployable.FinishedAt),
		Pipeline: op.pipeline.link(), DeploymentID: strconv.FormatInt(item.ID, 10), DeployedAt: item.Deployable.FinishedAt,
	}, nil
}

func (c *CI) ObserveEnvironment(ctx context.Context, repo domain.RepositoryID, environment domain.Environment) (*domain.DeploymentEvidence, error) {
	p, err := c.client.project(ctx, repo)
	if err != nil {
		return nil, err
	}
	switch environment {
	case domain.EnvDEV, domain.EnvSIT, domain.EnvUAT, domain.EnvPROD:
	default:
		return nil, errors.New("unsupported Husky deployment environment")
	}
	evidence, err := p.observeTarget(ctx, p.configuredEnvironment(environment))
	if err == nil && evidence != nil {
		evidence.Environment = environment
	}
	return evidence, err
}

func (c *CI) ObserveTarget(ctx context.Context, repo domain.RepositoryID, target string) (*domain.DeploymentEvidence, error) {
	if strings.TrimSpace(target) == "" {
		return nil, errors.New("GitLab deployment target is required")
	}
	p, err := c.client.project(ctx, repo)
	if err != nil {
		return nil, err
	}
	return p.observeTarget(ctx, target)
}

func (p project) observeTarget(ctx context.Context, target string) (*domain.DeploymentEvidence, error) {
	type targetState struct {
		ID    int64
		Name  string
		State string
	}
	states, next, err := getPage[targetState](ctx, p, "/environments", url.Values{"name": {target}}, 1)
	if err != nil {
		return nil, fmt.Errorf("observe GitLab environment: %w", err)
	}
	if next != 0 || len(states) > 1 || (len(states) == 1 && (states[0].Name != target || states[0].State != "available")) {
		return nil, errors.New("GitLab deployment target state cannot be confirmed")
	}

	var environmentID int64
	if len(states) == 1 {
		environmentID = states[0].ID
	}
	item, err := p.latestDeployment(ctx, target, environmentID)
	if err != nil || item == nil {
		return nil, err
	}
	if item.Status != "success" {
		return nil, errors.New("latest GitLab deployment has no confirmed running version")
	}
	pipeline, err := p.deploymentPipeline(ctx, *item)
	if err != nil {
		return nil, err
	}
	op, err := p.operationForPipeline(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	if op.environment != target || !op.matchesCandidate() {
		return nil, errors.New("GitLab pipeline does not match the environment candidate")
	}
	return p.readEvidence(ctx, op, *item)
}

func (p project) latestDeployment(ctx context.Context, target string, environmentID int64) (*deployment, error) {
	query := url.Values{"environment": {target}, "order_by": {"id"}, "sort": {"desc"}}
	for number := 1; number != 0; {
		items, next, err := getPage[deployment](ctx, p, "/deployments", query, number)
		if err != nil {
			return nil, fmt.Errorf("observe latest GitLab deployment: %w", err)
		}
		for _, item := range items {
			if environmentID <= 0 || item.ID <= 0 || item.Environment.ID != environmentID || item.Environment.Name != target {
				return nil, errors.New("GitLab did not confirm the target's latest deployment")
			}
			jobID := item.skippedJobID()
			if jobID == 0 {
				return &item, nil
			}
			pipeline, err := p.deploymentPipeline(ctx, item)
			if err != nil {
				return nil, err
			}
			jobName := ""
			if pipeline.Source == "api" && strings.HasPrefix(pipeline.Name, pipelineNameStart) {
				op, err := p.operationForPipeline(ctx, pipeline)
				if err != nil {
					return nil, err
				}
				if !item.matches(op) {
					return nil, errors.New("GitLab skipped deployment does not match the environment candidate")
				}
				jobName = op.deploymentJob()
			}
			ended, err := p.pipelineEndedBeforeDeployment(ctx, pipeline, jobName, jobID)
			if err != nil {
				return nil, err
			}
			if !ended {
				return &item, nil
			}
		}
		number = next
	}
	return nil, nil
}

func (p project) deploymentPipeline(ctx context.Context, item deployment) (pipeline, error) {
	var result pipeline
	id := item.Deployable.Pipeline.ID
	if id <= 0 || item.Ref == "" || item.SHA == "" {
		return result, errors.New("GitLab deployment has no matching pipeline")
	}
	if _, err := p.request(ctx, http.MethodGet, "/pipelines/"+strconv.FormatInt(id, 10), nil, nil, &result); err != nil {
		return result, err
	}
	if result.ID != id || !result.belongsTo(p.id) || fullBranch(result.Ref) != fullBranch(item.Ref) || !strings.EqualFold(result.SHA, item.SHA) {
		return result, errors.New("GitLab pipeline does not match the latest deployment")
	}
	return result, nil
}
