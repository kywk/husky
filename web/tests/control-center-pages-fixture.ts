import type {
  Cell, CellTicketPage, Column, Overview, OverviewRow, Service, Target, TicketIndexPage, Version,
} from '../src/controlCenterContracts'
import { loadControlCenterCC01 } from './control-center-fixture'

const fixture = loadControlCenterCC01()
export const [commerce, identity] = fixture.workspaces
const workspaces = [...fixture.workspaces, { id: 'empty', name: '空工作區', boards: [] }]
export const staff = commerce.boards.find(({ id }) => id === fixture.expected.overview.sixTicketCell.boardId)!
export const { sixTicketCell, localCell, warning } = fixture.expected.overview
export const staffDevVersion = staff.targets.find(({ id }) => id === sixTicketCell.targetId)!.current!
export const devColumnId = 'role:DEV'
const localColumn: Column = { id: 'local', label: 'LOCAL', kind: 'local' }
const asOf = '2026-12-03T01:00:00Z'
const expiresAt = '2026-12-03T01:15:00Z'

type FixtureWorkspace = typeof workspaces[number]
type FixtureBoard = typeof staff
type ReadTarget = FixtureBoard['targets'][number]
type ReadVersion = NonNullable<ReadTarget['current']>

export interface FixtureResponse {
  status?: number
  json: unknown
}

function service(board: FixtureBoard): Service {
  return { boardId: board.id, name: board.name ?? '', repository: board.repository }
}

function version(read: ReadVersion | null | undefined): Version | null {
  if (!read) return null
  const { runId, sha, artifactId, pipeline, deploymentId, deployedAt } = read
  return { runId, sha, artifactId, pipeline, deploymentId, deployedAt,
    candidateId: runId, operationId: `operation-${deploymentId}` }
}

function targetColumn(environment: string): Column {
  if (environment === 'DEV' || environment === 'SIT' || environment === 'UAT' || environment === 'PROD') {
    return { id: `role:${environment}`, label: environment, kind: 'role', role: environment }
  }
  return { id: `env:${environment}`, label: environment, kind: 'environment', environment }
}

function columns(workspace: FixtureWorkspace): Column[] {
  const environments = new Set(workspace.boards.flatMap((board) => board.targets.map(({ environment }) => environment)))
  const roleOrder = ['DEV', 'SIT', 'UAT', 'PROD']
  return [localColumn, ...[...roleOrder.filter((role) => environments.delete(role)), ...environments].map(targetColumn)]
}

export const ticketItems = (keys: string[]) => keys.map((ticketKey) => ({ ticketKey }))

function overviewRow(board: FixtureBoard, headings: Column[]): OverviewRow {
  const cells = headings.map((column): Cell => {
    if (column.kind === 'local') {
      const keys = board.id === localCell.boardId ? localCell.preview : []
      return { columnId: column.id, coverage: 'complete', totalTickets: keys.length, preview: ticketItems(keys), targets: [] }
    }
    const source = board.targets.find(({ environment }) => targetColumn(environment).id === column.id)
    if (!source) return { columnId: column.id, coverage: 'unconfigured', totalTickets: null, preview: [], targets: [] }
    const target: Target = { targetId: source.id, name: source.environment, environment: source.environment,
      state: source.state, current: version(source.current), lastSuccessful: version(source.lastSuccessful ?? source.current) }
    const keys = board.id === sixTicketCell.boardId && source.id === sixTicketCell.targetId
      ? sixTicketCell.pages.flatMap(({ items }) => items)
      : [...new Set(board.cards.filter(({ id }) => source.current?.cardIds.includes(id)).map(({ ticketKey }) => ticketKey))]
    return { columnId: column.id, coverage: source.state === 'unknown' ? 'unknown' : 'complete',
      totalTickets: source.state === 'unknown' ? null : keys.length, preview: ticketItems(keys.slice(0, 5)), targets: [target] }
  })
  return { ...service(board), cells }
}

