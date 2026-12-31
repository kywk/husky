import { ChevronRight, SlidersHorizontal } from 'lucide-react'
import type { DragEvent, ReactNode } from 'react'
import { Link } from 'react-router'
import { BoardCard } from './BoardCard'
import type { CardHandler } from './BoardCard'
import type { Board, BoardRunSummary } from './contracts'
import type { DeploymentTarget, ReleaseBatch } from './deploymentLineContracts'
import { compactId, shortName } from './displayText'
import { entryId } from './lineBoard'
import type { BoardColumn, BoardEntry } from './lineBoard'
import { boardEnvironmentsUrl, boardUrl, lineSettingsUrl, runUrl } from './routes'
import { Badge, HotfixBadge, runStatuses, StatusBadge } from './ui'
import { t, waitingText } from './i18n'

const laneInks: Record<string, string> = { dev: 'blue', sit: 'amber', uat: 'green', release: 'green' }

export function KanbanColumn({
  titleId, column, localColumn, board, lineId, target, run, locked, dragging, savingCardId, canAdd, canCreateBatch,
  isFocused, summary, onCard, onTarget, onTargetSettings, onDragOver, onDrop, onDragLeave,
}: {
  titleId: string
  column: BoardColumn
  localColumn: boolean
  board: Board
  lineId: string
  target?: DeploymentTarget
  run?: BoardRunSummary['lists'][number]
  locked: boolean
  dragging: string | null
  savingCardId?: string
  canAdd: boolean
  canCreateBatch: boolean
  /** 只有含聚焦卡片的欄位會收到。 */
  isFocused?: (entry: BoardEntry) => boolean
  summary: (lineId: string, stageId: string) => ReactNode
  onCard: CardHandler
  onTarget: (dialog: { id: string; title: string }) => void
  onTargetSettings: (targetId: string) => void
  onDragOver: (event: DragEvent<HTMLElement>) => void
  onDrop: (event: DragEvent<HTMLElement>) => void
  onDragLeave: (event: DragEvent<HTMLElement>) => void
}) {
  const list = column.legacyList
  const state = column.legacyEnvironment ? board.environments[column.legacyEnvironment] : undefined
  const current = list && state?.state !== 'unknown' && state?.current?.listId === list.id ? state.current : null
  const active = list && state?.active?.listId === list.id ? state.active : null
  const queued = list ? state?.queue.find((item) => item.listId === list.id) : undefined
  const steps = new Map(run?.steps.map((step) => [step.cardId, step]))
  const batch = column.batch
  const releaseStage = column.stage?.kind === 'release'
  const kind = batch ? 'release' : column.stage?.id ?? 'local'
  const count = column.releaseBatches?.length ?? column.entries.length
  const runHref = (id: string) => runUrl(board.workspaceId, board.id, id)
  const releaseHref = (id: string) => `${boardUrl(board.workspaceId, board.id)}/releases/${encodeURIComponent(id)}`
  const settings = localColumn ? `${boardUrl(board.workspaceId, board.id)}/settings`
    : lineSettingsUrl(board.workspaceId, board.id, { line: lineId, stage: column.stage?.id })
  return <section className="kanban-column ds-lane" aria-labelledby={titleId} tabIndex={-1} data-empty={!column.entries.length}
    data-column-id={column.id} data-kind={kind} data-ink={laneInks[kind]}
    onDragOver={onDragOver} onDrop={onDrop}
    onDragLeave={onDragLeave}>
    <header className="ds-lane-head">
      <div className="ds-lane-title">
        <h3 id={titleId} title={column.name} aria-label={column.name}>
          {batch ? <>release/<wbr />{shortName(batch.releaseKey)}</> : localColumn ? 'LOCAL' : shortName(column.name)}
        </h3>
        <span className="ds-lane-count" aria-label={releaseStage ? t('board.releaseBatchCount', { count }) : t('board.ticketCount2', { count })}>{count}</span>
        {target ? <button className="ds-icon-button" type="button" aria-haspopup="dialog"
          aria-label={t('board.columnSettings', { name: column.name })} title={t('board.columnSettings2')} onClick={(event) => { event.currentTarget.focus(); onTargetSettings(target.id) }}>
          <SlidersHorizontal size={16} aria-hidden="true" />
        </button> : <Link className="ds-icon-button" aria-label={t('board.columnSettings', { name: column.name })} title={t('board.columnSettings2')} to={settings}>
          <SlidersHorizontal size={16} aria-hidden="true" />
        </Link>}
        {batch ? <Link className="ds-icon-button" aria-label={t('board.manage', { name: column.name })} to={releaseHref(batch.id)}>
          <ChevronRight size={16} aria-hidden="true" />
        </Link> : null}
      </div>
      {batch?.priority === 'hotfix' ? <p className="column-note"><HotfixBadge /></p> : null}
      {localColumn ? <p className="column-note"><Link to={boardEnvironmentsUrl(board.workspaceId, board.id, 'LOCAL')}>{t('board.localBranchTracking')}</Link></p> : null}
      {target ? <button className="target-button" type="button" aria-haspopup="dialog"
        aria-label={t('board.viewDeploymentTargetFor', { name: target.name, detail: batch ? t('board.acceptanceBatch') : '', name2: column.name })} onClick={() => onTarget({
          id: target.id, title: t('board.deploymentDetails2', { name: target.name }),
        })}><span title={target.name}>{shortName(target.name)}</span>{batch ? t('board.acceptanceBatch') : ''}</button> : null}
      {column.legacyEnvironment ? <div className="column-status">
        {current ? <Link to={runHref(current.runId)}><Badge tone="success">
          {batch ? t('board.currentInUat') : t('board.currentInEnvironment')} #{compactId(current.runId)}
        </Badge></Link> : null}
        {active ? <Link to={runHref(active.runId)}><Badge tone={state?.state === 'unknown' ? 'warning' : 'info'}>
          #{compactId(active.runId)} {state?.state === 'unknown' ? t('common.unverified') : t('common.deploying')}
        </Badge></Link> : null}
        {queued ? <Badge tone="info">{t('board.revisionWaitingToBuild', { listRevision: queued.listRevision })}</Badge> : null}
        {run && run.id !== active?.runId && (run.id !== current?.runId || run.status === 'ref_sync_pending')
          ? <Link to={runHref(run.id)} aria-label={t('board.build', { id: run.id, value: runStatuses()[run.status]?.[0] ?? '' })}>
            <StatusBadge value={runStatuses()[run.status]} />
          </Link> : null}
        {state?.waitingReason ? <p className="waiting-reason">{waitingText(state)}</p> : null}
      </div> : null}
      {!localColumn && column.stage && column.stage.kind !== 'tracking' && summary(lineId, column.stage.id)}
    </header>
    {column.releaseBatches ? <ReleaseBatchLinks batches={column.releaseBatches} href={releaseHref} /> : null}
    {column.entries.length ? <ol role="list" className="cards ds-cards">
      {column.entries.map((entry) => {
        const id = entryId(entry)
        const step = steps.get(entry.card.id)
        return <BoardCard key={id} id={id} card={entry.card} columnId={column.id} onCard={onCard}
          focused={isFocused?.(entry) ?? false} disabled={locked}
          dragging={dragging === id}
          saving={savingCardId === entry.card.id} canAdd={canAdd}
          status={run && step?.inputSha === entry.card.sha ? step.status : undefined}
          runHref={run && step?.inputSha === entry.card.sha ? runHref(run.id) : undefined}
        />
      })}
    </ol> : !releaseStage ? <p className="ds-empty">
      {localColumn || column.location ? t('board.noCards')
        : canCreateBatch ? t('board.addReleaseToAssignCards') : t('board.addProductionReleaseStageIn')}
    </p> : null}
  </section>
}

function ReleaseBatchLinks({ batches, href }: { batches: ReleaseBatch[]; href: (id: string) => string }) {
  return batches.length ? <ul className="release-batch-links">{batches.map((batch) => <li key={batch.id}>
    <Link to={href(batch.id)}>release/{batch.releaseKey}</Link>{batch.priority === 'hotfix' ? <> <HotfixBadge /></> : null}
  </li>)}</ul> : <p className="ds-empty">{t('board.noReleaseBatches')}</p>
}
