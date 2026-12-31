import { BookMarked, Ellipsis } from 'lucide-react'
import { ExternalTicket, TicketSearch } from './TicketTools'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { memo, useRef, useState } from 'react'
import { Link } from 'react-router'
import { ApiError, isUnavailable } from './api'
import type { Cell, Column, Overview, OverviewRow, Target, Version } from './controlCenterContracts'
import { MatrixPagination, MatrixRefresh, MatrixTable, serviceName, SnapshotTime } from './ControlCenterMatrix'
import { overviewCellQuery, overviewQuery, snapshotIssue } from './controlCenterQueries'
import type { OverviewCellScope } from './controlCenterQueries'
import type { Workspace } from './contracts'
import { cardDetailUrl, boardUrl, runUrl, ticketUrl, useWorkspace, workspaceUrl } from './routes'
import { Dialog, Empty, LoadError, Loading, Notice, PipelineLink, Sha, Time } from './ui'
import { serverText, t, useLocale } from './i18n'

interface CellSelection {
  scope: OverviewCellScope
  service: string
  column: Column
  targets: Target[]
}

type OpenCell = (trigger: HTMLButtonElement, targets: Target[], targetId?: string) => void

export function ControlCenterHomePage() {
  const { workspace } = useWorkspace()
  return <WorkspaceOverview key={workspace.id} workspace={workspace} />
}

