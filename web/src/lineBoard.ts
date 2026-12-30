import type { Board, BoardList, BoardRunSummary, Card, Environment } from './contracts'
import type {
  AssignmentLocation, DeploymentAssignment, DeploymentLine, DeploymentLines, DeploymentStage, ReleaseBatch, ReleaseBatchScope,
} from './deploymentLineContracts'

export interface BoardEntry {
  card: Card
  assignment?: DeploymentAssignment
}

export interface BoardColumn {
  id: string
  name: string
  entries: BoardEntry[]
  stage?: DeploymentStage
  location?: AssignmentLocation
  batch?: ReleaseBatch
  releaseBatches?: ReleaseBatch[]
  legacyList?: BoardList
  legacyEnvironment?: Environment
}

export interface CardSelection {
  entry: BoardEntry
  columnId: string
  nextId?: string
  revision: number
  boardRevision: number
}

export function entryId(entry: BoardEntry) {
  return entry.assignment?.id ?? entry.card.id
}

const columnId = ({ lineId, stageId, releaseListId }: AssignmentLocation) =>
  `${lineId}/${stageId}${releaseListId ? `/${releaseListId}` : ''}`

export function isReleaseBatchStage(lineId: string, stage: DeploymentStage) {
  return lineId === 'default' && stage.id === 'uat'
}

export function verificationStages(line: DeploymentLine) {
  const lastRelease = line.stages.map(({ kind }) => kind).lastIndexOf('release')
  return lastRelease < 0 ? [] : line.stages.slice(0, lastRelease).filter(({ kind }) => kind === 'deploy')
}

export function batchScope(batch: ReleaseBatch): ReleaseBatchScope {
  return {
    lineId: batch.lineId || 'default',
    stageId: batch.stageId || 'uat',
    releaseStageId: batch.releaseStageId || 'release',
  }
}

// Preserve API order. A target can be shared by several lines, and the same
// stage ID can refer to different targets on different lines.
export function batchesByTarget(data: Pick<DeploymentLines, 'lines' | 'releaseBatches'>) {
  const targets = new Map(data.lines.map((line) => [
    line.id, new Map(line.stages.map((stage) => [stage.id, stage.targetId])),
  ]))
  type Group = { verification: ReleaseBatch[]; release: ReleaseBatch[] }
  const groups = new Map<string, Group>()
  for (const batch of data.releaseBatches) {
    const { lineId, stageId, releaseStageId } = batchScope(batch)
    const stages = targets.get(lineId)
    for (const [kind, id] of [['verification', stageId], ['release', releaseStageId]] as const) {
      const targetId = stages?.get(id)
      if (!targetId) continue
      const group: Group = groups.get(targetId) ?? { verification: [], release: [] }
      group[kind].push(batch)
      groups.set(targetId, group)
    }
  }
  return groups
}

export function legacyEnvironment(targetId?: string): Environment | undefined {
  switch (targetId) {
    case 'dev': return 'DEV'
    case 'sit': return 'SIT'
    case 'uat': return 'UAT'
  }
}

export function selectBoardLine(
  data: DeploymentLines, requestedLine: string | null, focusedCard: string | null, focusedAssignment: string | null,
) {
  const first = data.lines[0]
  if (data.lines.length < 2) return first
  const requested = data.lines.find(line => line.id === requestedLine)
  if (requested) return requested
  if (!focusedCard) return first

  // 指派順序不代表發佈線優先序。同一卡片可能同時出現在多條線。
  const assigned = new Set<string>()
  for (const assignment of data.assignments) {
    if (assignment.cardId === focusedCard && (!focusedAssignment || assignment.id === focusedAssignment)) {
      if (assignment.lineId === first.id) return first
      assigned.add(assignment.lineId)
    }
  }
  return data.lines.find(line => assigned.has(line.id)) ?? first
}

