package gitlab

import (
	"context"
	"encoding/hex"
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

const (
	opVariable            = "HUSKY_OPERATION_ID"
	runVariable           = "HUSKY_RUN_ID"
	shaVariable           = "HUSKY_CANDIDATE_SHA"
	environmentVar        = "HUSKY_ENVIRONMENT"
	logicalVariable       = "HUSKY_LOGICAL_ENVIRONMENT"
	artifactVariable      = "HUSKY_ARTIFACT_ID"
	targetConfigVariable  = "HUSKY_TARGET_CONFIG"
	deploymentJobVariable = "HUSKY_DEPLOYMENT_JOB"
	intentVariable        = "HUSKY_DEPLOY_INTENT"
	pipelineNameStart     = "husky:"
)

var ErrDispatchUncertain = errors.New("GitLab pipeline dispatch is unconfirmed; look up the saved operation")

// DispatchGuard uses the workflow's persisted deployment attempt. ClaimDispatch
// checks the immutable request and atomically grants at most one caller permission
// to POST. The claim survives any transport failure and worker restart.
type DispatchGuard interface {
	ClaimDispatch(ctx context.Context, repo domain.RepositoryID, request provider.DeploymentRequest) (bool, error)
	ClaimedDispatch(ctx context.Context, repo domain.RepositoryID, operationID string) (provider.DispatchClaim, bool, error)
	RecordDispatchRejection(ctx context.Context, repo domain.RepositoryID, operationID string, rejection provider.DispatchRejection) (bool, error)
}

type CI struct {
	client *Client
	guard  DispatchGuard
}

func NewCI(client *Client, guard DispatchGuard) *CI {
	return &CI{client: client, guard: guard}
}

var _ provider.CI = (*CI)(nil)

type pipeline struct {
	ID        int64
	ProjectID int64 `json:"project_id"`
	Name      string
	Source    string
	Ref       string
	SHA       string
	Status    string
	WebURL    string    `json:"web_url"`
	CreatedAt time.Time `json:"created_at"`
}

func (p pipeline) link() domain.Pipeline {
	return domain.Pipeline{ID: strconv.FormatInt(p.ID, 10), URL: p.WebURL}
}

func (p pipeline) belongsTo(projectID string) bool {
	link, err := url.Parse(p.WebURL)
	return p.ID > 0 && strconv.FormatInt(p.ProjectID, 10) == projectID && err == nil &&
		(link.Scheme == "https" || link.Scheme == "http") && link.Hostname() != "" && link.User == nil
}

type variable struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type operation struct {
	pipeline    pipeline
	request     provider.DeploymentRequest
	environment string
}

func (c *CI) StartDeployment(ctx context.Context, repo domain.RepositoryID, request provider.DeploymentRequest) (domain.Pipeline, error) {
	if c.guard == nil {
		return domain.Pipeline{}, errors.New("GitLab deployment dispatch guard is unavailable")
	}
	if !validDeploymentRequest(request) {
		return domain.Pipeline{}, errors.New("invalid GitLab deployment request")
	}
	claim, claimed, err := c.guard.ClaimedDispatch(ctx, repo, request.OperationID)
	if err != nil {
		return domain.Pipeline{}, err
	}
	if claimed && !sameRequest(claim.Request, request) {
		return domain.Pipeline{}, errors.New("claimed GitLab deployment does not match the request")
	}
	if claim.Rejection.Valid() {
		return domain.Pipeline{}, claim.Rejection
	}
	p, err := c.client.project(ctx, repo)
	if err != nil {
		return domain.Pipeline{}, err
	}
	environment := request.TargetEnvironment
	if environment == "" {
		environment, err = p.environmentName(request.Environment)
		if err != nil {
			return domain.Pipeline{}, err
		}
	}
	existing, err := p.findOperation(ctx, request.OperationID)
	if err != nil {
		return domain.Pipeline{}, err
	}
	if existing != nil {
		if !claimed || !sameRequest(existing.request, request) ||
			existing.environment != environment || !existing.matchesCandidate() {
			return domain.Pipeline{}, errors.New("existing GitLab pipeline conflicts with the deployment request")
		}
		return existing.pipeline.link(), nil
	}
	if claimed {
		return domain.Pipeline{}, ErrDispatchUncertain
	}
	sha, found, err := p.lookupRef(ctx, request.CandidateRef)
	if err != nil {
		return domain.Pipeline{}, err
	}
	if !found || !strings.EqualFold(sha, request.CandidateSHA) {
		return domain.Pipeline{}, errors.New("GitLab candidate branch does not point to the expected SHA")
	}
	variables := []variable{
		{opVariable, request.OperationID}, {runVariable, request.RunID},
		{shaVariable, strings.ToLower(request.CandidateSHA)}, {environmentVar, environment},
	}
	if request.TargetEnvironment != "" {
		variables = append(variables, variable{logicalVariable, string(request.Environment)})
	}
	if request.ArtifactID != "" {
		variables = append(variables, variable{artifactVariable, request.ArtifactID})
	}
	if request.Intent != "" {
		variables = append(variables, variable{intentVariable, request.Intent})
	}
	if config := request.TargetConfig; config != nil {
		encoded, err := json.Marshal(config)
		if err != nil {
			return domain.Pipeline{}, err
		}
		variables = append(variables, variable{targetConfigVariable, string(encoded)})
		if job := config.CI.JobName(); job != "" {
			variables = append(variables, variable{deploymentJobVariable, job})
		}
	}
	claimed, err = c.guard.ClaimDispatch(ctx, repo, request)
	if err != nil {
		return domain.Pipeline{}, err
	}
	if !claimed {
		return domain.Pipeline{}, ErrDispatchUncertain
	}
	// GitLab checks a qualified ref directly instead of resolving it through branch and tag names.
	input := struct {
		Ref       string     `json:"ref"`
		Variables []variable `json:"variables"`
	}{request.CandidateRef, variables}
	var started pipeline
	if _, err := p.request(ctx, http.MethodPost, "/pipeline", nil, input, &started); err != nil {
		if rejection := pipelineRejection(err); rejection.Valid() {
			// A crash or a failed write leaves the claim unresolved for lookup.
			saved, saveErr := c.guard.RecordDispatchRejection(ctx, repo, request.OperationID, rejection)
			if saveErr != nil {
				return domain.Pipeline{}, fmt.Errorf("%w: save GitLab pipeline rejection: %w", ErrDispatchUncertain, saveErr)
			}
			if saved {
				return domain.Pipeline{}, rejection
			}
		}
		return domain.Pipeline{}, fmt.Errorf("%w: %w", ErrDispatchUncertain, err)
	}
	created := operation{pipeline: started, request: request}
	if !started.belongsTo(p.id) || !created.matchesCandidate() {
		return domain.Pipeline{}, fmt.Errorf("%w: unexpected pipeline identity or candidate", ErrDispatchUncertain)
	}
	return started.link(), nil
}

func pipelineRejection(err error) provider.DispatchRejection {
	var failure *apiError
	if !errors.As(err, &failure) || failure.status != http.StatusBadRequest {
		return ""
	}
	// These exact POST /pipeline validation errors come from GitLab's creation chain
	// before persistence. Other responses cannot prove that the POST had no effect.
	var messages map[string][]string
	if json.Unmarshal(failure.message, &messages) != nil || len(messages) != 1 || len(messages["base"]) != 1 {
		return ""
	}
	switch messages["base"][0] {
	case "Pipeline filtered out by workflow rules.",
		"The pipeline did not run. Review the workflow:rules configuration for the pipeline.":
		return provider.DispatchRejectedByWorkflow
	case "The resulting pipeline would have been empty. Review the rules configuration for the relevant jobs.":
		return provider.DispatchRejectedByJobRules
	default:
		return ""
	}
}

func (c *CI) LookupDeployment(ctx context.Context, repo domain.RepositoryID, operationID string) (domain.DeploymentAttempt, bool, error) {
	if c.guard == nil || !validOperationID(operationID) {
		return domain.DeploymentAttempt{}, false, errors.New("invalid GitLab operation lookup")
	}
	claim, claimed, err := c.guard.ClaimedDispatch(ctx, repo, operationID)
	if err != nil {
		return domain.DeploymentAttempt{}, false, err
	}
	if claim.Rejection.Valid() {
		return domain.DeploymentAttempt{}, false, claim.Rejection
	}
	attempt := domain.DeploymentAttempt{OperationID: operationID, Status: domain.DeploymentUnknown}
	p, err := c.client.project(ctx, repo)
	if err != nil {
		return domain.DeploymentAttempt{}, false, err
	}
	ops, err := p.findOperation(ctx, operationID)
	if err != nil {
		if !claimed && !errors.Is(err, errConflictingPipelines) {
			return domain.DeploymentAttempt{}, false, err
		}
		attempt.Reason = err.Error()
		return attempt, true, nil
	}
	if ops == nil {
		if claimed {
			attempt.Reason = ErrDispatchUncertain.Error()
			return attempt, true, nil
		}
		return domain.DeploymentAttempt{}, false, nil
	}
	link := ops.pipeline.link()
	attempt.Pipeline, attempt.StartedAt = &link, ops.pipeline.CreatedAt
	if !claimed || !ops.matchesCandidate() || !sameRequest(ops.request, claim.Request) {
		attempt.Reason = "GitLab pipeline does not match the deployment request"
		return attempt, true, nil
	}
	if err := p.checkDeployment(ctx, *ops, &attempt); err != nil {
		attempt.Status, attempt.Reason = domain.DeploymentUnknown, err.Error()
	}
	return attempt, true, nil
}

var errConflictingPipelines = errors.New("multiple GitLab pipelines claim the same operation ID")

func (p project) findOperation(ctx context.Context, id string) (*operation, error) {
	name := pipelineNameStart + id
	query := url.Values{"name": {name}, "source": {"api"}}
	var found *operation
	for number := 1; number != 0; {
		items, next, err := getPage[pipeline](ctx, p, "/pipelines", query, number)
		if err != nil {
			return nil, fmt.Errorf("list GitLab operation pipelines: %w", err)
		}
		for _, item := range items {
			if !item.belongsTo(p.id) || item.Name != name || item.Source != "api" {
				return nil, errors.New("GitLab returned an unexpected operation pipeline")
			}
			if found != nil && found.pipeline.ID != item.ID {
				return nil, errConflictingPipelines
			}
			ops, err := p.operationForPipeline(ctx, item)
			if err != nil {
				return nil, err
			}
			if ops.request.OperationID != id {
				return nil, errors.New("GitLab operation variable disagrees with pipeline name")
			}
			found = &ops
		}
		number = next
	}
	return found, nil
}

func (p project) operationForPipeline(ctx context.Context, item pipeline) (operation, error) {
	var list []variable
	endpoint := "/pipelines/" + strconv.FormatInt(item.ID, 10) + "/variables"
	if _, err := p.request(ctx, http.MethodGet, endpoint, nil, nil, &list); err != nil {
		return operation{}, fmt.Errorf("read GitLab operation variables: %w", err)
	}
	values := make(map[string]string, 8)
	for _, entry := range list {
		switch entry.Key {
		case opVariable, runVariable, shaVariable, environmentVar, logicalVariable, artifactVariable,
			targetConfigVariable, deploymentJobVariable, intentVariable:
			if _, duplicate := values[entry.Key]; duplicate {
				return operation{}, errors.New("duplicate GitLab operation variable")
			}
			values[entry.Key] = entry.Value
		}
	}
	logical, explicit := values[logicalVariable]
	environment := domain.Environment(logical)
	var target string
	if explicit {
		target = values[environmentVar]
		if strings.TrimSpace(logical) == "" || strings.TrimSpace(target) == "" {
			return operation{}, errors.New("GitLab pipeline target or logical environment is missing")
		}
	} else {
		var err error
		environment, err = p.environmentFor(values[environmentVar])
		if err != nil {
			return operation{}, err
		}
	}
	request := provider.DeploymentRequest{
		OperationID: values[opVariable], RunID: values[runVariable], CandidateSHA: values[shaVariable],
		CandidateRef: fullBranch(item.Ref), Environment: environment, TargetEnvironment: target, ArtifactID: values[artifactVariable],
		Intent: values[intentVariable],
	}
	if encoded, exists := values[targetConfigVariable]; exists {
		config := new(domain.TargetConfig)
		if err := json.Unmarshal([]byte(encoded), config); err != nil || config.CI.JobName() != values[deploymentJobVariable] {
			return operation{}, errors.New("GitLab pipeline target configuration is inconsistent")
		}
		request.TargetConfig = config
	} else if _, exists := values[deploymentJobVariable]; exists {
		return operation{}, errors.New("GitLab pipeline target configuration is missing")
	}
	if !validDeploymentRequest(request) || item.Name != pipelineNameStart+request.OperationID || item.Source != "api" {
		return operation{}, errors.New("GitLab pipeline operation variables are incomplete or inconsistent")
	}
	return operation{pipeline: item, request: request, environment: values[environmentVar]}, nil
}

func fullBranch(ref string) string {
	if strings.HasPrefix(ref, branchPrefix) {
		return ref
	}
	return branchPrefix + ref
}

func (op operation) matchesCandidate() bool {
	return fullBranch(op.pipeline.Ref) == op.request.CandidateRef && strings.EqualFold(op.pipeline.SHA, op.request.CandidateSHA)
}

func sameRequest(a, b provider.DeploymentRequest) bool {
	if !a.TargetConfig.Equal(b.TargetConfig) {
		return false
	}
	a.TargetConfig, b.TargetConfig = nil, nil
	a.CandidateSHA, b.CandidateSHA = strings.ToLower(a.CandidateSHA), strings.ToLower(b.CandidateSHA)
	return a == b
}

func validOperationID(value string) bool {
	return value != "" && len(value) <= 200 && strings.IndexFunc(value, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("._:-", r))
	}) == -1
}

