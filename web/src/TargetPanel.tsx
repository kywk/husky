import { useQuery } from '@tanstack/react-query'
import { Download, RadioTower, Settings2, Webhook } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import type { KeyboardEvent, ReactNode } from 'react'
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
import { TargetWebhooks } from './TargetWebhooks'
import { EnvironmentPanel } from './UatPanel'
import { Badge, Dialog, HotfixBadge, LoadError, Loading, PipelineLink, Sha, StatusBadge, Time, runStatuses } from './ui'

const targetTabs = [
  { id: 'deployment', title: '部署紀錄', Icon: RadioTower },
  { id: 'artifacts', title: '產物下載', Icon: Download },
  { id: 'webhooks', title: '外部 Webhook', Icon: Webhook },
] as const

type TargetTab = (typeof targetTabs)[number]['id']

function TargetTabs(panels: Record<TargetTab, ReactNode>) {
  const [active, setActive] = useState<TargetTab>('deployment')
  const uid = useId()
  const tabs = useRef<HTMLDivElement>(null)
  const nativeFocus = typeof HTMLElement !== 'undefined' && Object.hasOwn(HTMLElement.prototype, 'focusGroup')

  function moveFocus(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    if (nativeFocus) return
    const count = targetTabs.length
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? count - 1
      : event.key === 'ArrowLeft' ? (index + count - 1) % count
      : event.key === 'ArrowRight' ? (index + 1) % count : undefined
    if (next === undefined) return
    event.preventDefault()
    tabs.current?.querySelectorAll('button')[next]?.focus()
  }

  return <>
    <div className="target-tabs" role="tablist" aria-label="部署目標" ref={tabs}
      {...(nativeFocus ? { focusgroup: 'tablist nomemory' } : {})}>
      {targetTabs.map(({ id, title, Icon }, index) => <button key={id} id={`${uid}-${id}-tab`} type="button" role="tab"
        aria-controls={`${uid}-${id}-panel`} aria-selected={id === active}
        tabIndex={nativeFocus ? undefined : id === active ? 0 : -1}
        {...(nativeFocus && id === active ? { focusgroupstart: '' } : {})}
        onClick={() => setActive(id)} onKeyDown={(event) => moveFocus(event, index)}>
        <Icon size={16} aria-hidden="true" />{title}
      </button>)}
    </div>
    {targetTabs.map(({ id }) => <div key={id} id={`${uid}-${id}-panel`} role="tabpanel"
      aria-labelledby={`${uid}-${id}-tab`} hidden={active !== id} tabIndex={active === id ? 0 : undefined}>
      {id === 'deployment' || id === active ? panels[id] : null}
    </div>)}
  </>
}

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

export function TargetDetails({ target, board, data, onSettings, renderVersion }: {
  target: DeploymentTarget
  board: BoardSummary
  data: DeploymentLines
  onSettings?: () => void
  renderVersion?: (runId: string, sha: string) => ReactNode
}) {
  const query = useQuery(queries.target(board.workspaceId, board.id, target.id))
  const heading = useId()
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

  const pending = query.isPending || (loadLegacy && legacyQuery.isPending)
  const error = loadLegacy ? legacyQuery.error : missing ? null : query.error
  const retry = loadLegacy ? legacyQuery.refetch : query.refetch
  const loadState = pending ? <Loading label={loadLegacy ? '讀取環境部署…' : '讀取部署目標…'} />
    : error || (query.isSuccess && !runtime) ? <LoadError
      error={error ?? new Error('實體目標已變更，請重新載入部署資訊。')} retry={() => void retry()} /> : null

  const deployment = <div className="section-stack target-details">
    <div className="button-row">
      {!loadLegacy ? <p className="target-environment">GitLab 環境 <code>{target.environment}</code></p> : null}
      {onSettings ? <button type="button" className="button" aria-haspopup="dialog" onClick={onSettings}>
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
  return <TargetTabs key={`${board.workspaceId}/${board.id}/${target.id}/${target.environment}`} deployment={deployment}
    artifacts={loadState ?? <TargetArtifactDownloads board={board} targetId={target.id} environment={target.environment} runs={artifactRuns} />}
    webhooks={<TargetWebhooks workspaceId={board.workspaceId} boardId={board.id} targetId={target.id} />} />
}
