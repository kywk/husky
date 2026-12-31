import { useEffect, useEffectEvent, useRef, useState, type DragEvent, type RefObject } from 'react'
import { insertionIndex } from './cardPlacement'
import { entryId, type BoardColumn, type CardSelection } from './lineBoard'

interface DropTarget {
  lane: HTMLElement
  before?: HTMLElement
}

// Hover feedback is transient. Only the old and new insertion points need to
// change during a drag. React still owns the card order and the actual move.
function clearIndicator(target: DropTarget | null) {
  if (!target) return
  delete target.lane.dataset.target
  delete target.lane.dataset.drop
  if (target.before) delete target.before.dataset.before
}

function edgeScroll(point: number, start: number, end: number) {
  if (point < start || point > end || start >= end) return 0
  const edge = Math.min(48, (end - start) / 3)
  if (point < start + edge) return -Math.ceil(14 * (1 - (point - start) / edge))
  if (point > end - edge) return Math.ceil(14 * (1 - (end - point) / edge))
  return 0
}

interface DragOptions {
  laneRegion: RefObject<HTMLDivElement | null>
  columns: BoardColumn[]
  localId?: string
  locked: boolean
  isNoOp: (selected: CardSelection, column: BoardColumn, beforeId?: string) => boolean
  moveCard: (selected: CardSelection, column: BoardColumn, beforeId?: string) => void
}

export function useBoardDrag({ laneRegion, columns, localId, locked, isNoOp, moveCard }: DragOptions) {
  const drag = useRef<CardSelection | null>(null)
  const [dragging, setDragging] = useState<string | null>(null)
  const indicator = useRef<DropTarget | null>(null)

  function showIndicator(next: DropTarget | null) {
    const previous = indicator.current
    if (previous?.lane === next?.lane && previous?.before === next?.before) return
    clearIndicator(previous)
    indicator.current = next
    if (next) {
      next.lane.dataset.drop = ''
      next.lane.dataset.target = next.before ? 'before' : 'end'
      if (next.before) next.before.dataset.before = 'true'
    }
  }

  const scrollDrag = useEffectEvent((x: number, y: number) => {
    const region = laneRegion.current
    const body = region?.closest<HTMLElement>('.workspace-body')
    const viewport = body && body.scrollHeight > body.clientHeight ? body : null
    const root = viewport ?? document.scrollingElement
    const selected = drag.current
    if (!region || !root || !selected) return
    const bounds = region.getBoundingClientRect()
    if (x < bounds.left || x > bounds.right || y < bounds.top || y > bounds.bottom) return
    const left = region.scrollLeft
    const top = root.scrollTop
    region.scrollLeft += edgeScroll(x, bounds.left, bounds.right)
    const frame = viewport?.getBoundingClientRect()
    root.scrollTop += edgeScroll(y, frame?.top ?? 0, frame?.bottom ?? window.innerHeight)
    if (left === region.scrollLeft && top === root.scrollTop) return
    const lane = document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-column-id]')
    const column = lane && columns.find(({ id }) => lane.dataset.columnId === id)
    if (lane && column && canDrop(column)) markTarget(lane, column, selected, y)
    else showIndicator(null)
  })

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
      clearIndicator(indicator.current)
      indicator.current = null
    }
  }, [dragging])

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
    showIndicator(null)
  }

  function beforeEntry(lane: HTMLElement, selected: CardSelection, column: BoardColumn, y: number) {
    if (column.id === localId && selected.entry.assignment) return undefined
    const list = Array.from(lane.children).find((child) => child.classList.contains('cards'))
    if (!list) return undefined
    const cards = list.children
    const count = cards.length
    const start = insertionIndex(count, y, index => {
      const bounds = cards[index].getBoundingClientRect()
      return bounds.top + bounds.height / 2
    })
    for (let index = start; index < count; index++) {
      const card = cards[index]
      if (card instanceof HTMLElement && card.dataset.cardId !== selected.entry.card.id) {
        return card
      }
    }
    return undefined
  }

  function canDrop(column: BoardColumn) {
    return !locked && (Boolean(column.location) || column.id === localId)
  }

  function markTarget(lane: HTMLElement, column: BoardColumn, selected: CardSelection, y: number) {
    const before = beforeEntry(lane, selected, column, y)
    showIndicator(isNoOp(selected, column, before?.dataset.entryId) ? null : { lane, before })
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
    const beforeId = beforeEntry(event.currentTarget, selected, column, event.clientY)?.dataset.entryId
    endDrag()
    moveCard(selected, column, beforeId)
  }

  function dragLeave(event: DragEvent<HTMLElement>) {
    if (event.relatedTarget instanceof Node && event.currentTarget.contains(event.relatedTarget)) return
    if (indicator.current?.lane === event.currentTarget) showIndicator(null)
  }

  return { dragging, beginDrag, endDrag, dragOver, dragLeave, drop }
}
