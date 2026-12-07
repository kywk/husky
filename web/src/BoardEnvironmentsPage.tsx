import { useQuery } from '@tanstack/react-query'
import { ChevronRight, Server } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'
import type { BoardSummary } from './contracts'
import { DeploymentVersionTickets } from './DeploymentVersionTickets'
import { batchScope } from './lineBoard'
import { queries } from './queries'
import { RollbackEntry } from './RollbackNotices'
import { boardUrl, runUrl, useBoardSummary } from './routes'
import { TargetDetails } from './TargetPanel'
import { TargetSettingsDialog } from './TargetSettingsDialog'
import { Empty, HotfixBadge, LoadError, Loading, Notice, PipelineLink, Sha, Time } from './ui'
import './board-environments.css'

const legacyProduction = '@legacy-prod'
const localTracking = 'LOCAL'

export function BoardEnvironmentsPage() {
  const board = useBoardSummary()
  const [search, setSearch] = useSearchParams()
  const [editingId, setEditingId] = useState<string>()
  const targetId = search.get('target') ?? ''
  const lines = useQuery(queries.lines(board.workspaceId, board.id))
  const base = boardUrl(board.workspaceId, board.id)
  const data = lines.data
  const unboundProduction = data?.lines.some(({ stages }) => stages.some(({ kind, targetId }) => kind === 'release' && !targetId))
  const showProduction = unboundProduction || targetId === legacyProduction
  const target = data?.targets.find(({ id }) => id === targetId)
  const isLocal = targetId === localTracking
  const missingTarget = Boolean(targetId && !target && targetId !== legacyProduction && !isLocal)
  const editingTarget = !targetId || targetId === editingId ? data?.targets.find(({ id }) => id === editingId) : undefined
  const batches = (targetId: string, stage: 'stageId' | 'releaseStageId') => data?.releaseBatches.filter((batch) => {
    const scope = batchScope(batch)
    const line = data.lines.find(({ id }) => id === scope.lineId)
    return line?.stages.find(({ id }) => id === scope[stage])?.targetId === targetId
  }) ?? []

  function selectTarget(value: string) {
    setEditingId(undefined)
    const next = new URLSearchParams(search)
    if (value) next.set('target', value)
    else next.delete('target')
    setSearch(next)
  }

  return <section className="page-stack board-environments" aria-labelledby="environments-heading">
    <div className="section-heading">
      <h2 id="environments-heading">環境部署</h2>
      <div className="button-row">
        <RollbackEntry workspaceId={board.workspaceId} boardId={board.id} />
        <Link className="button" to={`${base}/archives`}>查看發版封存</Link>
      </div>
    </div>
    {lines.isPending ? <Loading label="讀取部署目標…" /> : null}
    {lines.isError ? <LoadError error={lines.error} retry={() => void lines.refetch()} /> : null}
    {data && !lines.isError ? <>
      <label className="environment-filter">部署目標
        <select value={targetId} onChange={(event) => selectTarget(event.target.value)}>
          <option value="">所有目標</option>
          <option value={localTracking}>LOCAL</option>
          {missingTarget ? <option value={targetId} disabled>找不到指定的部署目標</option> : null}
          {data.targets.map((target) => <option key={target.id} value={target.id}>
            {target.name === target.environment ? target.name : `${target.name} · ${target.environment}`}
          </option>)}
          {showProduction ? <option value={legacyProduction}>正式發版紀錄</option> : null}
        </select>
      </label>
      {missingTarget ? <Notice tone="warning">找不到指定的部署目標。請選取目前可用的目標。</Notice> : null}
      {!data.targets.length && !showProduction && !targetId ? <Empty title="尚無實體部署目標">
        從發佈線設定新增目標，或查看既有的發版封存。
      </Empty> : null}
      {isLocal ? <Empty title="LOCAL 分支追蹤">
        <p>工單留在 LOCAL 待安排。異動會更新看板上的規劃。</p>
        <Link to={base}>回到服務看板</Link>
      </Empty> : null}
      {(targetId ? target ? [target] : [] : data.targets).map((item) => {
        const releaseGroups = [
          { title: '驗收批次', items: batches(item.id, 'stageId') },
          { title: '正式發版批次', items: batches(item.id, 'releaseStageId') },
        ]
        return <TargetRecord key={item.id + (targetId ? '/selected' : '')} title={item.name} environment={item.environment} initiallyOpen={Boolean(targetId)}>
          <TargetDetails board={board} target={item} data={data} onSettings={() => setEditingId(item.id)}
            renderVersion={(runId, sha) => <DeploymentVersionTickets key={`${runId}/${sha}`} board={board} runId={runId} sha={sha} />} />
          {releaseGroups.map(({ title, items }) => items.length ? <section className="section-stack" key={title}>
            <h3>{title}</h3>
            <ul className="release-batch-links">{items.map((batch) => <li key={batch.id}>
              <Link to={`${base}/releases/${encodeURIComponent(batch.id)}`}>release/{batch.releaseKey}</Link>
              {batch.priority === 'hotfix' ? <> <HotfixBadge /></> : null}
            </li>)}</ul>
          </section> : null)}
        </TargetRecord>
      })}
      {showProduction && (!targetId || targetId === legacyProduction) ? <TargetRecord
        key={targetId || 'production'} title="正式發版紀錄" initiallyOpen={targetId === legacyProduction}>
        <ProductionArchive board={board} />
      </TargetRecord> : null}
    </> : null}
    {data && editingTarget ? <TargetSettingsDialog key={editingTarget.id} board={board} data={data}
      target={editingTarget} onClose={() => setEditingId(undefined)} /> : null}
  </section>
}

