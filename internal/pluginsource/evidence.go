package pluginsource

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"husky/internal/domain"
)

var (
	ErrAmbiguous = errors.New("ambiguous_stage")
	ErrEvidence  = errors.New("source evidence unavailable or inconsistent")
	positive     = regexp.MustCompile("^[1-9][0-9]*$")
	digest       = regexp.MustCompile("^[a-f0-9]{40}([a-f0-9]{24})?$")
)

func validSHA(s string) bool { return digest.MatchString(s) && strings.Trim(s, "0") != "" }

type record struct {
	Event
	connection, instance, project, ref, candidate, environment, logical, artifact string
	status, deployment                                                            string
	finished                                                                      *time.Time
	proof                                                                         *domain.DeploymentEvidence
	topology                                                                      domain.DeploymentTopology
	config                                                                        domain.TargetConfig
	publication                                                                   bool
	batchLine, batchStage, formal                                                 string
	origin                                                                        string
	owners                                                                        int
	sharedCandidate                                                               bool
}

// Keep the window before filtering for manual runs. A conflicting owner must
// not disappear just because the caller asked for one particular operation.
const projection = `
WITH dispatch AS (
SELECT b.id::text board, coalesce(r.line_id,case when (l.kind,r.environment) in (('dev','DEV'),('sit','SIT'),('release','UAT')) then 'default' end,'') line_id,
 coalesce(r.stage_id,case when l.kind='release' then 'uat' else l.kind end,'') stage_id,
 d.run_id::text run, d.operation_id, d.candidate_sha, d.candidate_ref,
 coalesce(r.candidate_run_id,r.id)::text candidate,
 repo.connection_id::text connection, repo.instance_id::text instance, repo.project_id,
 d.environment, d.target_environment, d.artifact_id, d.publication,
 coalesce(d.target_config,'{}') config, coalesce(c.topology,'{}') topology,
 coalesce(j.batch->>'lineId',''), coalesce(j.batch->>'stageId',''), coalesce(j.batch->>'releaseStageId',''),
 coalesce(nullif(a.pipeline_id,''),j.attempt->'pipeline'->>'id','') pipeline,
 coalesce(a.status,j.attempt->>'status','') status,
 coalesce(a.finished_at,(j.attempt->>'finishedAt')::timestamptz) finished,
 coalesce(a.deployment_id,j.attempt->>'deploymentId','') deployment,
 coalesce(a.evidence,j.attempt->'evidence') proof
FROM orchestration_dispatches d
JOIN orchestration_runs r ON (r.board_id,r.id)=(d.board_id,d.run_id)
JOIN boards b ON b.id=d.board_id
JOIN repositories repo ON (repo.workspace_id,repo.id)=(b.workspace_id,b.repository_id)
JOIN provider_instances i ON i.id=repo.instance_id AND i.provider='gitlab'
LEFT JOIN board_lists l ON (l.board_id,l.id)=(r.board_id,r.list_id)
LEFT JOIN deployment_line_configs c ON c.board_id=b.id AND c.revision::text=d.target_config->>'configurationRevision'
LEFT JOIN orchestration_deployments a USING(operation_id)
LEFT JOIN LATERAL (
 SELECT entry attempt, job.candidate->'approval'->'batch' batch
 FROM release_publish_jobs job CROSS JOIN LATERAL jsonb_array_elements(job.deployments) entry
 WHERE d.publication AND job.board_id=d.board_id AND job.list_id=r.list_id
 AND job.run_id=d.run_id::text AND entry->>'operationId'=d.operation_id
) j ON true
WHERE ($1::text='' OR b.id::text=$1) AND d.intent='' AND d.dispatch_started_at IS NOT NULL
 AND d.rejection_code IS NULL AND r.candidate_sha=d.candidate_sha
 AND (d.publication OR (d.target_config=r.target_config AND (r.target_id IS NULL OR r.target_id=d.target_config->>'targetId')))
), checked AS (
 SELECT *, count(*) OVER ci owners,
   count(*) FILTER (WHERE candidate=run AND NOT publication) OVER ci=1
   AND min(candidate) OVER ci=max(candidate) OVER ci
   AND min(candidate_sha) OVER ci=max(candidate_sha) OVER ci
   AND min(line_id) OVER ci=max(line_id) OVER ci
   AND min(stage_id) OVER ci=max(stage_id) OVER ci
   AND count(*) OVER (PARTITION BY operation_id)=1 AS shared_candidate
 FROM dispatch WHERE pipeline<>''
 WINDOW ci AS (PARTITION BY instance,project_id,pipeline)
)
SELECT * FROM checked WHERE ($2::text='' OR operation_id=$2) AND ($3::timestamptz IS NULL OR finished IS NULL OR finished >= $3) ORDER BY board,operation_id`

