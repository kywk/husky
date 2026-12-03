import { compactId } from './displayText'
import { useQuery } from '@tanstack/react-query'
import { RadioTower } from 'lucide-react'
import { useId } from 'react'
import { Link } from 'react-router'
import { ApiError } from './api'
import type { Board, BoardSummary } from './contracts'
import type { DeploymentLines, DeploymentTarget, TargetRun } from './deploymentLineContracts'
import { legacyEnvironment } from './lineBoard'
import { queries } from './queries'
import { boardEnvironmentsUrl, boardUrl, runUrl } from './routes'
import { RoutingReading } from './RoutingReading'
import { TargetArtifactDownloads, TargetArtifactTabs } from './TargetArtifactPanel'
import { EnvironmentPanel } from './UatPanel'
import { Badge, Dialog, LoadError, Loading, PipelineLink, Sha, StatusBadge, Time, runStatuses } from './ui'

export function TargetDialog({ target, title, board, data, onClose }: {
  target: DeploymentTarget
  title: string
  board: Board
  data: DeploymentLines
  onClose: () => void
}) {
  return <Dialog title={title} onClose={onClose}>
    <TargetRuntimePanel target={target} board={board} data={data} legacyBoard={board} />
    <div className="target-record-links">
      <Link className="button" to={boardEnvironmentsUrl(board.workspaceId, board.id, target.id)}>環境部署紀錄</Link>
    </div>
  </Dialog>
}

