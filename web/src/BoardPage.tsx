import { useSummary } from './plugins/Summary'
import './board-workspace.css'
import { createPortal } from 'react-dom'
import { compactId } from './displayText'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, CircleCheck, Layers, Plus, RadioTower, RefreshCw } from 'lucide-react'
import { useCallback, useDeferredValue, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import type { DragEvent } from 'react'
import { useSearchParams } from 'react-router'
import { isUnavailable } from './api'
import type { CardHandler } from './BoardCard'
import { AddAssignmentsDialog, MoveDialog, ReleaseDialog } from './BoardCardDialogs'
import { KanbanColumn } from './BoardColumn'
import { BoardSyncNotice } from './BoardSyncNotice'
import { previewPlacement } from './cardPlacement'
import { useBoardWrites } from './useBoardWrites'
import { useBoardDrag } from './useBoardDrag'

import { DeploymentLineTabs } from './DeploymentLineTabs'
import { buildBoardColumns, entryId, filterColumns, isReleaseBatchStage, selectBoardLine, verificationStages } from './lineBoard'
import type { BoardColumn, BoardEntry, CardSelection } from './lineBoard'
import { queries } from './queries'
import { useBoard } from './routes'
import { DeploymentInfoDialog } from './TargetPanel'
import { TargetSettingsDialog } from './TargetSettingsDialog'
import { LoadError, Loading, Notice } from './ui'
import { t } from './i18n'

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
  const activeLine = useMemo(() => data && selectBoardLine(data, requestedLine, focusedCard, focusedAssignment),
    [data, requestedLine, focusedCard, focusedAssignment])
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

  if (lines.isPending) return <Loading label={t('board.loadingReleaseLines')} />
  if (lines.isError && (!lines.data || isUnavailable(lines.error))) {
    return <LoadError error={lines.error} retry={() => void lines.refetch()} />
  }
  if (!placements || !data) return null
  const { local, byLine } = placements
  if (!activeLine) return <Notice tone="warning">{t('board.thisBoardHasNoRelease')}</Notice>

  const filtering = Boolean(term || abnormal)
  const columns = filtering ? filterColumns(allColumns, { term, abnormal, runs: latest }) : allColumns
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

  return <div className="page-stack board-workspace">
    {detailActions && positions.length ? createPortal(<>
      <div className="button-row">
        {positions.map(({ selected, column }) => {
          const line = data.lines.find(line => line.id === column.location?.lineId)
          return <button key={entryId(selected.entry)} className="button" disabled={locked} aria-haspopup="dialog"
            onClick={() => openCardAction('move', selected)}>
            {t('board.moveCard', { detail: positions.length > 1 ? ` · ${line?.name} / ${column.name}` : '' })}
          </button>
        })}
        {hasDestinations ? <button className="button" disabled={locked} aria-haspopup="dialog"
          onClick={() => openCardAction('add', positions[0].selected)}>{t('board.deployToMultiple')}</button> : null}
      </div>
      {feedback ? <p role="status">{feedback.text}</p> : null}
    </>, detailActions) : null}
    {lines.isError ? <LoadError error={lines.error} retry={() => void refresh()} /> : null}
    {runSummary.isError ? <LoadError error={runSummary.error} retry={() => void runSummary.refetch()} /> : null}
    <section aria-labelledby="kanban-heading">
      <h2 className="visually-hidden" id="kanban-heading">{t('board.ticketBoard')}</h2>
      <div role="status">
        {feedback && !feedback.error && !feedback.transient ? <Notice tone="info">{feedback.text}</Notice> : null}
        {place.isPending ? <p className="board-toast">{t('board.savingPositionOrReloading')}</p>
          : feedback?.transient ? <p className="board-toast" data-tone="success"><CircleCheck size={17} aria-hidden="true" />{feedback.text}</p> : null}
      </div>
      {feedback?.error && !action ? <Notice tone="danger">{feedback.text}</Notice> : null}
      {focusedCard && !detailOpen && !placements.sourceCards.has(focusedCard)
        ? <Notice tone="warning">{t('board.thisCardIsNoLonger')}</Notice> : null}
      <DeploymentLineTabs lines={data.lines} active={activeLine.id} onSelect={selectLine} tools={
        <div className="lane-tools ds-toolbar-end">
          <input ref={filterInput} type="search" aria-label={t('board.searchTicketOrBranch')} placeholder={t('board.searchTicketOrBranch')} value={filter}
            onChange={event => setFilter(event.target.value)} />
          <label className="ds-check" title={t('board.mergeConflictOrDeletedBranch')}>
            <input type="checkbox" aria-label={t('board.onlyShowIssuesConflictsOr')} checked={abnormal} onChange={event => setAbnormal(event.target.checked)} />
            {t('board.issuesOnly')}
          </label>
          {filtering ? <>
            <span role="status">{t('board.ofMatch', { countCards: countCards(columns), countCards2: countCards(allColumns) })}</span>
            <button className="button" onClick={() => {
              setFilter('')
              setAbnormal(false)
              filterInput.current?.focus()
            }}>{t('board.clearFilters')}</button>
          </> : null}
          {occupiedLanes > 0 ? <label className="ds-check">
            <input type="checkbox" checked={onlyOccupied} onChange={(event) => setOnlyOccupied(event.target.checked)} />
            {t('board.hideEmpty')}
          </label> : null}
          <details className="lane-directory" onKeyDown={(event) => {
            if (event.key === 'Escape' && event.currentTarget.open) {
              event.currentTarget.open = false
              event.currentTarget.querySelector('summary')?.focus()
            }
          }}>
            <summary><Layers size={16} aria-hidden="true" />{t('board.goToColumn')}<ChevronDown size={14} aria-hidden="true" /></summary>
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
                ? t('board.batchCount', { count: column.releaseBatches.length }) : t('board.ticketCount', { count: column.entries.length })}</span></button>
            </li>)}</ul>
          </details>
        <div className="button-row">
          {uatTarget ? <button className="button" type="button" aria-haspopup="dialog"
            onClick={() => setTargetDialog({ id: uatTarget.id, get title() { return t('board.uatDeploymentDetails') } })}>
            <RadioTower size={16} aria-hidden="true" />UAT{' '}
            {uatState ? <span className="board-uat-state" data-state={uatState}>
              {{ empty: t('common.noDeployment'), confirmed: t('common.deploymentVerified'), deploying: t('common.deploying'), unknown: t('common.unverified') }[uatState]}
            </span> : null}{' '}<span className={uatState ? 'visually-hidden' : undefined}>{t('board.deploymentDetails')}</span>
          </button> : null}
          <button className="button" type="button" aria-label={t('board.refresh')} title={t('board.refresh')} disabled={place.isPending || create.isPending} onClick={() => {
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
            <Plus size={16} aria-hidden="true" />{t('board.addRelease')}
          </button> : null}
        </div>
        </div>
      }>
        {filtering && !occupiedLanes ? <p className="muted">{t('board.noMatchingTicketsChangeKeyword')}</p> : null}
        <div data-only-occupied={onlyOccupied && occupiedLanes > 0} ref={laneRegion} className="kanban ds-board" role="region" aria-label={t('board.ticketColumns')} tabIndex={0}>
          {columns.map((column, index) => <KanbanColumn key={column.id} titleId={`list-title-${index}`} column={column} localColumn={column.id === local.id} board={board}
            lineId={activeLine.id} target={column.stage?.targetId ? targets.get(column.stage.targetId) : undefined}
            run={column.legacyList && latest.get(column.legacyList.id)} locked={locked} dragging={dragging}
            savingCardId={pendingChange?.cardId} canAdd={hasDestinations} canCreateBatch={canCreateDefaultBatch}
            isFocused={focusedColumn === column ? isFocused : undefined} summary={summary} onCard={onCard}
            onTarget={setTargetDialog} onTargetSettings={setSettingsTargetId}
            onDragOver={(event) => dragOver(event, column)} onDrop={(event) => drop(event, column)} onDragLeave={dragLeave} />)}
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