export function fixtureOverview(workspace: FixtureWorkspace, snapshotId = `overview-${workspace.id}-a`): Overview {
  const headings = columns(workspace)
  const warningCard = workspace.boards.flatMap(({ cards }) => cards).find(({ id }) => id === warning.cardId)
  return {
    workspaceId: workspace.id, snapshotId, asOf, expiresAt, columns: headings,
    rows: workspace.boards.map((board) => overviewRow(board, headings)),
    totals: { boards: workspace.boards.length,
      tickets: new Set(workspace.boards.flatMap(({ cards }) => cards.map(({ ticketKey }) => ticketKey))).size },
    warnings: warningCard ? [{ kind: 'merge_conflict', boardId: warning.boardId, cardId: warningCard.id,
      ticketKey: warningCard.ticketKey, branchRef: warningCard.branchRef, runId: warning.runId, stepOrdinal: 0,
      targetId: warning.targetId, stageId: 'DEV' }] : [],
  }
}

export function fixtureIndex(workspace: FixtureWorkspace, differentOnly = false): TicketIndexPage {
  const items = fixture.expected.progress.filter((row) => row.workspaceId === workspace.id && (!differentOnly || row.different))
    .map(({ ticketKey, different, services }) => ({ ticketKey, different, services: services.map((entry) => {
      const board = workspace.boards.find(({ id }) => id === entry.boardId)!
      const proof = version(board.targets.find(({ id }) => id === entry.targetId)?.current)
      return { ...service(board), branches: entry.cardIds.map((cardId) => ({
        cardId, branchRef: board.cards.find(({ id }) => id === cardId)!.branchRef, state: 'confirmed' as const,
        positions: [{ columnId: targetColumn(entry.environment).id, targetId: entry.targetId, version: proof ?? undefined }],
      })) }
    }) }))
  return { workspaceId: workspace.id, snapshotId: `tickets-${workspace.id}-${differentOnly}`, asOf, expiresAt,
    columns: columns(workspace), totalTickets: items.length, items }
}

export function fixtureStaffPage(params: URLSearchParams): CellTicketPage {
  const page = sixTicketCell.pages.find(({ cursor }) => cursor === params.get('cursor'))!
  return { workspaceId: commerce.id, boardId: staff.id, columnId: devColumnId, targetId: sixTicketCell.targetId,
    snapshotId: 'overview-commerce-a', totalTickets: sixTicketCell.total!, items: ticketItems(page.items),
    nextCursor: page.nextCursor ?? undefined }
}

export function fixtureResponse(url: URL): FixtureResponse {
  const path = url.pathname.split('/api/v1/')[1]
  if (path === 'session') return { json: { user: { id: 'named-reader', displayName: '測試使用者' },
    expiresAt: new Date(Date.now() + 3600_000).toISOString(), csrfToken: 'fixture-csrf' } }
  if (path === 'workspaces') return { json: workspaces.map(({ id, name }) => ({ id, name })) }
  const [resource, id, nested, cardId, child] = path.split('/')
  if (resource === 'workspaces') {
    const workspace = workspaces.find((entry) => entry.id === id)
    if (workspace) {
      if (nested === 'boards') return { json: workspace.boards.map(({ id, name, repository, workspaceId }) => ({ id, name, repository, workspaceId })) }
      if (nested === 'overview' && !cardId) return { json: fixtureOverview(workspace) }
      if (nested === 'overview' && id === commerce.id && path.includes('/cells/')) return { json: fixtureStaffPage(url.searchParams) }
      if (nested === 'tickets') return { json: cardId ? [] : fixtureIndex(workspace, url.searchParams.get('differentOnly') === 'true') }
    }
  }
  if (resource === 'boards') {
    const board = fixture.workspaces.flatMap(({ boards }) => boards).find((item) => item.id === id)
    const card = board?.cards.find(({ id }) => id === cardId)
    if (board && !nested) return { json: { ...board, revision: 1, lists: [], environments: {} } }
    if (board && nested === 'sync') return { json: {} }
    if (board && card && nested === 'cards') {
      if (child === 'incoming-merge-requests') return { json: { boardId: id, cardId, items: [], provider: 'gitlab', state: 'ready', fetchedAt: asOf } }
      if (child === 'comments') return { json: { boardId: id, cardId, items: [] } }
      const failedRun = board.targets.find((target) => target.latestRun?.id === warning.runId)?.latestRun
      const step = failedRun?.steps?.find((step) => step.cardId === cardId)
      return { json: { boardId: id, cardId, branchRef: card.branchRef, ticketKey: card.ticketKey,
        repository: board.repository, archived: false, assignments: [], positions: [],
        conflicts: { items: step ? [{ ...step, runId: failedRun!.id, stepOrdinal: 0 }] : [] } } }
    }
  }
  return { status: 404, json: { code: 'not_found' } }
}