function WorkspaceOverview({ workspace }: { workspace: Workspace }) {
  const overview = useQuery(overviewQuery(workspace.id))
  const [selected, setSelected] = useState<CellSelection | null>(null)
  const cell = useInfiniteQuery(overviewCellQuery(workspace.id, selected?.scope ?? null))
  const warnings = useRef<HTMLHeadingElement>(null)
  const refresh = useRef<HTMLButtonElement>(null)
  const page = cell.data?.pages[0]
  const tickets = cell.data?.pages.flatMap(({ items }) => items) ?? []
  const resetMessage = snapshotIssue(cell.error)
  const scopeUnavailable = isUnavailable(cell.error)
  const resetOverview = Boolean(resetMessage || scopeUnavailable)
  const [checkingScope, setCheckingScope] = useState(false)
  const scopeChanged = cell.error instanceof ApiError && cell.error.code === 'snapshot_scope_changed'
  const data = overview.isError || scopeUnavailable || scopeChanged || checkingScope ? undefined : overview.data
  const environments = data?.columns.filter(({ kind }) => kind !== 'local').length ?? 0

  function closeCell() {
    setSelected(null)
    if (resetOverview) {
      refresh.current?.focus({ preventScroll: true })
      setCheckingScope(scopeUnavailable || scopeChanged)
      void overview.refetch().finally(() => setCheckingScope(false))
    }
  }

  return <section className="cc-page" aria-labelledby="cc-overview-title">
    <header className="ds-head">
      <h1 className="ds-title" id="cc-overview-title">{t('overview.environmentOverview')}</h1>
      <p className="ds-lead">{t('overview.checkEachServicesCurrentVersion')}</p>
    </header>

    <div className="cc-section-heading">
      <h2>{t('overview.currentVersionsByEnvironment')}</h2>
      <search aria-label={t('overview.searchAllTickets')}><TicketSearch workspaceId={workspace.id} /></search>
      <MatrixRefresh ref={refresh} busy={overview.isFetching} onClick={() => void overview.refetch()}>
        <span aria-live="polite">{overview.isFetching && data ? t('overview.updatingOverview') : t('overview.reloadOverview')}</span>
      </MatrixRefresh>
    </div>
    {overview.isFetching && !data ? <Loading label={t('overview.loadingEnvironmentOverview')} /> : null}
    {overview.isError ? <LoadError error={overview.error} /> : null}
    {data ? <>
      <div className="cc-sheet">
        <div className="cc-sheet-head">
          <div className="cc-summary">
            <span><b>{data.totals.boards}</b>{t('overview.serviceUnit', { count: data.totals.boards })}</span>
            <span><b>{data.totals.tickets}</b>{t('overview.ticketUnit', { count: data.totals.tickets })}</span>
            <span><b>{environments}</b>{t('overview.environmentUnit', { count: environments })}</span>
            {data.warnings.length ? <button className="cc-conflicts" type="button" onClick={() => {
              warnings.current?.focus({ preventScroll: true })
              warnings.current?.scrollIntoView({ block: 'start' })
            }}>{t('overview.mergeConflictCount', { count: data.warnings.length })}</button> : null}
          </div>
          <SnapshotTime asOf={data.asOf} reloadLabel={t('overview.reloadOverview')} />
        </div>
        {data.rows.length ? <OverviewTable data={data} workspaceId={workspace.id} select={setSelected} />
          : <Empty title={t('overview.noVisibleServicesInThis')}>
            {workspace.canManageGitLab !== false ? <Link to={`${workspaceUrl(workspace.id)}/boards/new`}>{t('overview.connectService')}</Link> : null}
          </Empty>}
      </div>
      <OverviewWarnings workspaceId={workspace.id} data={data} heading={warnings} />
    </> : null}

    {selected ? <Dialog title={t('overview.tickets', { service: selected.service, detail: selected.targets.length === 1
      ? targetName(selected.targets[0]) : selected.column.label })} onClose={closeCell}>
      <div className="cc-dialog">
        {resetOverview ? <Notice tone="warning">
          <p>{resetMessage ?? t('overview.thisTicketListIsUnavailable')}</p>
          <button className="button cc-control" type="button" autoFocus onClick={(event) => event.currentTarget.closest('dialog')?.close()}>
            {t('overview.getLatestOverview')}
          </button>
        </Notice> : <>
          {selected.targets.map((target) => <TargetEvidence key={target.targetId} target={target}
            workspaceId={workspace.id} boardId={selected.scope.boardId} />)}
          {cell.isPending ? <Loading label={t('overview.loadingTickets')} /> : null}
          {cell.error instanceof ApiError && cell.error.code === 'evidence_unavailable'
            ? <Notice tone="warning">{t('overview.ticketsInThisScopeAre')}</Notice>
            : cell.isError ? <LoadError error={cell.error}
              retry={() => void (page ? cell.fetchNextPage({ cancelRefetch: false }) : cell.refetch())} /> : null}
          {page ? <>
            {tickets.length ? <ul className="cc-dialog-tickets">
              {tickets.map(({ ticketKey, title, externalUrl }) => <li key={ticketKey}>
                <Link to={ticketUrl(workspace.id, ticketKey)}><code>{ticketKey}</code>{title ? <span>{title}</span> : null}</Link>
                <ExternalTicket url={externalUrl} ticketKey={ticketKey} />
              </li>)}
            </ul> : <p className="muted">{t('overview.noTicketsInThisScope')}</p>}
            {cell.hasNextPage || tickets.length > page.items.length
              ? <MatrixPagination shown={tickets.length} total={page.totalTickets} noun={t('overview.tickets2')}
                hasNext={cell.hasNextPage} busy={cell.isFetching} onNext={() => void cell.fetchNextPage({ cancelRefetch: false })} />
              : <p className="muted">{t('overview.ticketCountInTotal', { count: page.totalTickets })}</p>}
          </> : null}
        </>}
      </div>
    </Dialog> : null}
  </section>
}

// Loading another dialog page must not rebuild every cell in the workspace.
const OverviewTable = memo(function OverviewTable({ data, workspaceId, select }: {
  data: Overview
  workspaceId: string
  select: (selection: CellSelection) => void
}) {
  useLocale()
  return <MatrixTable label={t('overview.currentVersionsByEnvironment')} variant="overview" rowLabel={t('common.serviceBoard')} columns={data.columns}>
    {data.rows.map((row) => {
      const cells = new Map(row.cells.map((cell) => [cell.columnId, cell]))
      return <tr key={row.boardId}>
        <th scope="row">
          <Link className="cc-repo" to={boardUrl(workspaceId, row.boardId)}>
            <BookMarked size={20} aria-hidden="true" />
            <span>{serviceName(row)}<small>{row.repository.path || row.repository.projectId}</small></span>
          </Link>
        </th>
        {data.columns.map((column) => <OverviewCell key={column.id} workspaceId={workspaceId} row={row}
          column={column} cell={cells.get(column.id)}
          onOpen={(trigger, targets, targetId) => {
            trigger.focus({ preventScroll: true })
            select({
              scope: { boardId: row.boardId, columnId: column.id, targetId, snapshotId: data.snapshotId },
              service: serviceName(row), column, targets,
            })
          }} />)}
      </tr>
    })}
  </MatrixTable>
})

