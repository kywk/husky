import { ExternalTicket, TicketSearch } from './TicketTools'
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, memo, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router'
import { isUnavailable } from './api'
import type { BranchProgress, Column, Service, ServiceProgress, TicketRow } from './controlCenterContracts'
import { MatrixPagination, MatrixRefresh, MatrixTable, serviceName, SnapshotTime } from './ControlCenterMatrix'
import { snapshotIssue, ticketIndexQuery } from './controlCenterQueries'
import { cardDetailUrl, ticketUrl, useWorkspace } from './routes'
import { Empty, LoadError, Loading, Notice } from './ui'

export function CrossServiceProgressPage() {
  const { workspace, boards } = useWorkspace()
  const tones = useMemo(() => new Map(boards.map(({ id }, index) => [id, index % 3])), [boards])
  return <ServiceTones value={tones}><WorkspaceProgress key={workspace.id} workspaceId={workspace.id} services={boards.length} /></ServiceTones>
}

// 同一服務在每一列使用相同底色，依工作區的服務順序輪替。
const ServiceTones = createContext<ReadonlyMap<string, number>>(new Map())

function WorkspaceProgress({ workspaceId, services }: { workspaceId: string; services: number }) {
  const [differentOnly, setDifferentOnly] = useState(false)
  const client = useQueryClient()
  const options = ticketIndexQuery(workspaceId, differentOnly)
  const query = useInfiniteQuery(options)
  const issue = snapshotIssue(query.error)
  const refresh = useRef<HTMLButtonElement>(null)
  const pages = issue || isUnavailable(query.error) ? undefined : query.data?.pages
  const first = pages?.[0]
  const rows = useMemo(() => pages?.flatMap(({ items }) => items) ?? [], [pages])
  const next = () => void query.fetchNextPage({ cancelRefetch: false })
  const reload = () => void client.resetQueries({ queryKey: options.queryKey, exact: true })

  useEffect(() => {
    if (issue) refresh.current?.focus({ preventScroll: true })
  }, [issue])

  return <section className="cc-page" aria-labelledby="cc-progress-title">
    <header className="cc-intro cc-progress-intro">
      <div>
        <h1 id="cc-progress-title">跨服務開發進度</h1>
        <p>每個服務標在目前已部署的最高環境，點選服務可查看工單細節。</p>
      </div>
      <search aria-label="全域工單搜尋"><TicketSearch workspaceId={workspaceId} /></search>
    </header>
    <div className="cc-sheet">
      <div className="cc-summary cc-progress-summary">
        {first ? <>
          <span><b>{services}</b> 個服務</span>
          <span role="status"><b>{first.totalTickets}</b> 張主單</span>
          <span><b>{first.columns.filter(({ kind }) => kind !== 'local').length}</b> 個環境</span>
        </> : null}
        <div className="cc-progress-controls">
          {first ? <SnapshotTime asOf={first.asOf} reloadLabel="重新載入主單" /> : null}
          <label className="cc-filter">
            <input type="checkbox" checked={differentOnly} onChange={(event) => setDifferentOnly(event.target.checked)} />
            只看進度不同
          </label>
          <MatrixRefresh ref={refresh} busy={query.isFetching} onClick={reload}>重新載入主單</MatrixRefresh>
        </div>
      </div>
      {query.isPending ? <Loading label="讀取跨服務開發進度…" /> : null}
      {issue ? <Notice tone="warning">{issue}</Notice>
        : query.isError ? <LoadError error={query.error} retry={first ? next : undefined} /> : null}
      {first ? rows.length ? <MatrixTable label="跨服務開發進度矩陣" variant="progress" rowLabel="主單號／工單" columns={first.columns}>
        {rows.map((row) => <ProgressRow key={row.ticketKey} row={row} columns={first.columns} workspaceId={workspaceId} />)}
      </MatrixTable> : <Empty title={differentOnly ? '目前沒有進度不同的主單' : '此工作區尚無主單'} /> : null}
      {first && (query.hasNextPage || rows.length > first.items.length)
        ? <MatrixPagination shown={rows.length} total={first.totalTickets} noun="主單"
          hasNext={query.hasNextPage} busy={query.isFetching} onNext={next} />
        : null}
    </div>
  </section>
}

interface Placement {
  service: Service
  targetId?: string
  branches: BranchProgress[]
  parallel: boolean
}