export function buildBoardColumns(board: Board, data: DeploymentLines) {
  const sourceCards = new Map(board.lists.flatMap((list) => list.cards.map((card) => [card.id, card] as const)))
  const assigned = new Set(data.assignments.map(({ cardId }) => cardId))
  const entries = new Map<string, { card: Card; assignment: DeploymentAssignment }[]>()
  for (const assignment of data.assignments) {
    const card = sourceCards.get(assignment.cardId)
    if (!card) continue
    const key = columnId(assignment)
    const entry = { card, assignment }
    const column = entries.get(key)
    if (column) column.push(entry)
    else entries.set(key, [entry])
  }
  const lists = new Map(board.lists.map((list) => [list.id, list]))
  const localList = lists.get(data.localListId)
  const local: BoardColumn = {
    id: data.localListId, name: 'local', legacyList: localList,
    entries: (localList?.cards ?? []).filter(({ id }) => !assigned.has(id)).map((card) => ({ card })),
  }
  const batches = [...data.releaseBatches].sort((a, b) => a.position - b.position)
  const deployBatches = new Map<string, ReleaseBatch[]>()
  const releaseBatches = new Map<string, ReleaseBatch[]>()
  function indexBatch(index: Map<string, ReleaseBatch[]>, key: string, batch: ReleaseBatch) {
    const group = index.get(key)
    if (group) group.push(batch)
    else index.set(key, [batch])
  }
  for (const batch of batches) {
    const scope = batchScope(batch)
    indexBatch(deployBatches, columnId(scope), batch)
    indexBatch(releaseBatches, columnId({ lineId: scope.lineId, stageId: scope.releaseStageId }), batch)
  }
  const byLine = new Map(data.lines.map((line) => [line.id, line.stages.flatMap((stage): BoardColumn[] => {
    const location = { lineId: line.id, stageId: stage.id }
    const batchStage = isReleaseBatchStage(line.id, stage)
    const kind = line.id === 'default' && stage.kind === 'deploy' && stage.id === stage.targetId
      ? legacyEnvironment(stage.targetId) : undefined
    function column(batch?: ReleaseBatch): BoardColumn {
      const destination = batch ? { ...location, releaseListId: batch.id } : location
      const id = columnId(destination)
      return {
        id, stage, batch,
        name: batch ? `release/${batch.releaseKey}` : stage.name,
        location: stage.kind !== 'release' && (!batchStage || batch) ? destination : undefined,
        entries: (entries.get(id) ?? []).sort((a, b) => a.assignment.position - b.assignment.position),
        releaseBatches: stage.kind === 'release' ? releaseBatches.get(id) ?? [] : undefined,
        legacyEnvironment: kind,
        legacyList: batch ? lists.get(batch.id) : kind && !batchStage
          ? board.lists.find((list) => list.kind === stage.id) : undefined,
      }
    }
    const stageBatches = stage.kind === 'deploy' ? deployBatches.get(columnId(location)) ?? [] : []
    return batchStage && stageBatches.length ? stageBatches.map(column) : [column(), ...stageBatches.map(column)]
  })]))
  return { local, byLine, sourceCards }
}

export type RunsByList = ReadonlyMap<string, BoardRunSummary['lists'][number]>

/** 異常指分支已刪除，或目前 SHA 在最新組版發生衝突。卡片更新後不再沿用舊衝突。 */
export function filterColumns(columns: BoardColumn[], { term, abnormal, runs }: { term: string; abnormal: boolean; runs: RunsByList }) {
  return columns.map((column) => {
    const run = column.legacyList && runs.get(column.legacyList.id)
    const conflicts = new Map(run?.steps.filter(({ status }) => status === 'conflict').map(({ cardId, inputSha }) => [cardId, inputSha]))
    return {
      ...column,
      entries: column.entries.filter(({ card }) =>
        (!abnormal || !card.branchPresent || conflicts.get(card.id) === card.sha) &&
        (!term || card.ticketKey?.toLowerCase().includes(term) || card.branchRef.toLowerCase().includes(term))),
    }
  })
}
