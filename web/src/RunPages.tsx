import { compactId } from './displayText'
import { CandidateDispatch } from './CandidateDispatch'
import { RoutingReading } from './RoutingReading'
import { RunArtifactSection } from './RunArtifacts'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import './operations.css'
import { CursorPagination } from './CursorPagination'
import { ArrowLeft, History, RotateCw } from 'lucide-react'
import { Link, useParams, useSearchParams } from 'react-router'
import { api } from './api'
import type { BoardSummary, DeploymentAttempt, DeploymentStatus, MergeStep, RunStatus } from './contracts'
import { queries, runQueryKey } from './queries'
import { boardEnvironmentsUrl, boardUrl, runHistoryUrl, runUrl, useBoardSummary } from './routes'
import { triggerLabels } from './targetCI'
import {
  Empty, LoadError, Loading, Notice, PipelineLink, Sha, StatusBadge, Time,
  deploymentStatuses, runStatuses, stepStatuses,
} from './ui'
import { common } from './i18n/common'
import { runs as t } from './i18n/runs'

function RunBadge({ status, deploymentStatus }: { status: RunStatus; deploymentStatus?: DeploymentStatus }) {
  const failed = deploymentStatus === 'ci_failed' || deploymentStatus === 'deployment_failed'
  return <StatusBadge value={status === 'failed' && failed ? deploymentStatuses()[deploymentStatus] : runStatuses()[status]} />
}

export function RunHistoryPage() {
  const board = useBoardSummary()
  const [search] = useSearchParams()
  const cursor = search.get('cursor') ?? ''
  const targetId = search.get('target') ?? ''
  const query = useQuery(queries.runHistory(board.workspaceId, board.id, cursor, targetId))
  const runs = query.isError ? [] : query.data?.items ?? []
  const nextCursor = query.isError ? undefined : query.data?.nextCursor
  const historyPath = (next?: string) => runHistoryUrl(board.workspaceId, board.id, targetId, next)

  return <section className="page-stack" aria-labelledby="history-heading">
    <div className="sheet">
      <div className="sheet-bar">
        <h2 id="history-heading"><History size={18} aria-hidden="true" />{t.buildHistory}</h2>
        <div className="button-row">
          {runs.length ? <small className="muted">{t.onThisPage(runs.length)}</small> : null}
          {targetId ? <Link className="button" to={boardEnvironmentsUrl(board.workspaceId, board.id, targetId)}>{t.backToEnvironments}</Link> : null}
        </div>
      </div>
    {query.isPending ? <Loading label={t.loadingBuildHistory} />
      : query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} />
      : runs.length === 0 ? <Empty title={cursor ? t.noBuildsOnThisPage : t.noBuilds}>
        {cursor ? null : t.whenCardEntersDeploymentColumn}
      </Empty>
      : <div className="table-wrap run-register" role="region" aria-label={t.buildHistoryTable} tabIndex={0}>
        <table>
          <thead><tr>
            <th scope="col">{common.build}</th><th scope="col">{common.status}</th><th scope="col">{t.releaseLineStage}</th><th scope="col">{t.target}</th>
            <th scope="col">{common.candidateSha}</th><th scope="col">{t.createdAt}</th><th scope="col">CI/CD</th>
          </tr></thead>
          <tbody>{runs.map((run) => <tr key={run.id}>
            <th scope="row"><Link to={runUrl(board.workspaceId, board.id, run.id)}>#{compactId(run.id)}</Link></th>
            <td><RunBadge status={run.status} deploymentStatus={run.deploymentStatus} /></td>
            <td>{t.lineAndStage(compactId(run.lineId), compactId(run.stageId))}</td>
            <td>
              {run.targetEnvironment || run.environment}
              {run.releaseKey ? <div className="muted">release/{run.releaseKey}</div> : null}
            </td>
            <td><Sha value={run.candidateSha} /></td>
            <td><Time value={run.createdAt} short /></td>
            <td><PipelineLink pipeline={run.pipeline} /></td>
          </tr>)}</tbody>
        </table>
      </div>}
    </div>
    <CursorPagination label={t.buildHistoryPages} cursor={cursor} nextCursor={nextCursor}
      pagePath={historyPath} />
  </section>
}

export function RunDetailPage() {
  const { runId } = useParams()
  const board = useBoardSummary()
  return runId ? <RunDetail key={runId} board={board} runId={runId} /> : null
}

