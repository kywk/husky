import { ExternalTicket, TicketSearch } from './TicketTools'
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, memo, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router'
import { isUnavailable } from './api'
import type { BranchProgress, Column, Service, ServiceProgress, TicketRow } from './controlCenterContracts'
import { MatrixPagination, MatrixRefresh, MatrixTable, serviceName, SnapshotTime } from './ControlCenterMatrix'
import { snapshotIssue, ticketIndexQuery } from './controlCenterQueries'
import { placementsByColumn } from './ticketPlacements'
import type { Placement } from './ticketPlacements'
import { cardDetailUrl, ticketUrl, useWorkspace } from './routes'
import { Empty, LoadError, Loading, Notice } from './ui'
import { t, useLocale } from './i18n'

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
  const hasIssue = Boolean(issue)
  const refresh = useRef<HTMLButtonElement>(null)
  const pages = issue || isUnavailable(query.error) ? undefined : query.data?.pages
  const first = pages?.[0]
  const environments = first?.columns.filter(({ kind }) => kind !== 'local').length ?? 0
  const rows = useMemo(() => pages?.flatMap(({ items }) => items) ?? [], [pages])
  const next = () => void query.fetchNextPage({ cancelRefetch: false })
  const reload = () => void client.resetQueries({ queryKey: options.queryKey, exact: true })

  useEffect(() => {
    if (hasIssue) refresh.current?.focus({ preventScroll: true })
  }, [hasIssue])

  return <section className="cc-page" aria-labelledby="cc-progress-title">
    <header className="ds-head">
      <h1 className="ds-title" id="cc-progress-title">{t('overview.crossServiceProgress')}</h1>
      <search className="ds-actions" aria-label={t('overview.searchAllTickets')}><TicketSearch workspaceId={workspaceId} /></search>
      <p className="ds-lead">{t('overview.eachServiceIsMarkedAt')}</p>
    </header>
    <div className="cc-sheet">
      <div className="cc-summary cc-progress-summary">
        {first ? <>
          <span><b>{services}</b>{t('overview.serviceUnit', { count: services })}</span>
          <span role="status"><b>{first.totalTickets}</b>{t('overview.ticketUnit', { count: first.totalTickets })}</span>
          <span><b>{environments}</b>{t('overview.environmentUnit', { count: environments })}</span>
        </> : null}
        <div className="cc-progress-controls">
          {first ? <SnapshotTime asOf={first.asOf} reloadLabel={t('overview.reloadTickets')} /> : null}
          <label className="cc-filter">
            <input type="checkbox" checked={differentOnly} onChange={(event) => setDifferentOnly(event.target.checked)} />
            {t('overview.onlyShowDifferences')}
          </label>
          <MatrixRefresh ref={refresh} busy={query.isFetching} onClick={reload}>{t('overview.reloadTickets')}</MatrixRefresh>
        </div>
      </div>
      {query.isPending ? <Loading label={t('overview.loadingCrossServiceProgress')} /> : null}
      {issue ? <Notice tone="warning">{issue}</Notice>
        : query.isError ? <LoadError error={query.error} retry={first ? next : undefined} /> : null}
      {first ? rows.length ? <MatrixTable label={t('overview.crossServiceProgressMatrix')} variant="progress" rowLabel={t('overview.ticket2')} columns={first.columns}>
        {rows.map((row) => <ProgressRow key={row.ticketKey} row={row} columns={first.columns} workspaceId={workspaceId} />)}
      </MatrixTable> : <Empty title={differentOnly ? t('overview.noTicketsWithDifferentProgress') : t('overview.noTicketsInThisWorkspace')} /> : null}
      {first && (query.hasNextPage || rows.length > first.items.length)
        ? <MatrixPagination shown={rows.length} total={first.totalTickets} noun={t('overview.tickets3')}
          hasNext={query.hasNextPage} busy={query.isFetching} onNext={next} />
        : null}
    </div>
  </section>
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
  useLocale()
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
      <small>{t('overview.branchCount', { count: branches.length })}</small>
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
      {unknown ? <span className="cc-evidence-pending">{t('overview.unverified', { unknown })}</span> : null}
      {history ? <span>{t('overview.pastBranches', { history })}</span> : null}
    </summary>
    <ul className="cc-branch-links">
      {entries.map(({ service, branch }) => <li key={JSON.stringify([service.boardId, branch.cardId || branch.branchRef])}>
        <small>{serviceName(service)} · {branch.state === 'unknown' ? t('common.unverified') : t('overview.notInCurrentVersion')}</small>
        <Link to={branchUrl(scope, service, branch)} title={branch.branchRef}><code>{branchName(branch)}</code></Link>
      </li>)}
    </ul>
  </details>
}
