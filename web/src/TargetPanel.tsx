import { useQuery } from '@tanstack/react-query'
import { RadioTower, Settings2 } from 'lucide-react'
import { useId } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { ApiError } from './api'
import type { Board, BoardSummary } from './contracts'
import type { DeploymentLines, DeploymentTarget, TargetRun } from './deploymentLineContracts'
import { compactId } from './displayText'
import { legacyEnvironment } from './lineBoard'
import { queries } from './queries'
import { boardEnvironmentsUrl, boardUrl, lineSettingsUrl, runHistoryUrl, runUrl } from './routes'
import { RoutingReading } from './RoutingReading'
import { TargetArtifactDownloads } from './TargetArtifactPanel'
import { EnvironmentPanel } from './UatPanel'
import { Badge, Dialog, HotfixBadge, LoadError, Loading, PipelineLink, Sha, StatusBadge, Time, runStatuses } from './ui'

export function DeploymentInfoDialog({ target, title, board, data, onClose }: {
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

interface TargetProps {
  target: DeploymentTarget
  board: BoardSummary
  data: DeploymentLines
}

function useTargetRuntime({ target, board, data }: TargetProps) {
  const query = useQuery(queries.target(board.workspaceId, board.id, target.id))
  const defaultLine = data.lines.find(({ id }) => id === 'default')
  const legacyStage = defaultLine?.stages.find(({ id, targetId }) => id === target.id && targetId === id)
  const environment = legacyStage ? legacyEnvironment(target.id) : undefined
  const runtime = !query.isError && query.data?.targetEnvironment === target.environment ? query.data : undefined
  const missing = query.error instanceof ApiError && query.error.status === 404
  const loadLegacy = missing && environment !== undefined
  const legacyQuery = useQuery({ ...queries.board(board.workspaceId, board.id), enabled: loadLegacy })
  const legacyBoard = loadLegacy && legacyQuery.isSuccess && legacyQuery.data.id === board.id &&
    legacyQuery.data.workspaceId === board.workspaceId ? legacyQuery.data : undefined
  const legacyState = legacyBoard && environment ? legacyBoard.environments[environment] : undefined
  const legacyMatches = [legacyState?.current, legacyState?.lastSuccessful]
    .every((version) => !version || version.environment === target.environment)
  const legacy = legacyMatches ? legacyState : undefined
  const latest = runtime?.latest && runtime.latest.runId !== runtime.active?.runId && runtime.latest.runId !== runtime.current?.runId
    ? runtime.latest : undefined
  const current = runtime?.current ?? legacy?.current ?? legacy?.lastSuccessful
  const active = runtime?.active ?? legacy?.active
  const pending = query.isPending || (loadLegacy && legacyQuery.isPending)
  const error = loadLegacy ? legacyQuery.error : missing ? null : query.error
  const retry = loadLegacy ? legacyQuery.refetch : query.refetch
  const loadState = pending ? <Loading label={loadLegacy ? '讀取環境部署…' : '讀取部署目標…'} />
    : error || (query.isSuccess && !runtime) ? <LoadError
      error={error ?? new Error('實體目標已變更，請重新載入部署資訊。')} retry={() => void retry()} /> : null

  return { runtime, legacy, latest, current, active, loadState, missing, loadLegacy, legacyBoard,
    legacyMatches, environment, defaultLine }
}

export function TargetArtifacts({ board, target, data }: TargetProps) {
  const { runtime, legacy, latest, current, active, loadState } = useTargetRuntime({ board, target, data })
  const artifactRuns = [
    current ? { ...current, label: (runtime?.state ?? legacy?.state) === 'confirmed' ? '現行版本' : '最近確認版本' } : undefined,
    active?.runId ? { runId: active.runId, label: '進行中', sha: active.candidateSha } : undefined,
    latest?.runId ? { runId: latest.runId, label: '最近執行', sha: latest.candidateSha } : undefined,
  ]
  return loadState ?? <TargetArtifactDownloads board={board} targetId={target.id} environment={target.environment} runs={artifactRuns} />
}

export function TargetDetails({ target, board, data, onSettings, renderVersion }: TargetProps & {
  onSettings?: () => void
  renderVersion?: (runId: string, sha: string) => ReactNode
}) {
  const heading = useId()
  const { runtime, latest, loadState, missing, loadLegacy, legacyBoard, legacyMatches, environment, defaultLine } =
    useTargetRuntime({ board, target, data })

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
        {batch && batch.priority === 'hotfix' ? <HotfixBadge /> : null}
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
      {!loadLegacy ? <p className="target-environment">GitLab 環境 <code>{target.environment}</code></p> : null}
      {onSettings ? <button type="button" className="button" aria-haspopup="dialog" onClick={(event) => { event.currentTarget.focus(); onSettings() }}>
        <Settings2 size={16} aria-hidden="true" />環境設定
      </button> : <Link className="button" to={boardEnvironmentsUrl(board.workspaceId, board.id, target.id)}>
        環境部署紀錄
      </Link>}
      <Link className="button" to={lineSettingsUrl(board.workspaceId, board.id, { target: target.id })}>
        發佈線的實體目標設定
      </Link>
      <Link className="button" to={runHistoryUrl(board.workspaceId, board.id, target.id)}>
        查看此目標的組版紀錄
      </Link>
    </div>
    {loadState ?? (missing ? legacyBoard && legacyMatches && environment
      ? <EnvironmentPanel board={legacyBoard} environment={environment} origin={defaultLine?.name} renderVersion={renderVersion} />
      : <p className="muted">暫無此目標的部署資料。</p> : null)}
    {runtime ? <section className="uat-panel" aria-labelledby={heading}>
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
              {runtime.current.archiveId ? <div><dt>發版封存</dt><dd><Link to={`${boardUrl(board.workspaceId, board.id)}/archives?archive=${encodeURIComponent(runtime.current.archiveId)}`}>
                查看封存快照
              </Link></dd></div> : null}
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