function placementsByColumn(services: ServiceProgress[]) {
  const columns = new Map<string, Placement[]>()
  for (const service of services) {
    const slots = new Map<string, Map<string | undefined, BranchProgress[]>>()
    for (const branch of service.branches) {
      for (const { columnId, targetId } of branch.positions) {
        const targets = slots.get(columnId) ?? new Map<string | undefined, BranchProgress[]>()
        const branches = targets.get(targetId) ?? []
        branches.push(branch)
        targets.set(targetId, branches)
        slots.set(columnId, targets)
      }
    }
    for (const [columnId, targets] of slots) {
      const placements = columns.get(columnId) ?? []
      for (const [targetId, branches] of targets) {
        placements.push({ service, targetId, branches, parallel: targets.size > 1 })
      }
      columns.set(columnId, placements)
    }
  }
  return columns
}

interface TicketScope {
  workspaceId: string
  ticketKey: string
}

const branchName = (branch: BranchProgress) => branch.branchRef.replace(/^refs\/heads\//, '')

function branchUrl({ workspaceId, ticketKey }: TicketScope, service: Service, branch: BranchProgress) {
  return branch.cardId ? cardDetailUrl(workspaceId, service.boardId, branch.cardId) : ticketUrl(workspaceId, ticketKey)
}

const ProgressRow = memo(function ProgressRow({ row, columns, workspaceId }: { row: TicketRow; columns: Column[]; workspaceId: string }) {
  const placements = placementsByColumn(row.services)
  const scope = { workspaceId, ticketKey: row.ticketKey }
  return <tr>
    <th scope="row">
      <Link to={ticketUrl(workspaceId, row.ticketKey)}><code>{row.ticketKey}</code></Link>
      <ExternalTicket url={row.externalUrl} ticketKey={row.ticketKey} />
      {row.title ? <strong className="cc-ticket-title">{row.title}</strong> : null}
      <OtherBranches services={row.services} scope={scope} />
    </th>
    {columns.map((column) => {
      const slots = placements.get(column.id) ?? []
      return <td key={column.id}>
        {slots.length ? <div className="cc-slot-list">
          {slots.map((slot) => <ProgressService key={JSON.stringify([slot.service.boardId, slot.targetId])}
            slot={slot} scope={scope} />)}
        </div> : <span className="cc-muted">—</span>}
      </td>
    })}
  </tr>
})

function ProgressService({ slot, scope }: { slot: Placement; scope: TicketScope }) {
  const { service, targetId, branches } = slot
  const tone = useContext(ServiceTones).get(service.boardId) ?? 0
  const label = serviceName(service)
  const repo = service.repository.path || service.repository.projectId
  const target = slot.parallel && targetId ? <small>{targetId}</small> : null
  if (branches.length === 1) {
    return <Link className="cc-service-chip" data-tone={tone} to={branchUrl(scope, service, branches[0])}
      title={`${repo} · ${branchName(branches[0])}`}>{label}{target ? <> {target}</> : null}</Link>
  }
  return <details className="cc-service-branches">
    <summary className="cc-service-chip" data-tone={tone} title={repo}>{label}{target ? <> {target}</> : null}{' '}
      <small>{branches.length} 個分支</small>
    </summary>
    <ul className="cc-branch-links">
      {branches.map((branch) => <li key={branch.cardId || branch.branchRef}>
        <Link to={branchUrl(scope, service, branch)} title={branch.branchRef}><code>{branchName(branch)}</code></Link>
      </li>)}
    </ul>
  </details>
}

function OtherBranches({ services, scope }: { services: ServiceProgress[]; scope: TicketScope }) {
  const entries = services.flatMap((service) => service.branches
    .filter((branch) => !branch.positions.length)
    .map((branch) => ({ service, branch })))
  if (!entries.length) return null
  const unknown = entries.filter(({ branch }) => branch.state === 'unknown').length
  const history = entries.length - unknown
  return <details className="cc-other-branches">
    <summary>
      {unknown ? <span className="cc-evidence-pending">待核對 {unknown}</span> : null}
      {history ? <span>歷史分支 {history}</span> : null}
    </summary>
    <ul className="cc-branch-links">
      {entries.map(({ service, branch }) => <li key={JSON.stringify([service.boardId, branch.cardId || branch.branchRef])}>
        <small>{serviceName(service)} · {branch.state === 'unknown' ? '待核對' : '未在現行版本'}</small>
        <Link to={branchUrl(scope, service, branch)} title={branch.branchRef}><code>{branchName(branch)}</code></Link>
      </li>)}
    </ul>
  </details>
}