function RunDetail({ board, runId }: { board: BoardSummary; runId: string }) {
  const query = useQuery(queries.run(board.workspaceId, board.id, runId))
  const client = useQueryClient()
  const retry = useMutation({
    mutationFn: () => api.retryRun(board.id, runId),
    onSuccess: () => client.invalidateQueries({ queryKey: runQueryKey(board.workspaceId, board.id) }),
  })
  if (query.isPending) return <Loading label={t.loadingBuildDetails} />
  if (query.isError) return <LoadError error={query.error} retry={() => void query.refetch()} />
  const run = query.data
  if (run.boardId !== board.id || run.id !== runId) return <Empty title={t.buildUnavailable} />

  const retryLabel = run.status === 'ref_sync_pending' ? t.syncFixedBranch
    : run.status === 'awaiting_reconciliation' || run.status === 'deploying' ? t.verifyDeploymentAgain
    : ['failed', 'blocked'].includes(run.status) ? t.retryBuild : undefined
  const stepsByCard = new Map(run.steps.filter((step) => step.cardId).map((step) => [step.cardId, step]))
  const upstream = run.steps.find((step) => step.kind === 'upstream')
  const boardPath = boardUrl(board.workspaceId, board.id)
  const config = run.targetConfig

  return <div className="page-stack">
    <Link className="inline-link back-link" to={`${boardPath}/runs`}>
      <ArrowLeft size={16} aria-hidden="true" />{t.buildHistory}
    </Link>
    <div className="section-heading">
      <div>
        <div className="heading-with-state"><h2>{common.build2(compactId(run.id))}</h2>
          <RunBadge status={run.status} deploymentStatus={run.deployments.at(-1)?.status} />
        </div>
        <p>{run.releaseKey ? `release/${run.releaseKey} → ` : ''}{run.targetEnvironment || run.environment} · <Time value={run.createdAt} /></p>
      </div>
      {retryLabel ? <button className="button" type="button" disabled={retry.isPending}
        onClick={() => retry.mutate()}><RotateCw size={16} aria-hidden="true" />
        {retry.isPending ? common.submitting : retryLabel}
      </button> : null}
    </div>
    {retry.error ? <Notice tone="danger">{retry.error.message}</Notice> : null}
    {retry.isSuccess ? <div role="status"><Notice tone="success">
      {t.requestSubmitted}<Link to={`${boardPath}/runs`}>{t.viewBuilds}</Link>
    </Notice></div> : null}
    {run.reason ? <Notice tone={run.status === 'failed' || run.status === 'blocked' ? 'danger' : 'warning'}>
      {run.reason}
    </Notice> : null}
    <section className="surface" aria-labelledby="snapshot-heading">
      <h3 id="snapshot-heading">{t.buildSnapshot}</h3>
      <dl className="facts">
        <div><dt>{t.baseSha}</dt><dd><Sha value={run.snapshot.baseSha} full /></dd></div>
        <div><dt>{common.candidateSha}</dt><dd><Sha value={run.candidateSha} full /></dd></div>
        <div><dt>{t.sourceColumnRevision}</dt><dd>{run.snapshot.listRevision}</dd></div>
        <div><dt>{t.previewBranch}</dt><dd><code>{run.previewRef}</code></dd></div>
        {run.successRef ? <div><dt>{t.successfulDeploymentBranch}</dt><dd><code>{run.successRef}</code></dd></div> : null}
        {config ? <>
          <div><dt>{common.deploymentTarget}</dt><dd><Link to={boardEnvironmentsUrl(board.workspaceId, board.id, config.targetId)}>{config.environment}</Link></dd></div>
          <div><dt>{t.targetSettingsRevision}</dt><dd>{config.configurationRevision ?? '—'}</dd></div>
          <div><dt>{t.trigger}</dt><dd>{triggerLabels()[config.ci.triggerMode]}</dd></div>
          <div><dt>{t.deploymentJob}</dt><dd>{config.ci.deploymentJob ? <code>{config.ci.deploymentJob}</code> : t.verifiedByEnvironmentDeploymentRecord}</dd></div>
          {config.ci.artifactPaths.length ? <div><dt>{t.artifactPaths}</dt><dd className="link-list">
            {config.ci.artifactPaths.map((path) => <code key={path}>{path}</code>)}
          </dd></div> : null}
        </> : null}
        {run.candidateId && run.candidateId !== run.id ? <div><dt>{t.originalCandidate}</dt><dd>
          <Link to={runUrl(board.workspaceId, board.id, run.candidateId)}>{common.build2(compactId(run.candidateId))}</Link>
        </dd></div> : null}
        {run.snapshot.upstream ? <div>
          <dt>{t.inheritedVersion}</dt>
          <dd><Link to={runUrl(board.workspaceId, board.id, run.snapshot.upstream.runId)}>
            {common.build2(compactId(run.snapshot.upstream.runId))}
          </Link> · <Sha value={run.snapshot.upstream.sha} full /></dd>
        </div> : null}
      </dl>
    </section>
    {run.id === run.candidateId && run.artifactId && <CandidateDispatch board={board} run={run} />}
    <RunArtifactSection board={board} runId={run.id} />
    <section className="section-stack" aria-labelledby="merge-heading">
      <h3 id="merge-heading">{t.mergeOrder}</h3>
      {run.snapshot.cards.length === 0 && !upstream && !run.snapshot.upstream
        ? <p className="muted">{t.thisSnapshotHasNoTicket}</p>
        : <ol className="timeline">
          {upstream || run.snapshot.upstream
            ? <StepRow title={t.mergedFromUpstream} step={upstream} sha={run.snapshot.upstream?.sha} /> : null}
          {run.snapshot.cards.map((card) => <StepRow key={card.cardId} title={card.ticketKey ?? common.unidentifiedTicket}
            branch={card.branchRef} sha={card.sha} step={stepsByCard.get(card.cardId)} />)}
        </ol>}
    </section>
    <section className="section-stack" aria-labelledby="attempt-heading">
      <h3 id="attempt-heading">{t.deploymentAttempts}</h3>
      {run.deployments.length === 0 ? <div className="surface muted">{t.thisBuildHasNoDeployment}</div> :
        <ol className="attempts">{run.deployments.map((attempt) =>
          <li className="surface" key={attempt.operationId}><Attempt attempt={attempt} /></li>,
        )}</ol>}
    </section>
  </div>
}