func validDeploymentRequest(request provider.DeploymentRequest) bool {
	branch, ok := strings.CutPrefix(request.CandidateRef, branchPrefix)
	if config := request.TargetConfig; config != nil &&
		(config.TargetID == "" || config.CI.TriggerMode == "" || request.TargetEnvironment == "" || config.Environment != request.TargetEnvironment) {
		return false
	}
	return ok && (request.Intent == "" || request.Intent == provider.IntentRollback) && validRefName(branch) && validOperationID(request.OperationID) && validOperationID(request.RunID) &&
		validSHA(request.CandidateSHA) && (request.ArtifactID == "" || validArtifactID(request.ArtifactID)) &&
		(request.TargetEnvironment == "" || (strings.TrimSpace(request.TargetEnvironment) != "" &&
			strings.TrimSpace(string(request.Environment)) != ""))
}

func validArtifactID(id string) bool {
	digest, ok := strings.CutPrefix(id, "sha256:")
	if !ok || len(digest) != 64 || digest != strings.ToLower(digest) {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

var environments = []domain.Environment{domain.EnvDEV, domain.EnvSIT, domain.EnvUAT, domain.EnvPROD}

func (p project) environmentName(environment domain.Environment) (string, error) {
	for _, supported := range environments {
		if supported != environment {
			continue
		}
		target := p.configuredEnvironment(environment)
		for _, other := range environments {
			if other != environment && p.configuredEnvironment(other) == target {
				return "", errors.New("GitLab environment is mapped to more than one target")
			}
		}
		return target, nil
	}
	return "", errors.New("unsupported Husky deployment environment")
}

func (p project) configuredEnvironment(environment domain.Environment) string {
	if target := p.connection.Environments[environment]; target != "" {
		return target
	}
	return string(environment)
}

func (p project) environmentFor(target string) (domain.Environment, error) {
	for _, environment := range environments {
		if p.configuredEnvironment(environment) == target {
			return environment, nil
		}
	}
	return "", errors.New("GitLab deployment target is not mapped to a Husky environment")
}
