import { useEffect, useEffectEvent, useRef, useState, type DragEvent, type RefObject } from 'react'
import { insertionIndex } from './cardPlacement'
import { entryId, type BoardColumn, type CardSelection } from './lineBoard'

interface DropTarget {
  columnId: string
  beforeId?: string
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
  const [dropTarget, setDropTarget] = useState<DropTarget | null>(null)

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
      if (card.getAttribute('data-card-id') !== selected.entry.card.id) {
        return card.getAttribute('data-entry-id') ?? undefined
      }
    }
    return undefined
  }

  function canDrop(column: BoardColumn) {
    return !locked && (Boolean(column.location) || column.id === localId)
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

  function dragLeave(event: DragEvent<HTMLElement>, column: BoardColumn) {
    if (event.relatedTarget instanceof Node && event.currentTarget.contains(event.relatedTarget)) return
    setDropTarget(current => current?.columnId === column.id ? null : current)
  }

  return { dragging, dropTarget, beginDrag, endDrag, dragOver, dragLeave, drop }
}
