import { useSummary } from './plugins/Summary'
import './board-workspace.css'
import { createPortal } from 'react-dom'
import { ExternalTicket } from './TicketTools'
import { compactId, shortName } from './displayText'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRightLeft, ChevronRight, CircleCheck, GitBranch, Layers, MoreHorizontal, Plus, RadioTower, RefreshCw, SlidersHorizontal } from 'lucide-react'
import { memo, useCallback, useDeferredValue, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import type { DragEvent, ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'
import { isUnavailable } from './api'
import { AddAssignmentsDialog, MoveDialog, ReleaseDialog } from './BoardCardDialogs'
import { previewPlacement } from './cardPlacement'
import type { Card, MergeStepStatus } from './contracts'
import type { ReleaseBatch } from './deploymentLineContracts'
import { useBoardWrites } from './useBoardWrites'
import { useBoardDrag } from './useBoardDrag'

import { DeploymentLineTabs } from './DeploymentLineTabs'
import { buildBoardColumns, entryId, isReleaseBatchStage, verificationStages } from './lineBoard'
import type { BoardColumn, BoardEntry, CardSelection } from './lineBoard'
import { queries } from './queries'
import { boardEnvironmentsUrl, boardUrl, lineSettingsUrl, runUrl, useBoard } from './routes'
import { DeploymentInfoDialog } from './TargetPanel'
import { TargetSettingsDialog } from './TargetSettingsDialog'
import { Badge, HotfixBadge, LoadError, Loading, Notice, Sha, StatusBadge, Time, runStatuses, stepStatuses } from './ui'

const compactBoard = '(max-width: 47rem)'

function watchBoardWidth(notify: () => void) {
  const media = window.matchMedia(compactBoard)
  media.addEventListener('change', notify)
  return () => media.removeEventListener('change', notify)
}

function isCompactBoard() {
  return window.matchMedia(compactBoard).matches
}

export function BoardPage() {
  return <>
    <BoardSyncNotice />
    <BoardWorkspace />
  </>
}

function BoardSyncNotice() {
  const { board } = useBoard()
  const { data, isError } = useQuery(queries.boardSync(board.workspaceId, board.id))
  let notice: ReactNode = null

  if (isError) {
    notice = <Notice tone="warning">暫時無法確認分支同步狀態。</Notice>
  } else if (data) {
    const { scanError, eventError, lastSuccessfulScanAt } = data
    if (scanError || eventError) {
      notice = <Notice tone="warning">
        <p><strong>分支同步異常</strong></p>
        {scanError ? <p>分支巡檢失敗。{scanError}</p> : null}
        {eventError ? <p>GitLab 事件處理失敗。{eventError}</p> : null}
        <p>{lastSuccessfulScanAt
          ? <>最後成功巡檢於 <Time value={lastSuccessfulScanAt} /></>
          : '尚無成功巡檢紀錄。'}</p>
      </Notice>
    } else if (!lastSuccessfulScanAt) {
      notice = <Notice tone="info">尚無成功巡檢紀錄。</Notice>
    }
  }

  return <div role="status" aria-label="分支同步狀態" aria-atomic="true">{notice}</div>
}

function BoardWorkspace() {
  const { board, stale, detailActions } = useBoard()
  const summary = useSummary(board.workspaceId, board.id)
  const [filter, setFilter] = useState('')
  const filterInput = useRef<HTMLInputElement>(null)
  const [abnormal, setAbnormal] = useState(false)
  const [search, setSearch] = useSearchParams()
  const focusedCard = search.get('card')
  const focusedAssignment = search.get('assignment')
  const detailOpen = search.get('detail') === '1'

  const lines = useQuery(queries.lines(board.workspaceId, board.id))

  const runSummary = useQuery(queries.runSummary(board.workspaceId, board.id))

  const latest = useMemo(() => new Map(runSummary.isError ? []
    : runSummary.data?.lists.map((run) => [run.listId, run] as const)), [runSummary.data, runSummary.isError])
  const client = useQueryClient()
  const layout = useSyncExternalStore(watchBoardWidth, isCompactBoard) ? 'compact' : 'wide'
  const [occupiedByLayout, setOccupiedByLayout] = useState({ compact: true, wide: false })
  const onlyOccupied = occupiedByLayout[layout]
  const laneRegion = useRef<HTMLDivElement>(null)
  const detailWasOpen = useRef(detailOpen)

  const [targetDialog, setTargetDialog] = useState<{ id: string; title: string }>()
  const [settingsTargetId, setSettingsTargetId] = useState<string>()
  function setOnlyOccupied(value: boolean) {
    setOccupiedByLayout((current) => ({ ...current, [layout]: value }))
  }

  useEffect(() => {
    if (detailWasOpen.current && !detailOpen && document.activeElement === document.body) {
      laneRegion.current?.focus({ preventScroll: true })
    }
    detailWasOpen.current = detailOpen
  }, [detailOpen])

  const data = lines.data
  const {
    place, create, locked, refresh, feedback, setFeedback, action, setAction, creating, setCreating,
    isNoOp, moveCard, addDestinations, openCardAction,
  } = useBoardWrites({
    board, data, readOnly: stale || lines.isError, focusedCard: detailOpen ? focusedCard : null, laneRegion,
  })
  const pendingChange = place.isPending ? place.variables : undefined
  const placements = useMemo(() => {
    if (!data) return
    const preview = previewPlacement(board, data, pendingChange)
    return buildBoardColumns(preview.board, preview.lines)
  }, [board, data, pendingChange])
  const requestedLine = search.get('line')
  const activeLine = data?.lines.find(({ id }) => id === requestedLine)
    ?? data?.lines.find(({ id }) => focusedCard && data.assignments.some((a) =>
      a.cardId === focusedCard && a.lineId === id && (!focusedAssignment || a.id === focusedAssignment)))
    ?? data?.lines[0]
  const allColumns = placements && activeLine ? [placements.local, ...(placements.byLine.get(activeLine.id) ?? [])] : []

  const { dragging, beginDrag, endDrag, dragOver, dragLeave, drop } = useBoardDrag({
    laneRegion, columns: allColumns, localId: data?.localListId, locked, isNoOp, moveCard,
  })

  // 卡片只收到固定的處理函式，看板更新時不必重繪內容未變的卡片。
  let handleCard: CardHandler = () => {}
  const cardHandler = useRef(handleCard)
  useLayoutEffect(() => { cardHandler.current = handleCard })
  const onCard = useCallback<CardHandler>((...args) => cardHandler.current(...args), [])

  // 輸入框立即更新，篩選結果以較低優先序重繪，大型看板打字時不會卡住。
  const term = useDeferredValue(filter).trim().toLowerCase()

  if (lines.isPending) return <Loading label="讀取部署線…" />
  if (lines.isError && (!lines.data || isUnavailable(lines.error))) {
    return <LoadError error={lines.error} retry={() => void lines.refetch()} />
  }
  if (!placements || !data) return null
  const { local, byLine } = placements
  if (!activeLine) return <Notice tone="warning">此看板尚未設定部署線。</Notice>

  const filtering = Boolean(term || abnormal)
  const columns = filtering ? allColumns.map(column => {
    const run = column.legacyList && latest.get(column.legacyList.id)
    const conflicts = new Map(run?.steps.filter(step => step.status === 'conflict').map(step => [step.cardId, step.inputSha]))
    const entries = column.entries.filter((entry) => {
      const { card } = entry
      if (abnormal && card.branchPresent && conflicts.get(card.id) !== card.sha) return false
      if (term && !card.ticketKey?.toLowerCase().includes(term) && !card.branchRef.toLowerCase().includes(term)) return false
      return true
    })
    return { ...column, entries }
  }) : allColumns
  const countCards = (lanes: BoardColumn[]) => lanes.reduce((total, lane) => total + lane.entries.length, 0)
  const occupiedLanes = columns.filter((lane) => lane.entries.length).length
  const isFocused = (entry: BoardEntry) => focusedAssignment
    ? entry.assignment?.id === focusedAssignment && entry.card.id === focusedCard
    : entry.card.id === focusedCard
  const focusedColumn = focusedCard && columns.find((column) => column.entries.some(isFocused))
  const batchStage = activeLine.stages.find((stage) => isReleaseBatchStage(activeLine.id, stage))
  const canCreateDefaultBatch = Boolean(batchStage && activeLine.stages.some(({ id, kind }) => id === 'release' && kind === 'release'))
  const canCreateScopedBatch = activeLine.id !== 'default' && verificationStages(activeLine).length > 0
  const targets = new Map(data.targets.map((target) => [target.id, target]))
  const uatTarget = batchStage?.targetId ? targets.get(batchStage.targetId) : undefined
  const uatState = uatTarget?.id === 'uat' ? board.environments.UAT?.state : undefined
  const openedTarget = targetDialog && targets.get(targetDialog.id)
  const settingsTarget = settingsTargetId ? targets.get(settingsTargetId) : undefined
  const groups = data.lines.map((line) => ({ line, columns: (byLine.get(line.id) ?? []).filter((column) => column.location) }))
  const hasDestinations = groups.some(({ columns }) => columns.length)

  const base = boardUrl(board.workspaceId, board.id)
  const runHref = (id: string) => runUrl(board.workspaceId, board.id, id)

  const selectLine = (id: string) => {
    if (id === activeLine.id) return
    endDrag()
    const next = new URLSearchParams(search)
    next.set('line', id)
    setSearch(next, { replace: true })
  }

  const openCardDetail = (entry: BoardEntry) => {
    const next = new URLSearchParams(search)
    setFeedback(undefined)
    next.set('line', activeLine.id)
    next.set('card', entry.card.id)
    next.set('detail', '1')
    // 尚未儲存的指派只有預覽用的識別碼，不寫入網址。
    if (entry.assignment && data.assignments.some(({ id }) => id === entry.assignment?.id)) next.set('assignment', entry.assignment.id)
    else next.delete('assignment')
    setSearch(next, { replace: true })
  }

  const selection = (column: BoardColumn, entry: BoardEntry, index: number): CardSelection => {
    const next = column.entries[index + 1]
    return { entry, columnId: column.id, nextId: next && entryId(next), revision: data.revision, boardRevision: board.revision }
  }

  handleCard = (kind, columnId, id, event) => {
    if (kind === 'dragend') return endDrag()
    const column = allColumns.find((column) => column.id === columnId)
    const index = column?.entries.findIndex((entry) => entryId(entry) === id) ?? -1
    if (!column || index < 0) return
    const entry = column.entries[index]
    if (kind === 'details') openCardDetail(entry)
    else if (kind === 'dragstart') beginDrag(event as DragEvent, selection(column, entry, index))
    else openCardAction(kind, selection(column, entry, index))
  }

  // 詳情與看板共用移卡命令。以完整欄位定位，避免篩選或多重指派改變操作對象。
  const positions = detailActions && focusedCard ? [local, ...groups.flatMap(group => group.columns)]
    .flatMap(column => column.entries.flatMap((entry, index) => entry.card.id === focusedCard
      ? [{ selected: selection(column, entry, index), column }] : [])) : []

  const releaseHref = (id: string) => `${base}/releases/${encodeURIComponent(id)}`
  return <div className="page-stack board-workspace">
    {detailActions && positions.length ? createPortal(<>
      <div className="button-row">
        {positions.map(({ selected, column }) => {
          const line = data.lines.find(line => line.id === column.location?.lineId)
          return <button key={entryId(selected.entry)} className="button" disabled={locked} aria-haspopup="dialog"
            onClick={() => openCardAction('move', selected)}>
            移動卡片{positions.length > 1 ? ` · ${line?.name} / ${column.name}` : ''}
          </button>
        })}
        {hasDestinations ? <button className="button" disabled={locked} aria-haspopup="dialog"
          onClick={() => openCardAction('add', positions[0].selected)}>同時發佈</button> : null}
      </div>
      {feedback ? <p role="status">{feedback.text}</p> : null}
    </>, detailActions) : null}
    {lines.isError ? <LoadError error={lines.error} retry={() => void refresh()} /> : null}
    {runSummary.isError ? <LoadError error={runSummary.error} retry={() => void runSummary.refetch()} /> : null}
    <section aria-labelledby="kanban-heading">
      <h2 className="visually-hidden" id="kanban-heading">工單看板</h2>
      <div role="status">
        {feedback && !feedback.error && !feedback.transient ? <Notice tone="info">{feedback.text}</Notice> : null}
        {place.isPending ? <p className="board-toast">正在儲存位置或重新載入…</p>
          : feedback?.transient ? <p className="board-toast" data-tone="success"><CircleCheck size={17} aria-hidden="true" />{feedback.text}</p> : null}
      </div>
      {feedback?.error && !action ? <Notice tone="danger">{feedback.text}</Notice> : null}
      {focusedCard && !detailOpen && !placements.sourceCards.has(focusedCard)
        ? <Notice tone="warning">這張卡片已不在活動看板，請從工單摘要查看封存。</Notice> : null}
      <DeploymentLineTabs lines={data.lines} active={activeLine.id} onSelect={selectLine} tools={
        <div className="lane-tools">
          <input ref={filterInput} type="search" aria-label="搜尋單號或分支" placeholder="搜尋單號或分支" value={filter}
            onChange={event => setFilter(event.target.value)} />
          <label className="occupied-toggle" title="合併衝突或分支已刪除">
            <input type="checkbox" aria-label="僅看異常（衝突／分支已刪除）" checked={abnormal} onChange={event => setAbnormal(event.target.checked)} />
            僅看異常
          </label>
          {filtering ? <>
            <span role="status">符合 {countCards(columns)} / {countCards(allColumns)} 張</span>
            <button className="button" onClick={() => {
              setFilter('')
              setAbnormal(false)
              filterInput.current?.focus()
            }}>清除篩選</button>
          </> : null}
          {occupiedLanes > 0 ? <label className="occupied-toggle">
            <input type="checkbox" checked={onlyOccupied} onChange={(event) => setOnlyOccupied(event.target.checked)} />
            只看有工單
          </label> : null}
          <details className="lane-directory" onKeyDown={(event) => {
            if (event.key === 'Escape' && event.currentTarget.open) {
              event.currentTarget.open = false
              event.currentTarget.querySelector('summary')?.focus()
            }
          }}>
            <summary><Layers size={16} aria-hidden="true" />前往欄位<ChevronRight size={14} aria-hidden="true" /></summary>
            <ul>{columns.map((column, index) => <li key={column.id}>
              <button type="button" onClick={(event) => {
                const lane = laneRegion.current?.children[index]
                if (!(lane instanceof HTMLElement)) return
                event.currentTarget.closest('details')!.open = false
                if (!column.entries.length) setOnlyOccupied(false)
                requestAnimationFrame(() => {
                  if (!lane.isConnected) return
                  lane.focus({ preventScroll: true })
                  lane.scrollIntoView({ block: 'nearest', inline: 'nearest' })
                })
              }}><span>{compactId(column.name)}</span><span>{column.releaseBatches
                ? `${column.releaseBatches.length} 批` : `${column.entries.length} 張`}</span></button>
            </li>)}</ul>
          </details>
        <div className="button-row">
          {uatTarget ? <button className="button" type="button" aria-label="UAT 部署資訊" aria-describedby={uatState ? 'board-uat-state' : undefined} aria-haspopup="dialog"
            onClick={() => setTargetDialog({ id: uatTarget.id, title: 'UAT 部署資訊' })}>
            <RadioTower size={16} aria-hidden="true" />UAT
            {uatState ? <span className="board-uat-state" id="board-uat-state" data-state={uatState}>
              {{ empty: '尚無部署', confirmed: '部署已確認', deploying: '部署中', unknown: '待核對' }[uatState]}
            </span> : '部署資訊'}
          </button> : null}
          <button className="button" type="button" aria-label="重新整理" title="重新整理" disabled={place.isPending || create.isPending} onClick={() => {
            void refresh()
            void runSummary.refetch()
            void client.refetchQueries({ queryKey: queries.boardSync(board.workspaceId, board.id).queryKey, exact: true })
          }}><RefreshCw size={16} aria-hidden="true" /></button>
          {canCreateDefaultBatch || canCreateScopedBatch ? <button className="button primary" type="button" disabled={locked} aria-haspopup="dialog"
            onClick={() => {
              setFeedback(undefined)
              create.reset()
              setCreating(canCreateDefaultBatch ? {} : { scope: { line: activeLine, revision: data.revision } })
            }}>
            <Plus size={17} aria-hidden="true" />新增 release
          </button> : null}
        </div>
        </div>
      }>
        {filtering && !occupiedLanes ? <p className="muted">沒有符合的工單。請調整關鍵字或清除篩選。</p> : null}
        <div data-only-occupied={onlyOccupied && occupiedLanes > 0} ref={laneRegion} className="kanban" role="region" aria-label="工單欄位" tabIndex={0}>
          {columns.map((column, index) => {
            const id = `list-title-${index}`
            const target = column.stage?.targetId ? targets.get(column.stage.targetId) : undefined
            const list = column.legacyList
            const state = column.legacyEnvironment ? board.environments[column.legacyEnvironment] : undefined
            const current = list && state?.state !== 'unknown' && state?.current?.listId === list.id ? state.current : null
            const active = list && state?.active?.listId === list.id ? state.active : null
            const queued = list ? state?.queue.find((item) => item.listId === list.id) : undefined
            const run = list && latest.get(list.id)
            const steps = new Map(run?.steps.map((step) => [step.cardId, step]))
            const batch = column.batch
            const releaseStage = column.stage?.kind === 'release'
            const localColumn = column.id === local.id
            const count = column.releaseBatches?.length ?? column.entries.length
            const settings = localColumn ? `${base}/settings` : lineSettingsUrl(board.workspaceId, board.id,
              { line: activeLine.id, stage: column.stage?.id })
            return <section className="kanban-column" key={column.id} aria-labelledby={id} tabIndex={-1} data-empty={!column.entries.length}
              data-column-id={column.id} data-kind={batch ? 'release' : column.stage?.id ?? 'local'}
              onDragOver={(event) => dragOver(event, column)} onDrop={(event) => drop(event, column)}
              onDragLeave={dragLeave}>
              <header className="column-head">
                <div className="column-title">
                  <span className="lane-mark" aria-hidden="true" />
                  <h3 id={id} title={column.name} aria-label={column.name}>
                    {batch ? <>release/<wbr />{shortName(batch.releaseKey)}</> : shortName(column.name)}
                  </h3>
                  <span className="count" aria-label={releaseStage ? `${count} 批發版` : `${count} 張工單`}>{count}</span>
                  {target ? <button className="icon-button column-settings" type="button" aria-haspopup="dialog"
                    aria-label={`${column.name} 欄位設定`} title="欄位設定" onClick={(event) => { event.currentTarget.focus(); setSettingsTargetId(target.id) }}>
                    <SlidersHorizontal size={16} aria-hidden="true" />
                  </button> : <Link className="icon-button column-settings" aria-label={`${column.name} 欄位設定`} title="欄位設定" to={settings}>
                    <SlidersHorizontal size={16} aria-hidden="true" />
                  </Link>}
                  {batch ? <Link className="icon-button" aria-label={`管理 ${column.name}`} to={releaseHref(batch.id)}>
                    <ChevronRight size={17} aria-hidden="true" />
                  </Link> : null}
                </div>
                {batch?.priority === 'hotfix' ? <p className="column-note"><HotfixBadge /></p> : null}
                {column.id === local.id ? <p className="column-note"><Link to={boardEnvironmentsUrl(board.workspaceId, board.id, 'LOCAL')}>LOCAL 分支追蹤</Link></p> : null}
                {target ? <button className="target-button" type="button" aria-haspopup="dialog"
                  aria-label={`查看 ${column.name} 的部署目標 ${target.name}`} onClick={() => setTargetDialog({
                    id: target.id, title: `${target.name} 部署資訊`,
                  })}><span title={target.name}>{shortName(target.name)}</span>{batch ? ' · 驗收批次' : ''}</button> : null}
                {column.legacyEnvironment ? <div className="column-status">
                  {current ? <Link to={runHref(current.runId)}><Badge tone="success">
                    {batch ? 'UAT 現行' : '環境現行'} #{compactId(current.runId)}
                  </Badge></Link> : null}
                  {active ? <Link to={runHref(active.runId)}><Badge tone={state?.state === 'unknown' ? 'warning' : 'info'}>
                    #{compactId(active.runId)} {state?.state === 'unknown' ? '待核對' : '部署中'}
                  </Badge></Link> : null}
                  {queued ? <Badge tone="info">修訂版 {queued.listRevision} 待組版</Badge> : null}
                  {run && run.id !== active?.runId && (run.id !== current?.runId || run.status === 'ref_sync_pending')
                    ? <Link to={runHref(run.id)} aria-label={`組版 #${run.id} ${runStatuses[run.status]?.[0] ?? ''}`}>
                      <StatusBadge value={runStatuses[run.status]} />
                    </Link> : null}
                  {state?.waitingReason ? <p className="waiting-reason">{state.waitingReason}</p> : null}
                </div> : null}
                {!localColumn && column.stage && column.stage.kind !== 'tracking' && summary(activeLine.id, column.stage.id)}
              </header>
              {column.releaseBatches ? <ReleaseBatchLinks batches={column.releaseBatches} href={releaseHref} /> : null}
              {column.entries.length ? <ol role="list" className="cards">
                {column.entries.map((entry) => {
                  const id = entryId(entry)
                  const step = steps.get(entry.card.id)
                  return <BoardCard key={id} id={id} card={entry.card} columnId={column.id} onCard={onCard}
                    focused={focusedColumn === column && isFocused(entry)} disabled={locked}
                    dragging={dragging === id}
                    saving={pendingChange?.cardId === entry.card.id} canAdd={hasDestinations}
                    status={run && step?.inputSha === entry.card.sha ? step.status : undefined}
                    runHref={run && step?.inputSha === entry.card.sha ? runHref(run.id) : undefined}
                  />
                })}
              </ol> : !releaseStage ? <p className="column-empty">
                {localColumn || column.location ? '沒有卡片'
                  : canCreateDefaultBatch ? '新增 release 後可指派卡片。' : '請在發佈線設定加入正式發版階段。'}
              </p> : null}
            </section>
          })}
        </div>
      </DeploymentLineTabs>
    </section>
    {action?.kind === 'move' ? <MoveDialog selection={action.selection} groups={groups} local={local}
      locked={locked} busy={place.isPending} error={place.error} onClose={() => setAction(undefined)} onMove={moveCard} /> : null}
    {action?.kind === 'add' ? <AddAssignmentsDialog selection={action.selection} groups={groups}
      locked={locked} busy={place.isPending} error={place.error} onClose={() => setAction(undefined)} onAdd={addDestinations} /> : null}
    {creating ? <ReleaseDialog scope={creating.scope} locked={locked} busy={create.isPending} error={create.error}
      onClose={() => setCreating(undefined)} onCreate={(input) => create.mutate(input)} /> : null}
    {openedTarget && targetDialog ? <DeploymentInfoDialog key={openedTarget.id} target={openedTarget} title={targetDialog.title}
      board={board} data={data} onClose={() => setTargetDialog(undefined)} /> : null}
    {settingsTarget ? <TargetSettingsDialog key={settingsTarget.id} target={settingsTarget} board={board} data={data}
      onClose={() => setSettingsTargetId(undefined)} /> : null}
  </div>
}

function ReleaseBatchLinks({ batches, href }: { batches: ReleaseBatch[]; href: (id: string) => string }) {
  return batches.length ? <ul className="release-batch-links">{batches.map((batch) => <li key={batch.id}>
    <Link to={href(batch.id)}>release/{batch.releaseKey}</Link>{batch.priority === 'hotfix' ? <> <HotfixBadge /></> : null}
  </li>)}</ul> : <p className="column-empty">沒有發版批次</p>
}

type CardHandler = (kind: 'move' | 'add' | 'details' | 'dragstart' | 'dragend', columnId: string, id: string, event?: DragEvent) => void

const BoardCard = memo(function BoardCard({ id, card, columnId, focused, disabled, dragging, saving, canAdd, status, runHref, onCard }: {
  id: string
  card: Card
  columnId: string
  focused: boolean
  disabled: boolean
  dragging: boolean
  saving: boolean
  canAdd: boolean
  status?: MergeStepStatus
  runHref?: string
  onCard: CardHandler
}) {
  const ref = useRef<HTMLLIElement>(null)
  const detailButton = useRef<HTMLButtonElement>(null)
  const branchId = useId()
  const pressedControl = useRef(false)
  const name = card.ticketKey ?? card.branchRef
  useEffect(() => {
    if (focused) ref.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [focused])
  function openDetails() {
    detailButton.current?.focus({ preventScroll: true })
    onCard('details', columnId, id)
  }
  return <li ref={ref} className="work-card" draggable={!disabled}
    data-entry-id={id} data-card-id={card.id}
    onPointerDownCapture={event => {
      pressedControl.current = event.target instanceof Element && Boolean(event.target.closest('button, a'))
    }}
    onDragStart={event => {
      if (pressedControl.current || event.target !== event.currentTarget) {
        event.preventDefault()
        return
      }
      onCard('dragstart', columnId, id, event)
    }}
    onDragEnd={() => onCard('dragend', columnId, id)}
    onDoubleClick={(event) => {
      if (event.target instanceof Element && !event.target.closest('button, a')) openDetails()
    }}
    data-focused={focused} data-dragging={dragging} data-saving={saving || undefined}>
    <div className="card-top">
      <span className="card-key"><span title={card.ticketKey}>{shortName(card.ticketKey ?? '待辨識')}</span></span>
      <div className="card-actions">
        <button className="icon-button" data-move-card type="button" disabled={disabled} onClick={() => onCard('move', columnId, id)}
          aria-label={`移動 ${name}`} aria-haspopup="dialog" aria-describedby={branchId} title={`移動卡片 ${name}`}>
          <ArrowRightLeft size={16} aria-hidden="true" />
        </button>
        {canAdd ? <button className="icon-button" type="button" disabled={disabled} onClick={() => onCard('add', columnId, id)}
          aria-label={`同時發佈 ${name} 到多個欄位`} aria-haspopup="dialog" aria-describedby={branchId} title={`同時發佈 ${name} 到多個欄位`}>
          <Plus size={17} aria-hidden="true" />
        </button> : null}
        <button ref={detailButton} className="icon-button" type="button" onClick={openDetails}
          aria-label={`開啟 ${name} 詳情`} aria-describedby={branchId} aria-haspopup="dialog" title={`開啟 ${name} 詳情`}>
          <MoreHorizontal size={18} aria-hidden="true" />
        </button>
      </div>
    </div>
    {card.ticketTitle || card.externalUrl ? <div className="card-ticket-title">
      {card.ticketTitle}<ExternalTicket url={card.externalUrl} ticketKey={card.ticketKey} />
    </div> : null}
    <p id={branchId} className="branch" title={card.branchRef}><GitBranch size={13} aria-hidden="true" /><span>{card.branchRef.replace(/^refs\/heads\//, '')}</span></p>
    <footer className="card-meta">
      {!card.branchPresent || status ? <div className="card-status">
        {!card.branchPresent ? <Badge tone="danger">分支已刪除</Badge> : null}
        {status && runHref ? <Link to={runHref}><StatusBadge value={stepStatuses[status]} /></Link> : null}
      </div> : null}
      <span className="card-version"><Sha value={card.sha} /><Time value={card.updatedAt} short /></span>
    </footer>
  </li>
})