function StepRow({ title, branch, sha, step }: { title: string; branch?: string; sha?: string; step?: MergeStep }) {
  return <li className="step-row">
    <div>
      <strong>{title}</strong>
      {branch ? <p className="branch muted">{branch}</p> : null}
      <div className="meta-line">
        <span>{t.input}<Sha value={step?.inputSha ?? sha} full /></span>
        {step?.resultSha ? <span>{t.mergeResult}<Sha value={step.resultSha} full /></span> : null}
      </div>
      {step?.conflictFiles?.length ? <ul className="conflict-files">
        {step.conflictFiles.map((file) => <li key={file}><code>{file}</code></li>)}
      </ul> : null}
    </div>
    <StatusBadge value={stepStatuses()[step?.status ?? 'pending']} />
  </li>
}

function Attempt({ attempt }: { attempt: DeploymentAttempt }) {
  const { evidence } = attempt
  return <>
    <div className="heading-with-state">
      <StatusBadge value={deploymentStatuses()[attempt.status]} />
      <PipelineLink pipeline={evidence?.pipeline ?? attempt.pipeline} />
    </div>
    {attempt.reason ? <p>{attempt.reason}</p> : null}
    <dl className="facts">
      <div><dt>{t.operationId}</dt><dd><code title={attempt.operationId}>{compactId(attempt.operationId)}</code></dd></div>
      <div><dt>{common.deploymentId}</dt><dd>{compactId(evidence?.deploymentId ?? attempt.deploymentId ?? '—')}</dd></div>
      <div><dt>{t.startedAt}</dt><dd><Time value={attempt.startedAt} /></dd></div>
      <div><dt>{t.endedAt}</dt><dd><Time value={attempt.finishedAt} /></dd></div>
      {evidence ? <>
        <div><dt>{t.deploymentVerifiedAt}</dt><dd><Time value={evidence.deployedAt} /></dd></div>
        <div><dt>{t.environment}</dt><dd>{evidence.environment}</dd></div>
        <div><dt>{t.deployedSha}</dt><dd><Sha value={evidence.sha} full /></dd></div>
        <div><dt>{common.artifact}</dt><dd><code title={evidence.artifactId}>{compactId(evidence.artifactId)}</code></dd></div>
        {evidence.routing && <RoutingReading reading={evidence.routing} />}
      </> : null}
    </dl>
  </>
}
