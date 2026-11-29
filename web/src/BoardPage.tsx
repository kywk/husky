import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRightLeft, ChevronRight, GitBranch, GripVertical, Info, Plus, RefreshCw } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { DragEvent, FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router'
import { ApiError, api } from './api'
import type { Board, BoardList, Card, MoveCard, Run } from './contracts'
import { queries } from './queries'
import { UatPanel } from './UatPanel'
import { boardUrl, runUrl, useBoard } from './routes'
import { Badge, Dialog, LoadError, Notice, Sha, StatusBadge, Time, listName, runStatuses, stepStatuses } from './ui'

interface CardSelection {
  card: Card
  list: BoardList
  revision: number
}

interface DropTarget {
  listId: string
  beforeCardId?: string
}

export function BoardPage() {
  const { board, stale } = useBoard()
  const [search] = useSearchParams()
  const focusedCard = search.get('card')
  const boardQuery = queries.board(board.workspaceId, board.id)
  const runs = useQuery(queries.runs(board.workspaceId, board.id))
  const client = useQueryClient()
  const drag = useRef<CardSelection | null>(null)
  const [dragging, setDragging] = useState<string | null>(null)
  const [dropTarget, setDropTarget] = useState<DropTarget | null>(null)
  const [moving, setMoving] = useState<CardSelection | null>(null)
  const [showUat, setShowUat] = useState(false)
  const [creating, setCreating] = useState(false)
  const [feedback, setFeedback] = useState<{ text: string; error?: boolean }>()
  const boardRuns = runs.isError ? [] : (runs.data ?? []).filter((run) => run.boardId === board.id)
  const latestRuns = new Map<string, Run>()
  for (const run of boardRuns) {
    const latest = latestRuns.get(run.listId)
    if (!latest || Date.parse(run.createdAt) > Date.parse(latest.createdAt)) latestRuns.set(run.listId, run)
  }

  async function acceptBoard(updated: Board) {
    await client.cancelQueries({ queryKey: boardQuery.queryKey, exact: true })
    if (updated.id !== board.id || updated.workspaceId !== board.workspaceId) {
      throw new Error('API 回應的看板識別碼與目前服務不符。')
    }
    client.setQueryData<Board>(boardQuery.queryKey, (current) =>
      current && current.revision > updated.revision ? current : updated,
    )
    void client.invalidateQueries({ queryKey: queries.runs(board.workspaceId, board.id).queryKey })
  }

  const move = useMutation({
    mutationFn: ({ cardId, input }: { cardId: string; input: MoveCard }) => api.moveCard(board.id, cardId, input),
    onSuccess: async (updated) => {
      await acceptBoard(updated)
      setMoving(null)
      setFeedback({ text: '已儲存卡片位置。' })
    },
    onError: async (error) => {
      if (error instanceof ApiError && error.status === 409) {
        setMoving(null)
        setFeedback({ text: '看板順序已有更新，正在重新載入。' })
        try {
          await client.refetchQueries({ queryKey: boardQuery.queryKey, exact: true }, { throwOnError: true })
          setFeedback({ text: '看板順序已有更新，已載入最新順序。請重新移動卡片。' })
        } catch {
          setFeedback({ text: '看板順序已有更新，但重新載入失敗。請重整看板後再移動。', error: true })
        }
        return
      }
      setFeedback({ text: error.message, error: true })
    },
  })
  const create = useMutation({
    mutationFn: (releaseKey: string) => api.createRelease(board.id, releaseKey),
    onSuccess: async (updated) => {
      await acceptBoard(updated)
      setCreating(false)
      setFeedback({ text: '已新增 release。' })
    },
  })
  const locked = stale || move.isPending || create.isPending

  function moveCard(selection: CardSelection, list: BoardList, beforeCardId?: string) {
    if (locked) return
    const previousIndex = selection.list.cards.findIndex(({ id }) => id === selection.card.id)
    const nextCardId = selection.list.cards[previousIndex + 1]?.id
    if (selection.list.id === list.id && nextCardId === beforeCardId && selection.revision === board.revision) {
      setMoving(null)
      return
    }
    setFeedback(undefined)
    move.mutate({
      cardId: selection.card.id,
      input: { expectedRevision: selection.revision, destinationListId: list.id, beforeCardId },
    })
  }

  function beginDrag(event: DragEvent, list: BoardList, card: Card) {
    if (locked) {
      event.preventDefault()
      return
    }
    drag.current = { card, list, revision: board.revision }
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', card.branchRef)
    setDragging(card.id)
  }

  function endDrag() {
    drag.current = null
    setDragging(null)
    setDropTarget(null)
  }

  function targetFor(event: DragEvent, list: BoardList, index?: number) {
    if (index === undefined) return undefined
    const bounds = event.currentTarget.getBoundingClientRect()
    const after = event.clientY > bounds.top + bounds.height / 2
    return list.cards.slice(index + Number(after)).find((card) => card.id !== drag.current?.card.id)?.id
  }

  function dragOver(event: DragEvent, list: BoardList, index?: number) {
    if (locked || !drag.current) return
    event.preventDefault()
    event.stopPropagation()
    event.dataTransfer.dropEffect = 'move'
    const beforeCardId = targetFor(event, list, index)
    setDropTarget((current) => current?.listId === list.id && current.beforeCardId === beforeCardId
      ? current : { listId: list.id, beforeCardId })
  }

  function drop(event: DragEvent, list: BoardList, index?: number) {
    const selection = drag.current
    if (!selection || locked) return
    event.preventDefault()
    event.stopPropagation()
    const before = targetFor(event, list, index)
    endDrag()
    moveCard(selection, list, before)
  }

  function refresh() {
    void client.invalidateQueries({ queryKey: boardQuery.queryKey })
  }

  return <div className="page-stack">
    {showUat && <Dialog title="UAT 部署資訊" onClose={() => setShowUat(false)}>
      <UatPanel board={board} runs={boardRuns} />
    </Dialog>}
    {board.syncError ? <Notice tone="warning">分支同步異常。{board.syncError}</Notice> : null}
    {runs.isError ? <LoadError error={runs.error} retry={() => void runs.refetch()} /> : null}
    <section aria-labelledby="kanban-heading">
      <div className="section-heading">
        <div>
          <h2 id="kanban-heading">工單看板</h2>
          <p>拖曳卡片或選擇「移動」，調整組版內容與順序。</p>
        </div>
        <div className="button-row">
          <button className="button" type="button" aria-haspopup="dialog" onClick={() => setShowUat(true)}>
            <Info size={16} aria-hidden="true" />UAT 部署資訊
          </button>
          <button className="button" type="button" onClick={refresh} disabled={move.isPending || create.isPending}>
            <RefreshCw size={16} aria-hidden="true" />重新整理
          </button>
          <button className="button primary" type="button" disabled={locked} onClick={() => {
            create.reset()
            setCreating(true)
          }}><Plus size={17} aria-hidden="true" />新增 release</button>
        </div>
      </div>
      {feedback ? feedback.error ? <Notice tone="danger">{feedback.text}</Notice>
        : <div role="status"><Notice tone="info">{feedback.text}</Notice></div> : null}
      {move.isPending ? <p className="muted" role="status">正在儲存位置或重新載入…</p> : null}
      {focusedCard && !board.lists.some((list) => list.cards.some(({ id }) => id === focusedCard))
        ? <Notice tone="warning">這張卡片已不在活動看板，請從工單摘要查看封存。</Notice> : null}
      <div className="kanban" role="region" aria-label="工單欄位" tabIndex={0}>
        {board.lists.map((list, index) => {
          const name = listName(list)
          const state = list.kind === 'local' ? undefined
            : board.environments[list.kind === 'release' ? 'UAT' : list.kind === 'dev' ? 'DEV' : 'SIT']
          const current = state?.state !== 'unknown' && state?.current?.listId === list.id ? state.current : null
          const active = state?.active?.listId === list.id ? state.active : null
          const queued = state?.queue.find((item) => item.listId === list.id)
          const latest = latestRuns.get(list.id)
          const runHref = (id: string) => runUrl(board.workspaceId, board.id, id)
          const columnId = `list-title-${index}`
          return <section
            className="kanban-column"
            data-kind={list.kind}
            data-target={dropTarget?.listId === list.id}
            aria-labelledby={columnId}
            key={list.id}
            onDragOver={(event) => dragOver(event, list)}
            onDrop={(event) => drop(event, list)}
          >
            <header className="column-head">
              {list.kind === 'release' && <p className="column-note">UAT 驗收批次</p>}
              <div className="column-title">
                <span className="list-dot" aria-hidden="true" />
                <h3 id={columnId}>{name}</h3><span className="count">{list.cards.length}</span>
                {list.kind === 'release' ? <Link className="icon-button" aria-label={`管理 ${name}`}
                  to={`${boardUrl(board.workspaceId, board.id)}/releases/${encodeURIComponent(list.id)}`}>
                  <ChevronRight size={17} aria-hidden="true" />
                </Link> : null}
              </div>
              {list.kind === 'local' ? <p className="column-note">分支追蹤</p> : <div className="column-status">
                {current ? <Link to={runHref(current.runId)}><Badge tone="success">
                  {list.kind === 'release' ? 'UAT 現行' : '環境現行'} #{current.runId}
                </Badge></Link> : null}
                {active ? <Link to={runHref(active.runId)}><Badge tone={state?.state === 'unknown' ? 'warning' : 'info'}>
                  #{active.runId} {state?.state === 'unknown' ? '待核對' : '部署中'}
                </Badge></Link> : null}
                {queued ? <Badge tone="info">修訂版 {queued.listRevision} 待組版</Badge> : null}
                {latest && latest.id !== active?.runId && (latest.id !== current?.runId || latest.status === 'ref_sync_pending')
                  ? <Link to={runHref(latest.id)} aria-label={`組版 #${latest.id} ${runStatuses[latest.status]?.[0] ?? ''}`}>
                    <StatusBadge value={runStatuses[latest.status]} />
                  </Link> : null}
                {state?.waitingReason ? <p className="waiting-reason">{state.waitingReason}</p> : null}
              </div>}
            </header>
            <ol className="cards">
              {list.cards.map((card, cardIndex) => {
                const step = latest?.steps.find((item) => item.cardId === card.id && item.inputSha === card.sha)
                return <BoardCard key={card.id} card={card} focused={focusedCard === card.id}
                  disabled={locked}
                  dragging={dragging === card.id}
                  before={dropTarget?.listId === list.id && dropTarget.beforeCardId === card.id}
                  run={latest && step ? { href: runHref(latest.id), status: stepStatuses[step.status] } : undefined}
                  onMove={() => {
                    move.reset()
                    setMoving({ card, list, revision: board.revision })
                  }}
                  onDragStart={(event) => beginDrag(event, list, card)}
                  onDragEnd={endDrag}
                  onDragOver={(event) => dragOver(event, list, cardIndex)}
                  onDrop={(event) => drop(event, list, cardIndex)}
                />
              })}
            </ol>
            {list.cards.length === 0 ? <p className="column-empty">沒有卡片</p> : null}
            {dropTarget?.listId === list.id && !dropTarget.beforeCardId
              ? <div className="drop-end" aria-hidden="true" /> : null}
          </section>
        })}
      </div>
    </section>
    {moving ? <MoveDialog selection={moving} lists={board.lists} locked={stale}
      busy={move.isPending} error={move.error} onClose={() => setMoving(null)} onMove={moveCard} /> : null}
    {creating ? <ReleaseDialog busy={create.isPending} error={create.error} locked={stale}
      onClose={() => setCreating(false)} onCreate={(key) => create.mutate(key)} /> : null}
  </div>
}

function BoardCard({ card, focused, disabled, dragging, before, run, onMove, ...dragEvents }: {
  card: Card
  focused: boolean
  disabled: boolean
  dragging: boolean
  before: boolean
  run?: { href: string; status: (typeof stepStatuses)[keyof typeof stepStatuses] }
  onMove: () => void
  onDragStart: (event: DragEvent) => void
  onDragEnd: () => void
  onDragOver: (event: DragEvent) => void
  onDrop: (event: DragEvent) => void
}) {
  const ref = useRef<HTMLLIElement>(null)
  useEffect(() => {
    if (focused) ref.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [focused])
  return <li ref={ref} className="work-card" draggable={!disabled}
    data-focused={focused} data-dragging={dragging} data-before={before} {...dragEvents}>
    <div className="card-top">
      <span className="card-key"><GitBranch size={15} aria-hidden="true" />{card.ticketKey ?? '待辨識'}</span>
      <button className="icon-button" type="button" disabled={disabled} onClick={onMove}
        aria-label={`移動 ${card.ticketKey ?? card.branchRef}`} title="移動卡片">
        <ArrowRightLeft size={16} aria-hidden="true" />
      </button>
    </div>
    <p className="branch">{card.branchRef}</p>
    <div className="card-meta"><Sha value={card.sha} /><Time value={card.updatedAt} />
      <GripVertical size={16} aria-hidden="true" className="drag-handle" />
    </div>
    {!card.branchPresent || run ? <div className="card-status">
      {!card.branchPresent ? <Badge tone="danger">分支已刪除</Badge> : null}
      {run ? <Link to={run.href}><StatusBadge value={run.status} /></Link> : null}
    </div> : null}
  </li>
}

function MoveDialog({ selection, lists, locked, busy, error, onClose, onMove }: {
  selection: CardSelection
  lists: BoardList[]
  locked: boolean
  busy: boolean
  error: Error | null
  onClose: () => void
  onMove: (selection: CardSelection, list: BoardList, beforeCardId?: string) => void
}) {
  const [listId, setListId] = useState(selection.list.id)
  const [before, setBefore] = useState(() => {
    const index = selection.list.cards.findIndex(({ id }) => id === selection.card.id)
    return selection.list.cards[index + 1]?.id ?? ''
  })
  const destination = lists.find((list) => list.id === listId)
  const neighbors = destination?.cards.filter((card) => card.id !== selection.card.id) ?? []
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (destination && !locked && !busy) onMove(selection, destination, before || undefined)
  }

  return <Dialog title="移動卡片" busy={busy} onClose={onClose}>
    <form className="form" onSubmit={submit}>
      <p className="branch">{selection.card.branchRef}</p>
      <label>目的欄位<select value={listId} autoFocus onChange={(event) => {
        setListId(event.target.value)
        setBefore('')
      }}>
        {lists.map((list) => <option value={list.id} key={list.id}>{listName(list)}</option>)}
      </select></label>
      <label>放置位置<select value={before} onChange={(event) => setBefore(event.target.value)}>
        <option value="">欄位末尾</option>
        {neighbors.map((card) => <option key={card.id} value={card.id}>{card.branchRef} 之前</option>)}
      </select></label>
      {error ? <Notice tone="danger">{error.message}</Notice> : null}
      <div className="form-actions">
        <button className="button" type="button" disabled={busy} onClick={onClose}>取消</button>
        <button className="button primary" disabled={busy || locked || !destination}>
          {busy ? '儲存中…' : '儲存位置'}
        </button>
      </div>
    </form>
  </Dialog>
}

function ReleaseDialog({ busy, error, locked, onClose, onCreate }: {
  busy: boolean
  error: Error | null
  locked: boolean
  onClose: () => void
  onCreate: (key: string) => void
}) {
  const [key, setKey] = useState('')
  const releaseKey = key.trim()
  return <Dialog title="新增 release" busy={busy} onClose={onClose}>
    <form className="form" onSubmit={(event) => {
      event.preventDefault()
      if (releaseKey && !busy && !locked) onCreate(releaseKey)
    }}>
      <label>Release 識別碼<input autoFocus required placeholder="20261205" value={key}
        onChange={(event) => setKey(event.target.value)} /></label>
      {error ? <Notice tone="danger">{error.message}</Notice> : null}
      <div className="form-actions">
        <button className="button" type="button" disabled={busy} onClick={onClose}>取消</button>
        <button className="button primary" disabled={busy || locked || !releaseKey}>{busy ? '建立中…' : '建立 release'}</button>
      </div>
    </form>
  </Dialog>
}