export function TargetRuntimePanel({ target, board, data, legacyBoard }: {
  target: DeploymentTarget
  board: BoardSummary
  data: DeploymentLines
  legacyBoard?: Board
}) {
  const heading = useId()
  const query = useQuery(queries.target(board.workspaceId, board.id, target.id))
  const environment = legacyEnvironment(target.id)
  const defaultLine = data.lines.find(({ id }) => id === 'default')
  const runtime = query.data?.targetEnvironment === target.environment ? query.data : undefined
  const missing = query.error instanceof ApiError && query.error.status === 404
  const loadError = query.isError && !missing ? query.error
    : query.data && !runtime && !query.isError ? new Error('GitLab 環境已更新，請重新載入部署資訊。') : undefined
  const loadState = query.isPending ? <Loading label="讀取部署目標…" />
    : loadError ? <LoadError error={loadError} retry={() => void query.refetch()} /> : null
  const physicalEnvironment = runtime && !query.isError ? runtime.targetEnvironment
    : missing && environment && legacyBoard ? undefined : target.environment
  const latest = runtime?.latest && runtime.latest.runId !== runtime.active?.runId && runtime.latest.runId !== runtime.current?.runId
    ? runtime.latest : undefined
  const legacy = missing && environment ? legacyBoard?.environments[environment] : undefined
  const current = runtime?.current ?? legacy?.current ?? legacy?.lastSuccessful
  const active = runtime?.active ?? legacy?.active
  const artifactRuns = [
    current ? { ...current, label: (runtime?.state ?? legacy?.state) === 'confirmed' ? '現行版本' : '最近確認版本' } : undefined,
    active?.runId ? { runId: active.runId, label: '進行中', sha: active.candidateSha } : undefined,
    latest?.runId ? { runId: latest.runId, label: '最近執行', sha: latest.candidateSha } : undefined,
  ]

  function origin(lineId: string, stageId: string) {
    const line = data.lines.find(({ id }) => id === lineId)
    const stage = line?.stages.find(({ id }) => id === stageId)
    return `${line?.name ?? lineId} / ${stage?.name ?? stageId}`
  }

  function href(id: string) {
    return runUrl(board.workspaceId, board.id, id)
  }

  function runSummary(run: TargetRun) {
    const batch = run.listId && data.releaseBatches.find(({ id }) => id === run.listId)
    return <>
      <div className="meta-line">
        {run.runId ? <Link to={href(run.runId)}>組版 #{compactId(run.runId)}</Link> : null}
        <span>{origin(run.lineId, run.stageId)}</span>
        {batch ? <span>release/{batch.releaseKey}</span> : null}
        <StatusBadge value={runStatuses[run.status]} />
      </div>
      <div className="meta-line">
        {run.candidateSha ? <Sha value={run.candidateSha} /> : null}
        {run.readyAt ? <span>最早 <Time value={run.readyAt} /></span> : null}
        {run.pipeline ? <PipelineLink pipeline={run.pipeline} /> : null}
      </div>
      {run.reason ? <p>{run.reason}</p> : null}
    </>
  }

  const deployment = <>
    {physicalEnvironment ? <p className="target-environment">GitLab 環境 <code>{physicalEnvironment}</code></p> : null}
    {loadState}
    {missing && environment && legacyBoard ? <EnvironmentPanel board={legacyBoard} environment={environment}
      origin={defaultLine?.name} /> : null}
    {missing && !(environment && legacyBoard) ? <p className="muted">暫無此目標的部署資料。</p> : null}
    {runtime && !query.isError ? <section className="uat-panel" aria-labelledby={heading}>
      <div className="uat-header">
        <div className="section-title">
          <div className="environment-mark"><RadioTower size={21} aria-hidden="true" /></div>
          <h2 id={heading}>{target.name}</h2>
        </div>
        {runtime.state === 'unknown' ? <Badge tone="warning">部署狀態待核對</Badge>
          : runtime.state === 'deploying' ? <Badge tone="info">部署中</Badge>
          : runtime.state === 'confirmed' ? <Badge tone="success">部署已確認</Badge>
          : <Badge>尚無成功部署</Badge>}
      </div>
      <div className="uat-body">
        <div className="uat-version">
          {runtime.current ? <div className="version-block">
            <div className="version-head">
              <h3>{runtime.state === 'unknown' ? '最近確認版本' : runtime.state === 'deploying' ? '先前確認版本' : '現行版本'}</h3>
              <Link to={href(runtime.current.runId)}>
                {runtime.current.releaseKey ? `release/${runtime.current.releaseKey} ` : '組版 '}#{compactId(runtime.current.runId)}
              </Link>
            </div>
            <dl className="version-details">
              <div><dt>來源</dt><dd>{origin(runtime.current.lineId, runtime.current.stageId)}</dd></div>
              <div><dt>候選 SHA</dt><dd><Sha value={runtime.current.sha} /></dd></div>
              <div><dt>產物</dt><dd><code title={runtime.current.artifactId}>{compactId(runtime.current.artifactId)}</code></dd></div>
              <div><dt>部署 ID</dt><dd><code title={runtime.current.deploymentId}>{compactId(runtime.current.deploymentId)}</code></dd></div>
              <div><dt>部署時間</dt><dd><Time value={runtime.current.deployedAt} /></dd></div>
              <div><dt>CI/CD</dt><dd><PipelineLink pipeline={runtime.current.pipeline} /></dd></div>
              {runtime.current.archiveId ? <div><dt>發版封存</dt><dd><Link to={`${boardUrl(board.workspaceId, board.id)}/archives?archive=${encodeURIComponent(runtime.current.archiveId)}`}>
                查看封存快照
              </Link></dd></div> : null}
              {runtime.current.routing ? <RoutingReading reading={runtime.current.routing} /> : null}
            </dl>
          </div> : <p className="muted">尚無已確認的部署版本。</p>}
        </div>
        <div className="uat-activity">
          {runtime.active ? <div className="activity-row">
            <h3 className="activity-label">{runtime.state === 'unknown' ? '待核對' : '進行中'}</h3>
            {runSummary(runtime.active)}
          </div> : null}
          {latest ? <div className="activity-row">
            <h3 className="activity-label">最近執行</h3>
            {runSummary(latest)}
          </div> : null}
          <div className="queue">
            <h3>等待執行 <span className="count">{runtime.queue.length}</span></h3>
            {runtime.queue.length ? <ol>{runtime.queue.map((run) => <li
              key={run.runId || `${run.lineId}/${run.stageId}/${run.listId ?? ''}`}>{runSummary(run)}</li>)}</ol>
              : <p className="muted">目前沒有排隊批次</p>}
          </div>
        </div>
      </div>
    </section> : null}
  </>
  return <TargetArtifactTabs key={target.id} artifacts={loadState ??
    <TargetArtifactDownloads board={board} targetId={target.id} environment={target.environment} runs={artifactRuns} />}>
    {deployment}
  </TargetArtifactTabs>
}
