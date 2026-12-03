import { compactId } from './displayText'
import { useQuery } from '@tanstack/react-query'
import { RadioTower } from 'lucide-react'
import { useId } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { ApiError } from './api'
import type { Board, BoardSummary, Environment } from './contracts'
import type { DeploymentLines, DeploymentTarget, TargetRun } from './deploymentLineContracts'
import { legacyEnvironment } from './lineBoard'
import { queries } from './queries'
import { boardLineSettingsUrl, runUrl } from './routes'
import { RoutingReading } from './RoutingReading'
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
    <TargetDetails target={target} board={board} data={data} />
  </Dialog>
}

export function TargetDetails({ target, board, data, renderVersion }: {
  target: DeploymentTarget
  board: BoardSummary
  data: DeploymentLines
  renderVersion?: (runId: string, sha: string) => ReactNode
}) {
  const query = useQuery(queries.target(board.workspaceId, board.id, target.id))
  const heading = useId()
  const defaultLine = data.lines.find(({ id }) => id === 'default')
  const legacyStage = defaultLine?.stages.find(({ id, targetId }) => id === target.id && targetId === id)
  const environment = legacyStage ? legacyEnvironment(target.id) : undefined
  const runtime = query.data?.targetEnvironment === target.environment ? query.data : undefined
  const missing = query.error instanceof ApiError && query.error.status === 404
  const physicalEnvironment = runtime && !query.isError ? runtime.targetEnvironment : missing && environment ? undefined : target.environment
  const latest = runtime?.latest && runtime.latest.runId !== runtime.active?.runId && runtime.latest.runId !== runtime.current?.runId
    ? runtime.latest : undefined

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

  return <div className="section-stack target-details">
    <div className="button-row">
      {physicalEnvironment ? <p className="target-environment">GitLab 環境 <code>{physicalEnvironment}</code></p> : null}
      <Link className="button" to={boardLineSettingsUrl(board.workspaceId, board.id, { target: target.id })}>
        {target.name} 環境設定
      </Link>
    </div>
    {query.isPending ? <Loading label="讀取部署目標…" /> : null}
    {query.data && !runtime && !query.isError ? <LoadError error={new Error('實體目標已變更，請重新載入部署資訊。')}
      retry={() => void query.refetch()} /> : null}
    {missing && environment ? <LegacyTargetDetails board={board} environment={environment}
      physicalEnvironment={target.environment} origin={defaultLine?.name} renderVersion={renderVersion} /> : null}
    {missing && !environment ? <p className="muted">暫無此目標的部署資料。</p> : null}
    {query.isError && !missing ? <LoadError error={query.error} retry={() => void query.refetch()} /> : null}
    {runtime && !query.isError ? <section className="uat-panel" aria-labelledby={heading}>
      <div className="uat-header">
        <div className="section-title">
          <div className="environment-mark"><RadioTower size={21} aria-hidden="true" /></div>
          <h3 id={heading}>{renderVersion ? '部署狀態' : target.name}</h3>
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
              {runtime.current.routing ? <RoutingReading reading={runtime.current.routing} /> : null}
            </dl>
            {renderVersion?.(runtime.current.runId, runtime.current.sha)}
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
  </div>
}

function LegacyTargetDetails({ board, environment, physicalEnvironment, origin, renderVersion }: {
  board: BoardSummary
  environment: Environment
  physicalEnvironment: string
  origin?: string
  renderVersion?: (runId: string, sha: string) => ReactNode
}) {
  const query = useQuery(queries.board(board.workspaceId, board.id))
  if (query.isPending) return <Loading label="讀取環境部署…" />
  if (query.isError) return <LoadError error={query.error} retry={() => void query.refetch()} />
  if (query.data.id !== board.id || query.data.workspaceId !== board.workspaceId) return null
  const state = query.data.environments[environment]
  if ((state?.current && state.current.environment !== physicalEnvironment) ||
      (state?.lastSuccessful && state.lastSuccessful.environment !== physicalEnvironment)) {
    return <p className="muted">暫無此目標的部署資料。</p>
  }
  return <EnvironmentPanel board={query.data} environment={environment} origin={origin} renderVersion={renderVersion} />
}
