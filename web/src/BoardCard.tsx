import { ArrowRightLeft, GitBranch, MoreHorizontal, Plus } from 'lucide-react'
import { memo, useEffect, useId, useRef } from 'react'
import type { DragEvent } from 'react'
import { Link } from 'react-router'
import type { Card, MergeStepStatus } from './contracts'
import { shortName } from './displayText'
import { ExternalTicket } from './TicketTools'
import { Badge, Sha, StatusBadge, stepStatuses, Time } from './ui'
import { t, useLocale } from './i18n'

export type CardHandler = (kind: 'move' | 'add' | 'details' | 'dragstart' | 'dragend', columnId: string, id: string, event?: DragEvent) => void

export const BoardCard = memo(function BoardCard({ id, card, columnId, focused, disabled, dragging, saving, canAdd, status, runHref, onCard }: {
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
  useLocale()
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
  return <li ref={ref} className="work-card ds-card" draggable={!disabled}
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
    <div className="ds-card-top">
      <span className="card-key ds-card-key"><span title={card.ticketKey}>{shortName(card.ticketKey ?? t('common.unidentified'))}</span></span>
      <div className="ds-card-actions">
        <button className="ds-icon-button" data-move-card type="button" disabled={disabled} onClick={() => onCard('move', columnId, id)}
          aria-label={t('board.move', { name })} aria-haspopup="dialog" aria-describedby={branchId} title={t('board.moveCard2', { name })}>
          <ArrowRightLeft size={16} aria-hidden="true" />
        </button>
        {canAdd ? <button className="ds-icon-button" type="button" disabled={disabled} onClick={() => onCard('add', columnId, id)}
          aria-label={t('board.deployToMultipleColumns', { name })} aria-haspopup="dialog" aria-describedby={branchId} title={t('board.deployToMultipleColumns', { name })}>
          <Plus size={16} aria-hidden="true" />
        </button> : null}
        <button ref={detailButton} className="ds-icon-button" type="button" onClick={openDetails}
          aria-label={t('board.openDetails', { name })} aria-describedby={branchId} aria-haspopup="dialog" title={t('board.openDetails', { name })}>
          <MoreHorizontal size={16} aria-hidden="true" />
        </button>
      </div>
    </div>
    {card.ticketTitle || card.externalUrl ? <div className="ds-card-title">
      {card.ticketTitle}<ExternalTicket url={card.externalUrl} ticketKey={card.ticketKey} />
    </div> : null}
    <p id={branchId} className="branch ds-card-note" title={card.branchRef}><GitBranch size={13} aria-hidden="true" /><span>{card.branchRef.replace(/^refs\/heads\//, '')}</span></p>
    <footer className="card-meta ds-card-meta">
      {!card.branchPresent || status ? <div className="ds-card-status">
        {!card.branchPresent ? <Badge tone="danger">{t('board.branchDeleted')}</Badge> : null}
        {status && runHref ? <Link to={runHref}><StatusBadge value={stepStatuses()[status]} /></Link> : null}
      </div> : null}
      <Sha value={card.sha} /><Time value={card.updatedAt} short />
    </footer>
  </li>
})
