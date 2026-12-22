import { useSummary } from './plugins/Summary'
import './board-workspace.css'
import { createPortal } from 'react-dom'
import { ExternalTicket } from './TicketTools'
import { compactId, shortName } from './displayText'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRightLeft, ChevronRight, GitBranch, GitCommitHorizontal, Inbox, Layers, List, Plus, RadioTower, RefreshCw, Settings2, Ticket } from 'lucide-react'
import { useEffect, useEffectEvent, useSyncExternalStore, useId, useMemo, useRef, useState } from 'react'
import type { DragEvent, ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'
import { ApiError, api, isUnavailable } from './api'
import { AddAssignmentsDialog, MoveDialog, ReleaseDialog } from './BoardCardDialogs'
import type { Board, MoveCard } from './contracts'
import type { AssignmentChange, AssignmentLocation, CreateRelease, DeploymentLine, ReleaseBatch } from './deploymentLineContracts'
import { DeploymentLineTabs } from './DeploymentLineTabs'
import { buildBoardColumns, entryId, isReleaseBatchStage, verificationStages } from './lineBoard'
import type { BoardColumn, BoardEntry, CardSelection } from './lineBoard'
import { cacheDeploymentLines, queries } from './queries'
import { boardEnvironmentsUrl, boardUrl, lineSettingsUrl, runUrl, useBoard } from './routes'
import { DeploymentInfoDialog } from './TargetPanel'
import { TargetSettingsDialog } from './TargetSettingsDialog'
import { Badge, HotfixBadge, LoadError, Loading, Notice, Sha, StatusBadge, Time, runStatuses, stepStatuses } from './ui'

interface DropTarget {
  columnId: string
  beforeId?: string
}

type PlacementChange = AssignmentChange | { cardId: string; localOrder: MoveCard }

const compactBoard = '(max-width: 47rem)'

function watchBoardWidth(notify: () => void) {
  const media = window.matchMedia(compactBoard)
  media.addEventListener('change', notify)
  return () => media.removeEventListener('change', notify)
}

function isCompactBoard() {
  return window.matchMedia(compactBoard).matches
}

function edgeScroll(point: number, start: number, end: number) {
  if (point < start || point > end || start >= end) return 0
  const edge = Math.min(48, (end - start) / 3)
  if (point < start + edge) return -Math.ceil(14 * (1 - (point - start) / edge))
  if (point > end - edge) return Math.ceil(14 * (1 - (end - point) / edge))
  return 0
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
  const [abnormal, setAbnormal] = useState(false)
  const [search, setSearch] = useSearchParams()
  const focusedCard = search.get('card')
  const focusedAssignment = search.get('assignment')
  const detailOpen = search.get('detail') === '1'
  const boardKey = queries.board(board.workspaceId, board.id).queryKey
  const lines = useQuery(queries.lines(board.workspaceId, board.id))
  const linesKey = queries.lines(board.workspaceId, board.id).queryKey
  const runSummary = useQuery(queries.runSummary(board.workspaceId, board.id))
  const runSummaryKey = queries.runSummary(board.workspaceId, board.id).queryKey
  const latest = useMemo(() => new Map(runSummary.isError ? []
    : runSummary.data?.lists.map((run) => [run.listId, run] as const)), [runSummary.data, runSummary.isError])
  const placements = useMemo(() => lines.data && buildBoardColumns(board, lines.data), [board, lines.data])
  const client = useQueryClient()
  const layout = useSyncExternalStore(watchBoardWidth, isCompactBoard) ? 'compact' : 'wide'
  const [occupiedByLayout, setOccupiedByLayout] = useState({ compact: true, wide: false })
  const onlyOccupied = occupiedByLayout[layout]
  const laneRegion = useRef<HTMLDivElement>(null)
  const detailWasOpen = useRef(detailOpen)
  const drag = useRef<CardSelection | null>(null)
  const moveFocus = useRef<{ columnId: string; cardId: string } | null>(null)
  const [dragging, setDragging] = useState<string | null>(null)
  const [dropTarget, setDropTarget] = useState<DropTarget | null>(null)
  const [action, setAction] = useState<{ kind: 'move' | 'add'; selection: CardSelection }>()
  const [targetDialog, setTargetDialog] = useState<{ id: string; title: string }>()
  const [settingsTargetId, setSettingsTargetId] = useState<string>()
  const [creating, setCreating] = useState<{ scope?: { line: DeploymentLine; revision: number } }>()
  const [feedback, setFeedback] = useState<{ text: string; error?: boolean }>()

  function setOnlyOccupied(value: boolean) {
    setOccupiedByLayout((current) => ({ ...current, [layout]: value }))
  }

  async function acceptBoard(updated: Board) {
    if (updated.id !== board.id || updated.workspaceId !== board.workspaceId) {
      throw new Error('API 回應的看板識別碼與目前服務不符。')
    }
    await client.cancelQueries({ queryKey: boardKey, exact: true })
    client.setQueryData<Board>(boardKey, (current) =>
      current && current.revision > updated.revision ? current : updated,
    )
  }

  async function refresh(throwOnError = false) {
    await Promise.all([
      client.refetchQueries({ queryKey: boardKey, exact: true }, { throwOnError }),
      client.refetchQueries({ queryKey: linesKey, exact: true }, { throwOnError }),
    ])
  }

  function refreshDetail() {
    if (!detailOpen || !focusedCard) return
    return client.invalidateQueries({
      queryKey: [...boardKey, 'card', focusedCard], predicate: query => query.queryKey.at(-1) === 'detail',
    })
  }

  const place = useMutation({
    mutationFn: async (change: PlacementChange) => {
      if ('localOrder' in change) {
        await acceptBoard(await api.moveCard(board.id, change.cardId, change.localOrder))
        await client.invalidateQueries({ queryKey: linesKey, exact: true })
      } else {
        const updated = await api.changeAssignments(board.id, change)
        await cacheDeploymentLines(client, board.workspaceId, board.id, updated)
        await client.invalidateQueries({ queryKey: boardKey, exact: true })
      }
      void client.invalidateQueries({ queryKey: runSummaryKey, exact: true })
      await refreshDetail()
    },
    onSuccess: (_, change) => {
      setAction(undefined)
      setFeedback({ text: 'operation' in change && change.operation === 'add'
        ? `已新增 ${change.destinations.length} 個目的欄位的指派。` : '已儲存卡片位置。' })
      const destination = moveFocus.current
      moveFocus.current = null
      if (destination) requestAnimationFrame(() => {
        const column = `[data-column-id="${CSS.escape(destination.columnId)}"]`
        const card = `[data-card-id="${CSS.escape(destination.cardId)}"]`
        const trigger = laneRegion.current?.querySelector<HTMLButtonElement>(`${column} ${card} [data-move-card]`)
        if (trigger?.getClientRects().length) {
          trigger.closest('.work-card')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
          trigger.focus({ preventScroll: true })
        } else laneRegion.current?.focus({ preventScroll: true })
      })
    },
    onError: async (error) => {
      moveFocus.current = null
      if (error instanceof ApiError && error.code === 'revision_conflict') {
        setAction(undefined)
        setFeedback({ text: '看板順序已有更新，正在重新載入。' })
        try {
          await Promise.all([refresh(true), refreshDetail()])
          setFeedback({ text: '看板順序已有更新，已載入最新順序。請重新移動卡片或新增指派。' })
        } catch {
          setFeedback({ text: '看板順序已有更新，但重新載入失敗。請重新整理看板。', error: true })
        }
        return
      }
      setFeedback({ text: error.message, error: true })
      try {
        await refresh(true)
      } catch {
        setAction(undefined)
        setFeedback({ text: `${error.message} 重新載入失敗，請重新整理看板。`, error: true })
      }
    },
  })
  const create = useMutation({
    mutationFn: async (input: CreateRelease) => {
      await acceptBoard(await api.createRelease(board.id, input))
      await client.invalidateQueries({ queryKey: linesKey, exact: true })
    },
    onSuccess: () => {
      setCreating(undefined)
      setFeedback({ text: '已新增 release。' })
    },
    onError: async (error) => {
      if (error instanceof ApiError && error.code === 'revision_conflict') {
        setCreating(undefined)
        await refresh()
        setFeedback({ text: '部署線或批次已有更新。請依目前的部署線重新建立 release。', error: true })
      }
    },
  })

  const scrollDrag = useEffectEvent((x: number, y: number) => {
    const region = laneRegion.current
    const root = document.scrollingElement
    const selected = drag.current
    if (!region || !root || !selected) return
    const bounds = region.getBoundingClientRect()
    if (x < bounds.left || x > bounds.right || y < bounds.top || y > bounds.bottom) return
    const left = region.scrollLeft
    const top = root.scrollTop
    region.scrollLeft += edgeScroll(x, bounds.left, bounds.right)
    root.scrollTop += edgeScroll(y, 0, window.innerHeight)
    if (left === region.scrollLeft && top === root.scrollTop) return
    const lane = document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-column-id]')
    const column = lane && columns.find(({ id }) => lane.dataset.columnId === id)
    if (lane && column && canDrop(column)) markTarget(lane, column, selected, y)
    else setDropTarget(null)
  })

  useEffect(() => {
    if (detailWasOpen.current && !detailOpen && document.activeElement === document.body) {
      laneRegion.current?.focus({ preventScroll: true })
    }
    detailWasOpen.current = detailOpen
  }, [detailOpen])

  useEffect(() => {
    if (!dragging) return
    let point: { x: number; y: number } | undefined
    let frame: number
    const track = (event: globalThis.DragEvent) => { point = { x: event.clientX, y: event.clientY } }
    const tick = () => {
      if (!drag.current) return
      if (point) scrollDrag(point.x, point.y)
      frame = requestAnimationFrame(tick)
    }
    window.addEventListener('dragover', track, { capture: true, passive: true })
    frame = requestAnimationFrame(tick)
    return () => {
      window.removeEventListener('dragover', track, true)
      cancelAnimationFrame(frame)
    }
  }, [dragging])

  if (lines.isPending) return <Loading label="讀取部署線…" />
  if (lines.isError && (!lines.data || isUnavailable(lines.error))) {
    return <LoadError error={lines.error} retry={() => void lines.refetch()} />
  }
  const data = lines.data
  if (!placements) return null
  const { local, byLine } = placements
  const requestedLine = search.get('line')
  const activeLine = data.lines.find(({ id }) => id === requestedLine)
    ?? data.lines.find(({ id }) => focusedCard && data.assignments.some((a) =>
      a.cardId === focusedCard && a.lineId === id && (!focusedAssignment || a.id === focusedAssignment)))
    ?? data.lines[0]
  if (!activeLine) return <Notice tone="warning">此看板尚未設定部署線。</Notice>

  const activeColumns = byLine.get(activeLine.id) ?? []
  const allColumns = [local, ...activeColumns]
  const term = filter.trim().toLowerCase()
  const filtering = Boolean(term || abnormal)
  const originalIndex = new Map<BoardEntry, number>()
  const columns = filtering ? allColumns.map(column => {
    const run = column.legacyList && latest.get(column.legacyList.id)
    const conflicts = new Map(run?.steps.filter(step => step.status === 'conflict').map(step => [step.cardId, step.inputSha]))
    const entries = column.entries.filter((entry, index) => {
      const { card } = entry
      if (abnormal && card.branchPresent && conflicts.get(card.id) !== card.sha) return false
      if (term && !card.ticketKey?.toLowerCase().includes(term) && !card.branchRef.toLowerCase().includes(term)) return false
      originalIndex.set(entry, index)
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
  const locked = stale || lines.isError || place.isPending || create.isPending
  const base = boardUrl(board.workspaceId, board.id)
  const runHref = (id: string) => runUrl(board.workspaceId, board.id, id)

  function selectLine(id: string) {
    if (id === activeLine.id) return
    endDrag()
    const next = new URLSearchParams(search)
    next.set('line', id)
    setSearch(next, { replace: true })
  }

  function openCardDetail(entry: BoardEntry) {
    if (focusedCard === entry.card.id && detailOpen) return
    const next = new URLSearchParams(search)
    setFeedback(undefined)
    next.set('line', activeLine.id)
    next.set('card', entry.card.id)
    next.set('detail', '1')
    if (entry.assignment) next.set('assignment', entry.assignment.id)
    else next.delete('assignment')
    setSearch(next, { replace: true })
  }

  function selection(column: BoardColumn, entry: BoardEntry, index: number): CardSelection {
    const next = column.entries[index + 1]
    return { entry, columnId: column.id, nextId: next && entryId(next), revision: data.revision, boardRevision: board.revision }
  }

  function isNoOp(selected: CardSelection, column: BoardColumn, beforeId?: string) {
    const stillCurrent = column.id === local.id ? selected.boardRevision === board.revision && selected.revision === data.revision
      : selected.revision === data.revision
    return stillCurrent && selected.columnId === column.id && selected.nextId === beforeId
  }

  function moveCard(selected: CardSelection, column: BoardColumn, beforeId?: string) {
    if (locked) return
    if (isNoOp(selected, column, beforeId)) {
      setAction(undefined)
      return
    }
    setFeedback(undefined)
    const { card, assignment } = selected.entry
    if (action?.kind === 'move') moveFocus.current = { columnId: column.id, cardId: card.id }
    const input = { expectedRevision: selected.revision, cardId: card.id }
    if (column.location) {
      const destination = { ...column.location, beforeAssignmentId: beforeId }
      place.mutate(assignment
        ? { ...input, operation: 'move', assignmentId: assignment.id, destinations: [destination] }
        : { ...input, operation: 'add', destinations: [destination] })
      return
    }
    if (column.id !== local.id) return
    if (assignment) {
      place.mutate({ ...input, operation: 'move', assignmentId: assignment.id, destinations: [] })
    } else {
      place.mutate({ cardId: card.id, localOrder: {
        expectedRevision: selected.boardRevision, destinationListId: local.id, beforeCardId: beforeId,
      } })
    }
  }

  function addDestinations(selected: CardSelection, destinations: BoardColumn[]) {
    if (locked) return
    const locations = destinations.flatMap(({ location }): AssignmentLocation[] => location ? [location] : [])
    if (!locations.length) return
    setFeedback(undefined)
    place.mutate({ expectedRevision: selected.revision, cardId: selected.entry.card.id, operation: 'add', destinations: locations })
  }

  function beginDrag(event: DragEvent, selected: CardSelection) {
    if (locked) {
      event.preventDefault()
      return
    }
    drag.current = selected
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', selected.entry.card.branchRef)
    setDragging(entryId(selected.entry))
  }

  function endDrag() {
    drag.current = null
    setDragging(null)
    setDropTarget(null)
  }

  function beforeEntry(lane: HTMLElement, selected: CardSelection, column: BoardColumn, y: number) {
    if (column.id === local.id && selected.entry.assignment) return undefined
    const list = Array.from(lane.children).find((child) => child.classList.contains('cards'))
    if (!list) return undefined
    const cards = list.children
    const count = cards.length
    // Cards are in vertical order. Fresh midpoint reads account for scrolling.
    let start = 0
    let end = count
    while (start < end) {
      const index = Math.floor((start + end) / 2)
      const bounds = cards[index].getBoundingClientRect()
      if (y < bounds.top + bounds.height / 2) end = index
      else start = index + 1
    }
    for (let index = start; index < count; index++) {
      const card = cards[index]
      if (card.getAttribute('data-card-id') !== selected.entry.card.id) {
        return card.getAttribute('data-entry-id') ?? undefined
      }
    }
    return undefined
  }

  function canDrop(column: BoardColumn) {
    return !locked && (Boolean(column.location) || column.id === local.id)
  }

  function markTarget(lane: HTMLElement, column: BoardColumn, selected: CardSelection, y: number) {
    const beforeId = beforeEntry(lane, selected, column, y)
    if (isNoOp(selected, column, beforeId)) {
      setDropTarget(null)
      return
    }
    setDropTarget((current) => current?.columnId === column.id && current.beforeId === beforeId
      ? current : { columnId: column.id, beforeId })
  }

  function dragOver(event: DragEvent<HTMLElement>, column: BoardColumn) {
    const selected = drag.current
    if (!selected || !canDrop(column)) return
    event.preventDefault()
    event.stopPropagation()
    event.dataTransfer.dropEffect = 'move'
    markTarget(event.currentTarget, column, selected, event.clientY)
  }

  function drop(event: DragEvent<HTMLElement>, column: BoardColumn) {
    const selected = drag.current
    if (!selected || !canDrop(column)) return
    event.preventDefault()
    event.stopPropagation()
    const beforeId = beforeEntry(event.currentTarget, selected, column, event.clientY)
    endDrag()
    moveCard(selected, column, beforeId)
  }

  function openCardAction(kind: 'move' | 'add', selected: CardSelection) {
    place.reset()
    setFeedback(undefined)
    setAction({ kind, selection: selected })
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
      <div className="section-heading board-toolbar">
        <div>
          <h2 id="kanban-heading">工單看板</h2>
          <p>{columns.length} 個欄位 · {occupiedLanes} 欄有工單</p>
        </div>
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
          }}><RefreshCw size={16} aria-hidden="true" /><span className="refresh-label">重新整理</span></button>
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
      <div role="status">
        {feedback && !feedback.error ? <Notice tone="info">{feedback.text}</Notice> : null}
        {place.isPending ? <p className="muted">正在儲存位置或重新載入…</p> : null}
      </div>
      {feedback?.error && !action ? <Notice tone="danger">{feedback.text}</Notice> : null}
      {focusedCard && !detailOpen && !placements.sourceCards.has(focusedCard)
        ? <Notice tone="warning">這張卡片已不在活動看板，請從工單摘要查看封存。</Notice> : null}
      <DeploymentLineTabs lines={data.lines} active={activeLine.id} onSelect={selectLine}>
        <div className="lane-tools">
          <input type="search" aria-label="搜尋單號或分支" placeholder="搜尋單號或分支" value={filter}
            onChange={event => setFilter(event.target.value)} />
          <label className="occupied-toggle">
            <input type="checkbox" checked={abnormal} onChange={event => setAbnormal(event.target.checked)} />
            僅看異常（衝突／分支已刪除）
          </label>
          {filtering ? <>
            <span role="status">符合 {countCards(columns)} / {countCards(allColumns)} 張</span>
            <button className="button" onClick={() => { setFilter(''); setAbnormal(false) }}>清除篩選</button>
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
        </div>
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
              data-column-id={column.id} data-kind={batch ? 'release' : column.stage?.id ?? 'local'} data-target={dropTarget?.columnId === column.id}
              onDragOver={(event) => dragOver(event, column)} onDrop={(event) => drop(event, column)}
              onDragLeave={(event) => {
                if (event.relatedTarget instanceof Node && event.currentTarget.contains(event.relatedTarget)) return
                setDropTarget((current) => current?.columnId === column.id ? null : current)
              }}>
              <header className="column-head">
                <div className="column-title">
                  {column.id === local.id ? <Inbox className="lane-icon" size={17} aria-hidden="true" /> : <span className="lane-mark" aria-hidden="true" />}
                  <h3 id={id} title={column.name} aria-label={column.name}>
                    {batch ? <>release/<wbr />{shortName(batch.releaseKey)}</> : shortName(column.name)}
                  </h3>
                  <span className="count" aria-label={releaseStage ? `${count} 批發版` : `${count} 張工單`}>{count}</span>
                  {target ? <button className="icon-button column-settings" type="button" aria-haspopup="dialog"
                    aria-label={`${column.name} 欄位設定`} title="欄位設定" onClick={(event) => { event.currentTarget.focus(); setSettingsTargetId(target.id) }}>
                    <Settings2 size={16} aria-hidden="true" />
                  </button> : <Link className="icon-button column-settings" aria-label={`${column.name} 欄位設定`} title="欄位設定" to={settings}>
                    <Settings2 size={16} aria-hidden="true" />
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
                  })}><RadioTower size={14} aria-hidden="true" /><span title={target.name}>{shortName(target.name)}</span>{batch ? ' 驗收批次' : ''}</button> : null}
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
                {column.entries.map((entry, cardIndex) => {
                  const id = entryId(entry)
                  const step = steps.get(entry.card.id)
                  const original = allColumns[index]
                  const selected = selection(original, entry, originalIndex.get(entry) ?? cardIndex)
                  return <BoardCard key={id} entry={entry}
                    focused={focusedColumn === column && isFocused(entry)} disabled={locked}
                    dragging={dragging === id} before={dropTarget?.columnId === column.id && dropTarget.beforeId === id}
                    status={run && step?.inputSha === entry.card.sha ? <Link to={runHref(run.id)}>
                      <StatusBadge value={stepStatuses[step.status]} />
                    </Link> : undefined}
                    onMove={() => openCardAction('move', selected)}
                    onDetails={() => openCardDetail(entry)}
                    onAdd={hasDestinations ? () => openCardAction('add', selected) : undefined}
                    onDragStart={(event) => beginDrag(event, selected)} onDragEnd={endDrag}
                  />
                })}
              </ol> : !releaseStage ? <p className="column-empty">
                {localColumn || column.location ? '沒有卡片'
                  : canCreateDefaultBatch ? '新增 release 後可指派卡片。' : '請在發佈線設定加入正式發版階段。'}
              </p> : null}
              {dropTarget?.columnId === column.id && !dropTarget.beforeId ? <div className="drop-end" aria-hidden="true" /> : null}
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

function BoardCard({ entry, focused, disabled, dragging, before, status, onMove, onAdd, onDetails,
  onDragStart, onDragEnd }: {
  entry: BoardEntry
  focused: boolean
  disabled: boolean
  dragging: boolean
  before: boolean
  status?: ReactNode
  onMove: () => void
  onAdd?: () => void
  onDetails: () => void
  onDragStart: (event: DragEvent) => void
  onDragEnd: () => void
}) {
  const { card } = entry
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
    onDetails()
  }
  return <li ref={ref} className="work-card" draggable={!disabled}
    data-entry-id={entryId(entry)} data-card-id={card.id}
    onPointerDownCapture={event => {
      pressedControl.current = event.target instanceof Element && Boolean(event.target.closest('button, a'))
    }}
    onDragStart={event => {
      if (pressedControl.current || event.target !== event.currentTarget) {
        event.preventDefault()
        return
      }
      onDragStart(event)
    }}
    onDragEnd={onDragEnd}
    onDoubleClick={(event) => {
      if (event.target instanceof Element && !event.target.closest('button, a')) openDetails()
    }}
    data-focused={focused} data-dragging={dragging} data-before={before}>
    <div className="card-top">
      <span className="card-key"><Ticket size={15} aria-hidden="true" /><span title={card.ticketKey}>{shortName(card.ticketKey ?? '待辨識')}</span></span>
      <div className="card-actions">
        <button ref={detailButton} className="icon-button" type="button" onClick={openDetails}
          aria-label={`開啟 ${name} 詳情`} aria-describedby={branchId} aria-haspopup="dialog" title={`開啟 ${name} 詳情`}>
          <List size={17} aria-hidden="true" />
        </button>
        <button className="icon-button" data-move-card type="button" disabled={disabled} onClick={onMove}
          aria-label={`移動 ${name}`} aria-haspopup="dialog" aria-describedby={branchId} title={`移動卡片 ${name}`}>
          <ArrowRightLeft size={16} aria-hidden="true" />
        </button>
        {onAdd ? <button className="icon-button" type="button" disabled={disabled} onClick={onAdd}
          aria-label={`同時發佈 ${name} 到多個欄位`} aria-haspopup="dialog" aria-describedby={branchId} title={`同時發佈 ${name} 到多個欄位`}>
          <Plus size={17} aria-hidden="true" />
        </button> : null}
      </div>
    </div>
    {card.ticketTitle || card.externalUrl ? <div className="card-ticket-title">
      {card.ticketTitle}<ExternalTicket url={card.externalUrl} ticketKey={card.ticketKey} />
    </div> : null}
    <p id={branchId} className="branch" title={card.branchRef}><GitBranch size={13} aria-hidden="true" /><span>{card.branchRef.replace(/^refs\/heads\//, '')}</span></p>
    <div className="card-meta"><GitCommitHorizontal size={14} aria-hidden="true" /><Sha value={card.sha} /><Time value={card.updatedAt} />
    </div>
    {!card.branchPresent || status ? <div className="card-status">
      {!card.branchPresent ? <Badge tone="danger">分支已刪除</Badge> : null}
      {status}
    </div> : null}
  </li>
}
