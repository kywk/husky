import { useState } from 'react'
import type { ReactNode } from 'react'
import type { CreateRelease, DeploymentLine } from './deploymentLineContracts'
import { entryId, verificationStages } from './lineBoard'
import type { BoardColumn, CardSelection } from './lineBoard'
import { Dialog, Notice } from './ui'

interface DialogState {
  busy: boolean
  error: Error | null
  locked: boolean
  onClose: () => void
}

export interface LineDestinations {
  line: DeploymentLine
  columns: BoardColumn[]
}

function Actions({ busy, locked, onClose, children, pendingLabel }: Omit<DialogState, 'error'> & {
  children: ReactNode
  pendingLabel?: string
}) {
  return <div className="form-actions">
    <button className="button" type="button" onClick={onClose} disabled={busy}>取消</button>
    <button className="button primary" type="submit" disabled={busy || locked}>
      {busy ? pendingLabel ?? '儲存中…' : children}
    </button>
  </div>
}

export function MoveDialog({ selection, groups, local, busy, error, locked, onClose, onMove }: DialogState & {
  selection: CardSelection
  groups: LineDestinations[]
  local: BoardColumn
  onMove: (selection: CardSelection, column: BoardColumn, beforeId?: string) => void
}) {
  const [destinationId, setDestinationId] = useState(selection.columnId)
  const [before, setBefore] = useState(selection.nextId ?? '')
  const destination = destinationId === local.id ? local : groups.flatMap(({ columns }) => columns)
    .find(({ id }) => id === destinationId)
  const returningToLocal = destination?.id === local.id && Boolean(selection.entry.assignment)
  const neighbors = (destination?.entries ?? []).filter(({ card }) => card.id !== selection.entry.card.id)
  return <Dialog title="移動卡片" busy={busy} onClose={onClose}>
    <form className="form" onSubmit={(event) => {
      event.preventDefault()
      if (destination && !locked && !busy) onMove(selection, destination, before || undefined)
    }}>
      <p className="branch">{selection.entry.card.branchRef}</p>
      <label>目的欄位<select name="destination" value={destination ? destinationId : ''} required autoFocus
        disabled={busy} onChange={(event) => { setDestinationId(event.target.value); setBefore('') }}>
        {!destination ? <option value="" disabled>請選擇欄位</option> : null}
        <option value={local.id}>local</option>
        {groups.filter(({ columns }) => columns.length).map(({ line, columns }) => <optgroup key={line.id} label={line.name}>
          {columns.map((column) => <option key={column.id} value={column.id}>{column.name}</option>)}
        </optgroup>)}
      </select></label>
      {returningToLocal ? <p className="muted">移回 local 會移除所選指派。卡片全部取消指派後會回到共用收件區。</p>
        : <label>放置位置<select name="position" value={before} disabled={busy}
          onChange={(event) => setBefore(event.target.value)}>
          <option value="">欄位末尾</option>
          {neighbors.map((entry) => <option key={entryId(entry)} value={entryId(entry)}>{entry.card.branchRef} 之前</option>)}
        </select></label>}
      {error ? <Notice tone="danger">{error.message}</Notice> : null}
      <Actions busy={busy} locked={locked || !destination} onClose={onClose}>儲存位置</Actions>
    </form>
  </Dialog>
}

export function AddAssignmentsDialog({ selection, groups, busy, error, locked, onClose, onAdd }: DialogState & {
  selection: CardSelection
  groups: LineDestinations[]
  onAdd: (selection: CardSelection, columns: BoardColumn[]) => void
}) {
  const [selected, setSelected] = useState<string[]>([])
  const columnsForCard = groups.map(({ line, columns }) => ({
    line,
    columns: columns.map((column) => ({ column, assigned: column.entries.some(({ card }) => card.id === selection.entry.card.id) })),
  })).filter(({ columns }) => columns.length)
  const destinations = columnsForCard.flatMap(({ columns }) => columns.filter(({ column, assigned }) =>
    !assigned && selected.includes(column.id),
  ).map(({ column }) => column))

  return <Dialog title="同時發佈到…" busy={busy} onClose={onClose}>
    <form className="form" onSubmit={(event) => {
      event.preventDefault()
      if (!locked && !busy && destinations.length) onAdd(selection, destinations)
    }}>
      <p className="branch">{selection.entry.card.branchRef}</p>
      {columnsForCard.length ? columnsForCard.map(({ line, columns }) => <fieldset key={line.id}
        className="assignment-choices" disabled={busy || locked}>
        <legend>{line.name}</legend>
        {columns.map(({ column, assigned }) => <label className="checkbox-label" key={column.id}>
          <input type="checkbox" name="destination" value={column.id} disabled={assigned}
            checked={assigned || selected.includes(column.id)} onChange={(event) => {
              const checked = event.target.checked
              setSelected((current) => checked ? [...current, column.id] : current.filter((id) => id !== column.id))
            }} />
          <span>{column.name}{assigned ? <small className="muted">已指派</small> : null}</span>
        </label>)}
      </fieldset>) : <p className="muted">目前沒有可指派的欄位。</p>}
      {error ? <Notice tone="danger">{error.message}</Notice> : null}
      <Actions busy={busy} locked={locked || destinations.length === 0} onClose={onClose}>
        {destinations.length ? `新增 ${destinations.length} 筆指派` : '新增指派'}
      </Actions>
    </form>
  </Dialog>
}

export function ReleaseDialog({ busy, error, locked, scope, onClose, onCreate }: DialogState & {
  scope?: { line: DeploymentLine; revision: number }
  onCreate: (input: CreateRelease) => void
}) {
  const [key, setKey] = useState('')
  const [stage, setStage] = useState('')
  const [releaseStage, setReleaseStage] = useState('')
  const deploymentStages = scope ? verificationStages(scope.line) : []
  const stageId = stage || deploymentStages[0]?.id || ''
  const sourceIndex = scope?.line.stages.findIndex(({ id }) => id === stageId) ?? -1
  const releaseStages = scope?.line.stages.slice(sourceIndex + 1).filter(({ kind }) => kind === 'release') ?? []
  const releaseStageId = releaseStages.some(({ id }) => id === releaseStage) ? releaseStage : releaseStages[0]?.id ?? ''
  const releaseKey = key.trim()
  return <Dialog title="新增 release" busy={busy} onClose={onClose}>
    <form className="form" onSubmit={(event) => {
      event.preventDefault()
      if (!releaseKey || busy || locked) return
      if (!scope) onCreate({ releaseKey })
      else if (stageId && releaseStageId) onCreate({ releaseKey, expectedRevision: scope.revision,
        lineId: scope.line.id, stageId, releaseStageId })
    }}>
      <label>Release 識別碼<input autoFocus required name="releaseKey" placeholder="20261205" value={key}
        onChange={(event) => setKey(event.target.value)} /></label>
      {scope ? <>
        <p className="muted">部署線 {scope.line.name}</p>
        <label>驗收階段<select name="stageId" value={stageId} onChange={(event) => setStage(event.target.value)} required>
          {deploymentStages.map((item) => <option value={item.id} key={item.id}>{item.name}</option>)}
        </select></label>
        <label>正式發版階段<select name="releaseStageId" value={releaseStageId} onChange={(event) => setReleaseStage(event.target.value)} required>
          {releaseStages.map((item) => <option value={item.id} key={item.id}>{item.name}</option>)}
        </select></label>
      </> : null}
      {error ? <Notice tone="danger">{error.message}</Notice> : null}
      <Actions busy={busy} locked={locked} onClose={onClose} pendingLabel="建立中…">建立 release</Actions>
    </form>
  </Dialog>
}