func (r Reader) records(ctx context.Context, board, op string, since *time.Time) ([]record, error) {
	rows, err := r.DB.Pool().Query(ctx, projection, board, op, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []record
	for rows.Next() {
		var x record
		err = rows.Scan(&x.BoardID, &x.LineID, &x.StageID, &x.SourceRunID, &x.AttemptID, &x.SHA, &x.ref, &x.candidate,
			&x.connection, &x.instance, &x.project, &x.logical, &x.environment, &x.artifact, &x.publication, &x.config, &x.topology,
			&x.batchLine, &x.batchStage, &x.formal, &x.PipelineID, &x.status, &x.finished, &x.deployment, &x.proof, &x.owners, &x.sharedCandidate)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (x *record) resolve() error {
	if !validSHA(x.SHA) || !positive.MatchString(x.PipelineID) || !positive.MatchString(x.project) || (x.owners != 1 && !x.sharedCandidate) || x.ref == "" {
		return ErrEvidence
	}
	x.origin = x.StageID
	x.TargetID = x.config.TargetID
	if x.TargetID == "" || x.LineID == "" || x.origin == "" || x.config.ConfigurationRevision <= 0 || x.config.Environment != x.environment {
		return ErrAmbiguous
	}
	targets, origins := 0, 0
	for _, t := range x.topology.Targets {
		if t.ID == x.TargetID && t.Environment == x.environment {
			targets++
		}
	}
	var matches []string
	for _, line := range x.topology.Lines {
		if line.ID != x.LineID {
			continue
		}
		for _, s := range line.Stages {
			if s.ID == x.origin && s.Kind == "deploy" && s.TargetID != "" {
				origins++
			}
			if s.TargetID == x.TargetID && s.ID != "" && x.deploysTo(s) {
				matches = append(matches, s.ID)
			}
		}
	}
	if targets != 1 || origins != 1 || len(matches) != 1 {
		return ErrAmbiguous
	}
	x.StageID = matches[0]
	return nil
}

// A publication must match its recorded batch. Reused candidates may deploy to
// another stage, while an original run stays on the stage that built it.
func (x record) deploysTo(s domain.DeploymentStage) bool {
	if x.publication {
		return s.Kind == "release" && x.batchLine == x.LineID && x.batchStage == x.origin && x.formal == s.ID
	}
	return s.Kind == "deploy" && (x.candidate != x.SourceRunID || s.ID == x.origin)
}

// Shared CI belongs only to the recorded original attempt. Each target
// retains its own deployment proof and event key.
func (x record) ownsCI() bool {
	return x.owners == 1 || (x.sharedCandidate && !x.publication && x.SourceRunID == x.candidate)
}

func (x record) deploymentEvent() (Event, error) {
	e := x.Event
	switch x.status {
	case "succeeded":
		p := x.proof
		if p == nil || p.DeploymentID == "" || p.DeploymentID != x.deployment || p.SHA != x.SHA || p.Pipeline.ID != x.PipelineID ||
			string(p.Environment) != x.logical || p.ArtifactID == "" || (x.artifact != "" && p.ArtifactID != x.artifact) || p.DeployedAt.IsZero() {
			return Event{}, ErrEvidence
		}
		e.Kind, e.At = "deployment.succeeded", p.DeployedAt
	case "deployment_failed":
		if x.finished == nil || x.finished.IsZero() || x.proof != nil {
			return Event{}, ErrEvidence
		}
		e.Kind, e.At = "deployment.failed", *x.finished
	default:
		return Event{}, nil
	}
	e.Key = strings.Join([]string{e.Kind, e.BoardID, e.SourceRunID, e.TargetID, e.AttemptID}, "/")
	return e, nil
}

func (r Reader) poll(ctx context.Context, board string, since time.Time) ([]Event, error) {
	var cutoff *time.Time
	if !since.IsZero() {
		cutoff = &since
	}
	rows, err := r.records(ctx, board, "", cutoff)
	if err != nil {
		return nil, err
	}
	var events []Event
	var issues []error
	add := func(e Event, err error) {
		if err != nil {
			issues = append(issues, err)
		} else if e.Kind != "" && !e.At.Before(since) {
			events = append(events, e)
		}
	}
	for _, x := range rows {
		if ctx.Err() != nil {
			return events, ctx.Err()
		}
		if err := x.resolve(); err != nil {
			issues = append(issues, fmt.Errorf("%s: %w", x.AttemptID, err))
			continue
		}
		add(x.deploymentEvent())
		if !x.ownsCI() {
			continue
		}
		g, err := r.gitlab(ctx, x)
		if err != nil {
			issues = append(issues, err)
			continue
		}
		add(g.pipeline(ctx, x))
	}
	return events, errors.Join(issues...)
}

func (r Reader) lookup(ctx context.Context, e Event) (record, error) {
	if e.BoardID == "" || e.SourceRunID == "" || e.AttemptID == "" {
		return record{}, ErrEvidence
	}
	rows, err := r.records(ctx, e.BoardID, e.AttemptID, nil)
	if err != nil {
		return record{}, err
	}
	if len(rows) != 1 {
		return record{}, ErrEvidence
	}
	x := rows[0]
	if err = x.resolve(); err != nil {
		return record{}, err
	}
	if x.SourceRunID != e.SourceRunID || x.LineID != e.LineID || (x.StageID != e.StageID && !(strings.HasPrefix(e.Kind, "pipeline.") && x.ownsCI() && x.origin == e.StageID)) {
		return record{}, ErrEvidence
	}
	return x, nil
}

func (r Reader) manual(ctx context.Context, e Event) (Event, error) {
	x, err := r.lookup(ctx, e)
	if err != nil {
		return Event{}, err
	}
	verified, err := x.deploymentEvent()
	if err != nil {
		return Event{}, err
	}
	if verified.Kind == "" {
		if !x.ownsCI() {
			return Event{}, ErrEvidence
		}
		g, err := r.gitlab(ctx, x)
		if err != nil {
			return Event{}, err
		}
		verified, err = g.pipeline(ctx, x)
		if err != nil {
			return Event{}, err
		}
		if verified.Kind == "" {
			return Event{}, ErrEvidence
		}
	}
	if verified.StageID != e.StageID {
		return Event{}, ErrEvidence
	}
	verified.Kind = "manual"
	verified.Key = "manual/" + x.BoardID + "/" + x.AttemptID
	return verified, nil
}