function TargetRecord({ title, environment, initiallyOpen, children }: {
  title: string
  environment?: string
  initiallyOpen: boolean
  children: ReactNode
}) {
  const [open, setOpen] = useState(initiallyOpen)
  return <details className="surface environment-record" open={open} onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary>
      <Server size={18} aria-hidden="true" /><strong>{title}</strong>
      {environment && environment !== title ? <code>{environment}</code> : null}
      <ChevronRight className="environment-chevron" size={18} aria-hidden="true" />
    </summary>
    {open ? <div className="environment-record-body section-stack">{children}</div> : null}
  </details>
}

function ProductionArchive({ board }: { board: BoardSummary }) {
  const list = useQuery(queries.archivePage(board.workspaceId, board.id, ''))
  const id = list.isSuccess ? list.data.items[0]?.id : undefined
  const detail = useQuery({ ...queries.archive(board.workspaceId, board.id, id ?? ''), enabled: Boolean(id) })
  if (list.isPending || (id && detail.isPending)) return <Loading label="讀取最近發版封存…" />
  if (list.isError) return <LoadError error={list.error} retry={() => void list.refetch()} />
  if (detail.isError) return <LoadError error={detail.error} retry={() => void detail.refetch()} />
  const archive = detail.data
  if (!archive) return <p className="muted">尚無發版封存。</p>
  const deployment = archive.productionDeployment
  return <div className="section-stack">
    <h3>最近發版封存 · release/{archive.releaseKey}</h3>
    {deployment ? <dl className="facts">
      <div><dt>GitLab 環境</dt><dd>{deployment.environment}</dd></div>
      <div><dt>組版</dt><dd><Link to={runUrl(board.workspaceId, board.id, archive.runId)}>#{archive.runId}</Link></dd></div>
      <div><dt>版本 SHA</dt><dd><Sha value={deployment.sha} full /></dd></div>
      <div><dt>部署時間</dt><dd><Time value={deployment.deployedAt} /></dd></div>
      <div><dt>產物</dt><dd><code>{deployment.artifactId}</code></dd></div>
      <div><dt>CI/CD</dt><dd><PipelineLink pipeline={deployment.pipeline} /></dd></div>
    </dl> : <p className="muted">這筆封存沒有正式環境的部署證據。</p>}
    <Link to={`${boardUrl(board.workspaceId, board.id)}/archives?${new URLSearchParams({ archive: archive.id })}`}>
      查看封存工單與發版證據
    </Link>
  </div>
}
