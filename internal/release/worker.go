package release

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"time"

	"husky/internal/domain"
	"husky/internal/message"
	"husky/internal/metrics"
	"husky/internal/orchestration"
	"husky/internal/provider"
)

const (
	defaultWorkers     = 4
	defaultStepTimeout = 3 * time.Minute
	leaseMargin        = time.Minute
	pollDelay          = 5 * time.Second
)

// WorkerOptions 控制發版工作的併發與時限，零值欄位採用預設。
type WorkerOptions struct {
	// Workers 是同時推進發版工作的迴圈數。
	Workers int
	// StepTimeout 是單一步驟的時限；認領租約固定再多一分鐘。
	StepTimeout time.Duration
}

// WorkerOptionsFromEnvironment 讀取 HUSKY_RELEASE_WORKERS 與 HUSKY_RELEASE_STEP_TIMEOUT。
func WorkerOptionsFromEnvironment() (WorkerOptions, error) {
	var options WorkerOptions
	if raw := os.Getenv("HUSKY_RELEASE_WORKERS"); raw != "" {
		count, err := strconv.Atoi(raw)
		if err != nil || count < 1 {
			return WorkerOptions{}, fmt.Errorf("HUSKY_RELEASE_WORKERS must be a positive integer, got %q", raw)
		}
		options.Workers = count
	}
	if raw := os.Getenv("HUSKY_RELEASE_STEP_TIMEOUT"); raw != "" {
		timeout, err := time.ParseDuration(raw)
		if err != nil || timeout <= 0 {
			return WorkerOptions{}, fmt.Errorf("HUSKY_RELEASE_STEP_TIMEOUT must be a positive duration such as 3m, got %q", raw)
		}
		options.StepTimeout = timeout
	}
	return options, nil
}

func (o WorkerOptions) withDefaults() WorkerOptions {
	if o.Workers <= 0 {
		o.Workers = defaultWorkers
	}
	if o.StepTimeout <= 0 {
		o.StepTimeout = defaultStepTimeout
	}
	return o
}

type Git interface {
	ancestry
	CompareAndSwapRef(context.Context, domain.RepositoryID, provider.RefUpdate) error
}

type RefLookup interface {
	LookupRef(context.Context, domain.RepositoryID, string) (string, bool, error)
}

type target struct {
	repo                  domain.RepositoryID
	productionEnvironment string
}

type Worker struct {
	state   *Store
	refs    RefLookup
	git     Git
	ci      provider.CI
	options WorkerOptions
}

// Run 啟動多個認領迴圈，ctx 取消且所有進行中的步驟返回後才結束。
func (w *Worker) Run(ctx context.Context) error {
	var loops sync.WaitGroup
	for range w.options.Workers {
		loops.Go(func() { w.loop(ctx) })
	}
	loops.Wait()
	return nil
}

func (w *Worker) loop(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	beat := metrics.Loop(ctx, w.options.StepTimeout+leaseMargin)
	for ctx.Err() == nil {
		err := w.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("advance release work", "error", err)
		}
		beat(err)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce 認領並推進至多一個發版步驟，可由多個迴圈或行程同時呼叫。
func (w *Worker) RunOnce(ctx context.Context) error {
	// 退版屬事故復原，優先認領。
	rollback, err := w.state.claimRollback(ctx, w.options.StepTimeout+leaseMargin)
	if err != nil {
		return err
	}
	if rollback != nil {
		workCtx, cancel := context.WithTimeout(ctx, w.options.StepTimeout)
		defer cancel()
		if err := w.advanceRollback(workCtx, *rollback); err != nil && !errors.Is(err, errLeaseLost) {
			return fmt.Errorf("rollback %s: %w", rollback.id, err)
		}
		return nil
	}
	j, err := w.state.claim(ctx, w.options.StepTimeout+leaseMargin)
	if j == nil || err != nil {
		return err
	}
	workCtx, cancel := context.WithTimeout(ctx, w.options.StepTimeout)
	defer cancel()
	err = w.advance(workCtx, *j)
	if errors.Is(err, errLeaseLost) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("publish %s: %w", j.ID, err)
	}
	return nil
}

func (w *Worker) advance(ctx context.Context, j job) error {
	target, err := w.state.target(ctx, j.BoardID)
	if err != nil {
		return err
	}
	switch j.phase {
	case phaseQueued, phaseApplyingMain:
		return w.updateMain(ctx, target.repo, j)
	case phaseMainApplied:
		if j.candidate.ProductionEnvironment == "" {
			return w.state.finishArchive(ctx, j, nil)
		}
		if !j.productionTargetPinned() && target.productionEnvironment != j.candidate.ProductionEnvironment {
			return w.pause(ctx, j, "production_settings_changed", message.ProductionSettingsChanged)
		}
		return w.prepareProduction(ctx, target.repo, j)
	case phaseDeploying:
		return w.deployProduction(ctx, target, j)
	case phaseArchiving:
		if err := w.removePin(ctx, target.repo, j); err != nil {
			return w.wait(ctx, j, "production_ref_cleanup", message.ProductionRefCleanup)
		}
		return w.state.finishArchive(ctx, j, j.deployments[len(j.deployments)-1].Evidence)
	case phaseAbandoned:
		return w.cleanAbandoned(ctx, target, j)
	default:
		return fmt.Errorf("unexpected publish phase %q", j.phase)
	}
}

