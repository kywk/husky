import { compactId } from './displayText'
import { CandidateDispatch } from './CandidateDispatch'
import { RoutingReading } from './RoutingReading'
import { RunArtifactSection } from './RunArtifacts'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import './operations.css'
import { ArrowLeft, RotateCw } from 'lucide-react'
import { Link, useParams, useSearchParams } from 'react-router'
import { api } from './api'
import type { BoardSummary, DeploymentAttempt, DeploymentStatus, MergeStep, RunStatus } from './contracts'
import { queries, runQueryKey } from './queries'
import { boardEnvironmentsUrl, boardUrl, runUrl, useBoardSummary } from './routes'
import { triggerLabels } from './targetCI'
import {
  Empty, LoadError, Loading, Notice, PipelineLink, Sha, StatusBadge, Time,
  deploymentStatuses, runStatuses, stepStatuses,
} from './ui'

function RunBadge({ status, deploymentStatus }: { status: RunStatus; deploymentStatus?: DeploymentStatus }) {
  const failed = deploymentStatus === 'ci_failed' || deploymentStatus === 'deployment_failed'
  return <StatusBadge value={status === 'failed' && failed ? deploymentStatuses[deploymentStatus] : runStatuses[status]} />
}

export function RunHistoryPage() {
  const board = useBoardSummary()
  const [search] = useSearchParams()
  const cursor = search.get('cursor') ?? ''
  const targetId = search.get('target') ?? ''
  const query = useQuery(queries.runHistory(board.workspaceId, board.id, cursor, targetId))
  const runs = query.isError ? [] : query.data?.items ?? []
  const nextCursor = query.isError ? undefined : query.data?.nextCursor
  function historyPath(next?: string) {
    const params = new URLSearchParams()
    if (targetId) params.set('target', targetId)
    if (next) params.set('cursor', next)
    return `${boardUrl(board.workspaceId, board.id)}/runs${params.size ? `?${params}` : ''}`
  }

  return <section className="page-stack" aria-labelledby="history-heading">
    <div className="section-heading">
      <h2 id="history-heading">組版紀錄</h2>
      {targetId ? <Link className="button" to={boardEnvironmentsUrl(board.workspaceId, board.id, targetId)}>返回環境部署</Link> : null}
    </div>
    {query.isPending ? <Loading label="讀取組版紀錄…" />
      : query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} />
      : runs.length === 0 ? <Empty title={cursor ? '這一頁沒有組版紀錄' : '尚無組版紀錄'}>
        {cursor ? null : '卡片進入部署欄位後，可在這裡查看組版與部署結果。'}
      </Empty>
      : <div className="table-wrap run-register" role="region" aria-labelledby="history-heading" tabIndex={0}>
        <table>
          <thead><tr>
            <th scope="col">組版</th><th scope="col">狀態</th><th scope="col">部署線／階段</th><th scope="col">目標</th>
            <th scope="col">候選 SHA</th><th scope="col">建立時間</th><th scope="col">CI/CD</th>
          </tr></thead>
          <tbody>{runs.map((run) => <tr key={run.id}>
            <th scope="row"><Link to={runUrl(board.workspaceId, board.id, run.id)}>#{compactId(run.id)}</Link></th>
            <td><RunBadge status={run.status} deploymentStatus={run.deploymentStatus} /></td>
            <td>{compactId(run.lineId)}／{compactId(run.stageId)}</td>
            <td>
              {run.targetEnvironment || run.environment}
              {run.releaseKey ? <div className="muted">release/{run.releaseKey}</div> : null}
            </td>
            <td><Sha value={run.candidateSha} /></td>
            <td><Time value={run.createdAt} /></td>
            <td><PipelineLink pipeline={run.pipeline} /></td>
          </tr>)}</tbody>
        </table>
      </div>}
    {cursor || nextCursor ? <nav className="button-row" aria-label="組版紀錄分頁">
      {cursor ? <Link className="button" to={historyPath()}>回到最新紀錄</Link> : null}
      {nextCursor ? <Link className="button" to={historyPath(nextCursor)}>下一頁</Link> : null}
    </nav> : null}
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
  if (query.isPending) return <Loading label="讀取組版明細…" />
  if (query.isError) return <LoadError error={query.error} retry={() => void query.refetch()} />
  const run = query.data
  if (run.boardId !== board.id || run.id !== runId) return <Empty title="組版無法開啟" />

  const retryLabel = run.status === 'ref_sync_pending' ? '補同步固定分支'
    : run.status === 'awaiting_reconciliation' || run.status === 'deploying' ? '重新核對部署'
    : ['failed', 'blocked'].includes(run.status) ? '重試組版' : undefined
  const stepsByCard = new Map(run.steps.filter((step) => step.cardId).map((step) => [step.cardId, step]))
  const upstream = run.steps.find((step) => step.kind === 'upstream')
  const boardPath = boardUrl(board.workspaceId, board.id)
  const config = run.targetConfig

  return <div className="page-stack">
    <Link className="inline-link back-link" to={`${boardPath}/runs`}>
      <ArrowLeft size={16} aria-hidden="true" />組版紀錄
    </Link>
    <div className="section-heading">
      <div>
        <div className="heading-with-state"><h2>組版 #{compactId(run.id)}</h2>
          <RunBadge status={run.status} deploymentStatus={run.deployments.at(-1)?.status} />
        </div>
        <p>{run.releaseKey ? `release/${run.releaseKey} → ` : ''}{run.targetEnvironment || run.environment} · <Time value={run.createdAt} /></p>
      </div>
      {retryLabel ? <button className="button" type="button" disabled={retry.isPending}
        onClick={() => retry.mutate()}><RotateCw size={16} aria-hidden="true" />
        {retry.isPending ? '提交中…' : retryLabel}
      </button> : null}
    </div>
    {retry.error ? <Notice tone="danger">{retry.error.message}</Notice> : null}
    {retry.isSuccess ? <div role="status"><Notice tone="success">
      已提交處理要求。<Link to={`${boardPath}/runs`}>查看組版紀錄</Link>
    </Notice></div> : null}
    {run.reason ? <Notice tone={run.status === 'failed' || run.status === 'blocked' ? 'danger' : 'warning'}>
      {run.reason}
    </Notice> : null}
    <section className="surface" aria-labelledby="snapshot-heading">
      <h3 id="snapshot-heading">組版快照</h3>
      <dl className="facts">
        <div><dt>基底 SHA</dt><dd><Sha value={run.snapshot.baseSha} full /></dd></div>
        <div><dt>候選 SHA</dt><dd><Sha value={run.candidateSha} full /></dd></div>
        <div><dt>來源欄位修訂版</dt><dd>{run.snapshot.listRevision}</dd></div>
        <div><dt>預覽分支</dt><dd><code>{run.previewRef}</code></dd></div>
        {run.successRef ? <div><dt>成功部署分支</dt><dd><code>{run.successRef}</code></dd></div> : null}
        {config ? <>
          <div><dt>部署目標</dt><dd><Link to={boardEnvironmentsUrl(board.workspaceId, board.id, config.targetId)}>{config.environment}</Link></dd></div>
          <div><dt>目標設定修訂版</dt><dd>{config.configurationRevision ?? '—'}</dd></div>
          <div><dt>觸發時機</dt><dd>{triggerLabels[config.ci.triggerMode]}</dd></div>
          <div><dt>部署 Job</dt><dd>{config.ci.deploymentJob ? <code>{config.ci.deploymentJob}</code> : '沿用環境部署紀錄核對'}</dd></div>
          {config.ci.artifactPaths.length ? <div><dt>產物收集路徑</dt><dd className="link-list">
            {config.ci.artifactPaths.map((path) => <code key={path}>{path}</code>)}
          </dd></div> : null}
        </> : null}
        {run.candidateId && run.candidateId !== run.id ? <div><dt>原始候選</dt><dd>
          <Link to={runUrl(board.workspaceId, board.id, run.candidateId)}>組版 #{compactId(run.candidateId)}</Link>
        </dd></div> : null}
        {run.snapshot.upstream ? <div>
          <dt>繼承版本</dt>
          <dd><Link to={runUrl(board.workspaceId, board.id, run.snapshot.upstream.runId)}>
            組版 #{compactId(run.snapshot.upstream.runId)}
          </Link> · <Sha value={run.snapshot.upstream.sha} full /></dd>
        </div> : null}
      </dl>
    </section>
    {run.id === run.candidateId && run.artifactId && <CandidateDispatch board={board} run={run} />}
    <RunArtifactSection board={board} runId={run.id} />
    <section className="section-stack" aria-labelledby="merge-heading">
      <h3 id="merge-heading">合併順序</h3>
      {run.snapshot.cards.length === 0 && !upstream && !run.snapshot.upstream
        ? <p className="muted">本次快照沒有工單或上游合併步驟。</p>
        : <ol className="timeline">
          {upstream || run.snapshot.upstream
            ? <StepRow title="合入上游" step={upstream} sha={run.snapshot.upstream?.sha} /> : null}
          {run.snapshot.cards.map((card) => <StepRow key={card.cardId} title={card.ticketKey ?? '待辨識工單'}
            branch={card.branchRef} sha={card.sha} step={stepsByCard.get(card.cardId)} />)}
        </ol>}
    </section>
    <section className="section-stack" aria-labelledby="attempt-heading">
      <h3 id="attempt-heading">部署嘗試</h3>
      {run.deployments.length === 0 ? <div className="surface muted">本次組版尚無部署嘗試。</div> :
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
        <span>輸入 <Sha value={step?.inputSha ?? sha} full /></span>
        {step?.resultSha ? <span>合併結果 <Sha value={step.resultSha} full /></span> : null}
      </div>
      {step?.conflictFiles?.length ? <ul className="conflict-files">
        {step.conflictFiles.map((file) => <li key={file}><code>{file}</code></li>)}
      </ul> : null}
    </div>
    <StatusBadge value={stepStatuses[step?.status ?? 'pending']} />
  </li>
}