function OverviewCell({ workspaceId, row, column, cell, onOpen }: {
  workspaceId: string
  row: OverviewRow
  column: Column
  cell?: Cell
  onOpen: OpenCell
}) {
  if (!cell || cell.coverage === 'unconfigured') return <td className="cc-muted">{t('overview.notConfigured')}</td>
  const { targets, totalTickets } = cell
  return <td>
    <div className="cc-cell-heading">
      <div className="cc-target-list">
        {column.kind === 'local' ? <Link to={boardUrl(workspaceId, row.boardId)}>{t('overview.localDevelopment')}</Link>
          : targets.map((target) => <CellTarget key={target.targetId} workspaceId={workspaceId} row={row}
            target={target} showName={targets.length > 1 || column.kind === 'target'}
            onOpen={onOpen} />)}
      </div>
      {totalTickets !== null ? <span className="cc-count" title={t('overview.ticketCountInTotal', { count: totalTickets })}>{totalTickets}</span>
        : <span className="cc-count-unknown" title={t('overview.ticketTotalUnverified')}>—</span>}
    </div>
    {cell.coverage === 'partial' ? <small className="cc-evidence-pending">{t('overview.ticketsUnverified')}</small> : null}
    <div className="cc-ticket-preview">
      {cell.preview.slice(0, 5).map(({ ticketKey, title, externalUrl }) =>
        <span key={ticketKey}>
          <Link to={ticketUrl(workspaceId, ticketKey)} title={title}>{ticketKey}</Link>
          <ExternalTicket url={externalUrl} ticketKey={ticketKey} />
        </span>)}
      {totalTickets !== null && totalTickets > 5 ? <button className="cc-more" type="button" aria-label={t('overview.viewAllTicketCountFor', { serviceName: serviceName(row), label: column.label, count: totalTickets })}
        aria-haspopup="dialog" onClick={(event) => onOpen(event.currentTarget, targets, targets.length === 1 ? targets[0].targetId : undefined)}>
        <Ellipsis size={16} aria-hidden="true" />
      </button> : null}
    </div>
  </td>
}

const targetName = (target: Target) => serverText({ reason: target.name, reasonCode: target.nameCode }) || target.environment || target.targetId
const confirmedVersion = (target: Target) =>
  target.state === 'confirmed' || target.state === 'deploying' ? target.current : null
const versionName = (version: Version) => version.label || version.sha.slice(0, 12) || version.artifactId

function CellTarget({ workspaceId, row, target, showName, onOpen }: {
  workspaceId: string
  row: OverviewRow
  target: Target
  showName: boolean
  onOpen: OpenCell
}) {
  const current = confirmedVersion(target)
  const last = target.lastSuccessful
  const failure = target.latestFailure
  const href = (runId: string) => runUrl(workspaceId, row.boardId, runId)
  return <div className="cc-target">
    {showName ? <small title={target.environment}>{targetName(target)}</small> : null}
    {current ? <button type="button" className="cc-current" aria-haspopup="dialog"
      title={current.label ? `${current.label} · ${current.sha}` : current.sha}
      aria-label={t('overview.currentVersion', { serviceName: serviceName(row), targetName: targetName(target), versionName: versionName(current) })}
      onClick={(event) => onOpen(event.currentTarget, [target], target.targetId)}>
      <span>{versionName(current)}</span>
    </button> : null}
    {target.state === 'deploying' ? <span className="cc-evidence-pending">{t('common.deploying')}</span>
      : target.state === 'empty' ? <span className="cc-muted">{t('common.noDeployment')}</span>
      : current ? null : <span className="cc-evidence-pending">{t('common.unverified')}</span>}
    {last && last.operationId !== current?.operationId ? <small>
      {t('overview.lastSuccessful')}<Link to={href(last.runId)} title={last.sha}>{versionName(last)}</Link><br /><Time value={last.deployedAt} />
    </small> : null}
    {failure ? <small className="cc-failure">
      <Link to={href(failure.runId)} title={serverText(failure)}>
        {t('overview.latest', { detail: failure.status === 'ci_failed' ? t('overview.ciFailure') : t('overview.deploymentFailure') })}
      </Link>
    </small> : null}
  </div>
}