func (w *Worker) updateMain(ctx context.Context, repo domain.RepositoryID, j job) error {
	mainSHA, found, err := w.refs.LookupRef(ctx, repo, j.candidate.BaseRef)
	if err != nil {
		return w.wait(ctx, j, "main_lookup_pending", message.MainCheckPending)
	}
	if !found {
		return w.state.revalidate(ctx, j, errMainChanged)
	}
	action, err := decideMain(ctx, w.git, repo, j, mainSHA)
	if err != nil {
		return w.wait(ctx, j, "main_lookup_pending", message.MainHistoryPending)
	}
	switch action {
	case mainAlreadyApplied:
		return w.state.markMainApplied(ctx, j)
	case revalidateMain:
		return w.state.revalidate(ctx, j, errMainChanged)
	}
	if err := w.state.prepareMain(ctx, j); err != nil {
		var issue *problem
		if errors.As(err, &issue) {
			return w.state.revalidate(ctx, j, issue)
		}
		return err
	}
	fresh := j.phase == phaseQueued
	j.phase = phaseApplyingMain
	err = w.git.CompareAndSwapRef(ctx, repo, provider.RefUpdate{
		Ref: j.candidate.BaseRef, ExpectedSHA: j.candidate.Snapshot.BaseSHA,
		NewSHA: j.candidate.Approval.SHA, RequireFastForward: true,
	})
	switch {
	case err == nil:
		return w.state.markMainApplied(ctx, j)
	case fresh && errors.Is(err, provider.ErrRefChanged):
		return w.state.revalidate(ctx, j, errMainChanged)
	default:
		return w.wait(ctx, j, "main_update_pending", message.MainUpdatePending)
	}
}

func (w *Worker) prepareProduction(ctx context.Context, repo domain.RepositoryID, j job) error {
	ref := j.pinRef()
	sha, found, err := w.refs.LookupRef(ctx, repo, ref)
	if err != nil {
		return w.wait(ctx, j, "production_ref_pending", message.ProductionRefCheckPending)
	}
	if found && sha != j.MainSHA {
		return w.pause(ctx, j, "production_ref_changed", message.ProductionRefChanged)
	}
	if !found {
		err := w.git.CompareAndSwapRef(ctx, repo, provider.RefUpdate{Ref: ref, NewSHA: j.MainSHA})
		if err != nil {
			return w.wait(ctx, j, "production_ref_pending", message.ProductionRefCreatePending)
		}
	}
	operationID := fmt.Sprintf("publish-%s-%d", j.ID, len(j.deployments)+1)
	err = w.state.registerDeployment(ctx, j, j.deploymentRequest(operationID))
	if errors.Is(err, orchestration.ErrTargetBusy) {
		return w.wait(ctx, j, "production_target_busy", message.ProductionTargetBusy)
	}
	return err
}

func (j job) deploymentRequest(operationID string) provider.DeploymentRequest {
	request := provider.DeploymentRequest{
		OperationID: operationID, RunID: j.RunID, CandidateRef: j.pinRef(),
		CandidateSHA: j.MainSHA, Environment: j.productionEvidenceEnvironment(), ArtifactID: j.ArtifactID,
	}
	if j.productionTargetPinned() {
		request.TargetEnvironment = j.candidate.ProductionEnvironment
	}
	if targets := j.candidate.Approval.Targets; targets != nil && targets.Production != nil {
		request.TargetConfig = targets.Production
	}
	return request
}

func (j job) productionTargetPinned() bool {
	return j.candidate.Approval.Targets != nil && j.candidate.Approval.Targets.Production != nil ||
		j.productionTargetIsConfiguredBatch()
}

func (j job) productionTargetIsConfiguredBatch() bool {
	return j.candidate.Approval.Batch != nil && j.candidate.Approval.Batch.ProductionTargetID != ""
}

func (j job) productionEvidenceEnvironment() domain.Environment {
	if j.productionTargetIsConfiguredBatch() {
		return domain.Environment(j.candidate.ProductionEnvironment)
	}
	return domain.EnvPROD
}