function Attempt({ attempt }: { attempt: DeploymentAttempt }) {
  const { evidence } = attempt
  return <>
    <div className="heading-with-state">
      <StatusBadge value={deploymentStatuses[attempt.status]} />
      <PipelineLink pipeline={evidence?.pipeline ?? attempt.pipeline} />
    </div>
    {attempt.reason ? <p>{attempt.reason}</p> : null}
    <dl className="facts">
      <div><dt>操作 ID</dt><dd><code title={attempt.operationId}>{compactId(attempt.operationId)}</code></dd></div>
      <div><dt>部署 ID</dt><dd>{compactId(evidence?.deploymentId ?? attempt.deploymentId ?? '—')}</dd></div>
      <div><dt>開始時間</dt><dd><Time value={attempt.startedAt} /></dd></div>
      <div><dt>結束時間</dt><dd><Time value={attempt.finishedAt} /></dd></div>
      {evidence ? <>
        <div><dt>確認部署時間</dt><dd><Time value={evidence.deployedAt} /></dd></div>
        <div><dt>部署環境</dt><dd>{evidence.environment}</dd></div>
        <div><dt>部署 SHA</dt><dd><Sha value={evidence.sha} full /></dd></div>
        <div><dt>產物</dt><dd><code title={evidence.artifactId}>{compactId(evidence.artifactId)}</code></dd></div>
        {evidence.routing && <RoutingReading reading={evidence.routing} />}
      </> : null}
    </dl>
  </>
}