function TargetEvidence({ target, workspaceId, boardId }: { target: Target; workspaceId: string; boardId: string }) {
  const current = confirmedVersion(target)
  if (!current) return null
  return <details className="cc-version-evidence">
    <summary>{t('overview.versionEvidenceFor', { targetName: targetName(target) })}<code>{versionName(current)}</code></summary>
    <dl>
      <div><dt>{t('overview.physicalEnvironment')}</dt><dd>{target.environment}</dd></div>
      <div><dt>SHA</dt><dd><Sha value={current.sha} full /></dd></div>
      <div><dt>{t('common.build')}</dt><dd><Link to={runUrl(workspaceId, boardId, current.runId)}>{t('common.viewBuild')}</Link></dd></div>
      <div><dt>{t('common.deployedAt')}</dt><dd><Time value={current.deployedAt} /></dd></div>
      {current.pipeline?.id ? <div><dt>Pipeline</dt><dd><PipelineLink pipeline={current.pipeline} /></dd></div> : null}
      {current.deploymentId ? <div><dt>{t('overview.deploymentId')}</dt><dd><code>{current.deploymentId}</code></dd></div> : null}
      {current.artifactId ? <div><dt>{t('overview.artifactId')}</dt><dd><code>{current.artifactId}</code></dd></div> : null}
      {current.operationId ? <div><dt>{t('overview.operationId')}</dt><dd><code>{current.operationId}</code></dd></div> : null}
    </dl>
  </details>
}

const OverviewWarnings = memo(function OverviewWarnings({ workspaceId, data, heading }: {
  workspaceId: string
  data: Overview
  heading: React.Ref<HTMLHeadingElement>
}) {
  useLocale()
  const rows = new Map(data.rows.map((row) => [row.boardId, row]))
  const warnings = data.warnings.filter(({ boardId }) => rows.has(boardId))
  return <section className="cc-warnings" aria-labelledby="cc-warnings-title">
    <h2 ref={heading} tabIndex={-1} id="cc-warnings-title">{t('overview.needsAttention')}</h2>
    {warnings.length ? <ul>{warnings.map((warning) => {
      const row = rows.get(warning.boardId)!
      const branch = warning.branchRef.replace(/^refs\/heads\//, '')
      const previewTicket = row.cells.flatMap(({ preview }) => preview).find((ticket) => ticket.ticketKey === warning.ticketKey)
      const title = warning.title || previewTicket?.title
      const target = row.cells.flatMap(({ targets }) => targets).find(({ targetId }) => targetId === warning.targetId)
      const stage = target ? targetName(target) : warning.stageId
      return <li key={`${warning.boardId}:${warning.runId}:${warning.stepOrdinal}`} className="cc-warning">
        <strong>{t('overview.mergeConflict')}</strong>
        <div className="cc-warning-text">
          <p><code>{warning.ticketKey || branch}</code>{title ? ` · ${title}` : null}
            <ExternalTicket url={warning.externalUrl || previewTicket?.externalUrl} ticketKey={warning.ticketKey} /></p>
          <small>{serviceName(row)}{stage ? t('overview.stageSuffix', { stage }) : null}
            {warning.ticketKey ? <> · <code>{branch}</code></> : null}</small>
        </div>
        <div className="cc-warning-links">
          {warning.cardId ? <Link to={cardDetailUrl(workspaceId, warning.boardId, warning.cardId)}>{t('overview.viewConflictingCard')}</Link> : null}
          <Link to={runUrl(workspaceId, warning.boardId, warning.runId)}>{t('common.viewBuild')}</Link>
        </div>
      </li>
    })}</ul> : <p>{t('overview.noOpenMergeConflicts')}</p>}
  </section>
})