func (w *Worker) deployProduction(ctx context.Context, target target, j job) error {
	last := &j.deployments[len(j.deployments)-1]
	attempt, found, err := w.ci.LookupDeployment(ctx, target.repo, last.OperationID)
	if err != nil {
		return w.productionDispatchOutcome(ctx, j, err, message.ProductionResultPending)
	}
	if !found {
		if last.Pipeline != nil || last.DeploymentID != "" {
			return w.productionDispatchOutcome(ctx, j, nil, message.ProductionStartedPending)
		}
		if !j.productionTargetPinned() && target.productionEnvironment != j.candidate.ProductionEnvironment {
			return w.pause(ctx, j, "production_settings_changed", message.ProductionSettingsChanged)
		}
		pipeline, err := w.ci.StartDeployment(ctx, target.repo, j.deploymentRequest(last.OperationID))
		if err != nil || pipeline.ID == "" {
			return w.productionDispatchOutcome(ctx, j, err, message.ProductionPipelinePending)
		}
		last.Status, last.Pipeline = domain.DeploymentDeploying, &pipeline
		last.Message = message.Message{}
		return w.wait(ctx, j, "", message.Message{})
	}
	if attempt.OperationID != last.OperationID ||
		(last.Pipeline != nil && attempt.Pipeline != nil && last.Pipeline.ID != attempt.Pipeline.ID) ||
		(last.DeploymentID != "" && attempt.DeploymentID != "" && last.DeploymentID != attempt.DeploymentID) {
		return w.productionDispatchOutcome(ctx, j, nil, message.ProductionOperationMismatch)
	}
	if attempt.Pipeline == nil {
		attempt.Pipeline = last.Pipeline
	}
	if attempt.DeploymentID == "" {
		attempt.DeploymentID = last.DeploymentID
	}
	if attempt.StartedAt.IsZero() {
		attempt.StartedAt = last.StartedAt
	}
	*last = attempt
	switch attempt.Status {
	case domain.DeploymentSucceeded:
		if !matchesEvidence(attempt.Evidence, j.productionEvidenceEnvironment(), j.MainSHA, j.ArtifactID) ||
			(attempt.Pipeline != nil && attempt.Pipeline.ID != attempt.Evidence.Pipeline.ID) ||
			(attempt.DeploymentID != "" && attempt.DeploymentID != attempt.Evidence.DeploymentID) {
			last.Status, last.Evidence = domain.DeploymentFailed, nil
			return w.failDeployment(ctx, j, attempt.OperationID, "production_evidence_mismatch", message.ProductionEvidenceMismatch)
		}
		last.Pipeline, last.DeploymentID = &attempt.Evidence.Pipeline, attempt.Evidence.DeploymentID
		j.phase, j.Code, j.Message = phaseArchiving, "", message.Message{}
		now := time.Now()
		j.nextAttempt = &now
		return w.state.saveProgress(ctx, j, attempt.OperationID)
	case domain.DeploymentCIFailed, domain.DeploymentFailed:
		return w.failDeployment(ctx, j, attempt.OperationID, "production_failed", message.ProductionFailed)
	case domain.DeploymentPending, domain.DeploymentDeploying:
		return w.wait(ctx, j, "", message.Message{})
	default:
		if last.Pipeline != nil {
			return w.productionDispatchOutcome(ctx, j, nil, message.ProductionEvidencePending)
		}
		return w.productionDispatchOutcome(ctx, j, nil, message.ProductionDispatchPending)
	}
}

func (w *Worker) productionDispatchOutcome(ctx context.Context, j job, dispatchErr error, pending message.Message) error {
	last := &j.deployments[len(j.deployments)-1]
	var rejection provider.DispatchRejection
	if errors.As(dispatchErr, &rejection) && rejection.Valid() && last.Pipeline == nil && last.DeploymentID == "" {
		finished := time.Now()
		last.Status, last.FinishedAt, last.Message = domain.DeploymentCIFailed, &finished, rejection.Message()
		return w.failDeployment(ctx, j, last.OperationID, "production_dispatch_rejected",
			rejected(rejection, message.ProductionWorkflowFiltered, message.ProductionJobsFiltered))
	}
	last.Status, last.Message = domain.DeploymentUnknown, pending
	return w.wait(ctx, j, "production_lookup_pending", pending)
}

// rejected 依 CI 未建立 pipeline 的原因選擇處理說明。
func rejected(rejection provider.DispatchRejection, byWorkflow, byJobs message.Message) message.Message {
	if rejection == provider.DispatchRejectedByWorkflow {
		return byWorkflow
	}
	return byJobs
}

func (w *Worker) failDeployment(ctx context.Context, j job, operationID, code string, reason message.Message) error {
	j.phase, j.nextAttempt, j.Code, j.Message = phaseMainApplied, nil, code, reason
	return w.state.saveProgress(ctx, j, operationID)
}

func (w *Worker) removePin(ctx context.Context, repo domain.RepositoryID, j job) error {
	ref := j.pinRef()
	sha, found, err := w.refs.LookupRef(ctx, repo, ref)
	if err != nil || !found || sha != j.MainSHA {
		return err
	}
	err = w.git.CompareAndSwapRef(ctx, repo, provider.RefUpdate{Ref: ref, ExpectedSHA: sha})
	if errors.Is(err, provider.ErrRefChanged) {
		return nil
	}
	return err
}

func (w *Worker) wait(ctx context.Context, j job, code string, reason message.Message) error {
	next := time.Now().Add(pollDelay)
	j.nextAttempt, j.Code, j.Message = &next, code, reason
	return w.state.saveProgress(ctx, j, "")
}

func (w *Worker) pause(ctx context.Context, j job, code string, reason message.Message) error {
	j.nextAttempt, j.Code, j.Message = nil, code, reason
	return w.state.saveProgress(ctx, j, "")
}
