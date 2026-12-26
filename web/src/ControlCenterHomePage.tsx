import { BookMarked } from 'lucide-react'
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

interface CellSelection {
  scope: OverviewCellScope
  service: string
  column: Column
  targets: Target[]
}

type OpenCell = (trigger: HTMLButtonElement, targets: Target[], targetId?: string) => void

export function ControlCenterHomePage({ logoSrc }: { logoSrc: string }) {
  const { workspace } = useWorkspace()
  return <WorkspaceOverview key={workspace.id} workspace={workspace} logoSrc={logoSrc} />
}

function WorkspaceOverview({ workspace, logoSrc }: { workspace: Workspace; logoSrc: string }) {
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

  function closeCell() {
    setSelected(null)
    if (resetOverview) {
      refresh.current?.focus({ preventScroll: true })
      setCheckingScope(scopeUnavailable || scopeChanged)
      void overview.refetch().finally(() => setCheckingScope(false))
    }
  }

  return <section className="cc-page" aria-labelledby="cc-overview-title">
    <header className="cc-intro cc-home-intro">
      <div>
        <h1 id="cc-overview-title">環境部署總覽</h1>
        <p>依部署證據核對各服務的現行版本與工單。</p>
      </div>
      <img src={logoSrc} width={1014} height={872} alt="" />
    </header>

    <div className="cc-section-heading">
      <h2>各環境現行版本</h2>
      <search aria-label="全域工單搜尋"><TicketSearch workspaceId={workspace.id} /></search>
      <MatrixRefresh ref={refresh} busy={overview.isFetching} onClick={() => void overview.refetch()}>
        <span aria-live="polite">{overview.isFetching && data ? '總覽更新中…' : '重新載入總覽'}</span>
      </MatrixRefresh>
    </div>
    {overview.isFetching && !data ? <Loading label="讀取環境部署總覽…" /> : null}
    {overview.isError ? <LoadError error={overview.error} /> : null}
    {data ? <>
      <div className="cc-sheet">
        <div className="cc-sheet-head">
          <div className="cc-summary">
            <span><b>{data.totals.boards}</b> 個服務</span>
            <span><b>{data.totals.tickets}</b> 張主單</span>
            <span><b>{data.columns.filter(({ kind }) => kind !== 'local').length}</b> 個環境</span>
            {data.warnings.length ? <button className="cc-conflicts" type="button" onClick={() => {
              warnings.current?.focus({ preventScroll: true })
              warnings.current?.scrollIntoView({ block: 'start' })
            }}>合併衝突 {data.warnings.length} 筆</button> : null}
          </div>
          <SnapshotTime asOf={data.asOf} reloadLabel="重新載入總覽" />
        </div>
        {data.rows.length ? <OverviewTable data={data} workspaceId={workspace.id} select={setSelected} />
          : <Empty title="此工作區尚無可見的服務">
            {workspace.canManageGitLab !== false ? <Link to={`${workspaceUrl(workspace.id)}/boards/new`}>接入服務</Link> : null}
          </Empty>}
      </div>
      <OverviewWarnings workspaceId={workspace.id} data={data} heading={warnings} />
    </> : null}

    {selected ? <Dialog title={`${selected.service} ／ ${selected.targets.length === 1
      ? targetName(selected.targets[0]) : selected.column.label} 工單`} onClose={closeCell}>
      <div className="cc-dialog">
        {resetOverview ? <Notice tone="warning">
          <p>{resetMessage ?? '目前無法存取這份工單清單。請重新載入資料。'}</p>
          <button className="button cc-control" type="button" autoFocus onClick={(event) => event.currentTarget.closest('dialog')?.close()}>
            取得最新總覽
          </button>
        </Notice> : <>
          {selected.targets.map((target) => <TargetEvidence key={target.targetId} target={target}
            workspaceId={workspace.id} boardId={selected.scope.boardId} />)}
          {cell.isPending ? <Loading label="讀取工單清單…" /> : null}
          {cell.error instanceof ApiError && cell.error.code === 'evidence_unavailable'
            ? <Notice tone="warning">此範圍的工單成員待核對。</Notice>
            : cell.isError ? <LoadError error={cell.error}
              retry={() => void (page ? cell.fetchNextPage({ cancelRefetch: false }) : cell.refetch())} /> : null}
          {page ? <>
            {tickets.length ? <ul className="cc-dialog-tickets">
              {tickets.map(({ ticketKey, title, externalUrl }) => <li key={ticketKey}>
                <Link to={ticketUrl(workspace.id, ticketKey)}><code>{ticketKey}</code>{title ? <span>{title}</span> : null}</Link>
                <ExternalTicket url={externalUrl} ticketKey={ticketKey} />
              </li>)}
            </ul> : <p className="muted">此範圍沒有工單。</p>}
            {cell.hasNextPage || tickets.length > page.items.length
              ? <MatrixPagination shown={tickets.length} total={page.totalTickets} noun="工單"
                hasNext={cell.hasNextPage} busy={cell.isFetching} onNext={() => void cell.fetchNextPage({ cancelRefetch: false })} />
              : <p className="muted">共 {page.totalTickets} 張主單</p>}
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
  return <MatrixTable label="各環境現行版本" variant="overview" rowLabel="服務看板" columns={data.columns}>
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
  if (!cell || cell.coverage === 'unconfigured') return <td className="cc-muted">未配置</td>
  const { targets, totalTickets } = cell
  const moreLabel = `查看 ${serviceName(row)} ${column.label} 全部 ${totalTickets} 張工單`
  return <td>
    <div className="cc-cell-heading">
      <div className="cc-target-list">
        {column.kind === 'local' ? <Link to={boardUrl(workspaceId, row.boardId)}>本機開發</Link>
          : targets.map((target) => <CellTarget key={target.targetId} workspaceId={workspaceId} row={row}
            target={target} showName={targets.length > 1 || column.kind === 'target'}
            onOpen={onOpen} />)}
      </div>
      {totalTickets !== null ? <span className="cc-count" title={`共 ${totalTickets} 張主單`}>{totalTickets}</span>
        : <span className="cc-count-unknown" title="主單總數待核對">—</span>}
    </div>
    {cell.coverage === 'partial' ? <small className="cc-evidence-pending">工單成員待核對</small> : null}
    <div className="cc-ticket-preview">
      {cell.preview.slice(0, 5).map(({ ticketKey, title, externalUrl }) =>
        <span key={ticketKey}>
          <Link to={ticketUrl(workspaceId, ticketKey)} title={title}>{ticketKey}</Link>
          <ExternalTicket url={externalUrl} ticketKey={ticketKey} />
        </span>)}
      {totalTickets !== null && totalTickets > 5 ? <button className="cc-more" type="button" aria-label={moreLabel}
        aria-haspopup="dialog" onClick={(event) => onOpen(event.currentTarget, targets, targets.length === 1 ? targets[0].targetId : undefined)}>
        …
      </button> : null}
    </div>
  </td>
}

const targetName = (target: Target) => target.name || target.environment || target.targetId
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
      aria-label={`${serviceName(row)} ${targetName(target)} 現行版本 ${versionName(current)}`}
      onClick={(event) => onOpen(event.currentTarget, [target], target.targetId)}>
      <span>{versionName(current)}</span>
    </button> : null}
    {target.state === 'deploying' ? <span className="cc-evidence-pending">部署中</span>
      : target.state === 'empty' ? <span className="cc-muted">尚無部署</span>
      : current ? null : <span className="cc-evidence-pending">待核對</span>}
    {last && last.operationId !== current?.operationId ? <small>
      最近成功 <Link to={href(last.runId)} title={last.sha}>{versionName(last)}</Link><br /><Time value={last.deployedAt} />
    </small> : null}
    {failure ? <small className="cc-failure">
      <Link to={href(failure.runId)} title={failure.reason}>
        最近{failure.status === 'ci_failed' ? ' CI 失敗' : '部署失敗'}
      </Link>
    </small> : null}
  </div>
}

function TargetEvidence({ target, workspaceId, boardId }: { target: Target; workspaceId: string; boardId: string }) {
  const current = confirmedVersion(target)
  if (!current) return null
  return <details className="cc-version-evidence">
    <summary>{targetName(target)} 版本證據 <code>{versionName(current)}</code></summary>
    <dl>
      <div><dt>實體環境</dt><dd>{target.environment}</dd></div>
      <div><dt>SHA</dt><dd><Sha value={current.sha} full /></dd></div>
      <div><dt>組版</dt><dd><Link to={runUrl(workspaceId, boardId, current.runId)}>查看組版</Link></dd></div>
      <div><dt>部署時間</dt><dd><Time value={current.deployedAt} /></dd></div>
      {current.pipeline?.id ? <div><dt>Pipeline</dt><dd><PipelineLink pipeline={current.pipeline} /></dd></div> : null}
      {current.deploymentId ? <div><dt>部署識別碼</dt><dd><code>{current.deploymentId}</code></dd></div> : null}
      {current.artifactId ? <div><dt>產物識別碼</dt><dd><code>{current.artifactId}</code></dd></div> : null}
      {current.operationId ? <div><dt>操作識別碼</dt><dd><code>{current.operationId}</code></dd></div> : null}
    </dl>
  </details>
}

const OverviewWarnings = memo(function OverviewWarnings({ workspaceId, data, heading }: {
  workspaceId: string
  data: Overview
  heading: React.Ref<HTMLHeadingElement>
}) {
  const rows = new Map(data.rows.map((row) => [row.boardId, row]))
  const warnings = data.warnings.filter(({ boardId }) => rows.has(boardId))
  return <section className="cc-warnings" aria-labelledby="cc-warnings-title">
    <h2 ref={heading} tabIndex={-1} id="cc-warnings-title">需要協作</h2>
    {warnings.length ? <ul>{warnings.map((warning) => {
      const row = rows.get(warning.boardId)!
      const branch = warning.branchRef.replace(/^refs\/heads\//, '')
      const previewTicket = row.cells.flatMap(({ preview }) => preview).find((ticket) => ticket.ticketKey === warning.ticketKey)
      const title = warning.title || previewTicket?.title
      const target = row.cells.flatMap(({ targets }) => targets).find(({ targetId }) => targetId === warning.targetId)
      const stage = target ? targetName(target) : warning.stageId
      return <li key={`${warning.boardId}:${warning.runId}:${warning.stepOrdinal}`} className="cc-warning">
        <strong>合併衝突</strong>
        <div className="cc-warning-text">
          <p><code>{warning.ticketKey || branch}</code>{title ? ` · ${title}` : null}
            <ExternalTicket url={warning.externalUrl || previewTicket?.externalUrl} ticketKey={warning.ticketKey} /></p>
          <small>{serviceName(row)}{stage ? ` ／ ${stage}` : null}
            {warning.ticketKey ? <> · <code>{branch}</code></> : null}</small>
        </div>
        <div className="cc-warning-links">
          {warning.cardId ? <Link to={cardDetailUrl(workspaceId, warning.boardId, warning.cardId)}>查看衝突卡片</Link> : null}
          <Link to={runUrl(workspaceId, warning.boardId, warning.runId)}>查看組版</Link>
        </div>
      </li>
    })}</ul> : <p>目前沒有待處理的合併衝突。</p>}
  </section>
})
