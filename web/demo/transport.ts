import { fixtureOverview, fixtureStaffPage, fixtureIndex, staff, devColumnId } from '../tests/control-center-pages-fixture'
import { assignments, place, boards, boardView, flow, historyFor, plans, ticket, ticketFields, versions, workspaces } from './data'
import { t } from '../src/i18n'

export const roles = ['唯讀', '開發', '管理'] as const
type Role = typeof roles[number]
export const preview = window.parent !== window && new URLSearchParams(location.search).has('preview')
const key = 'husky.demo.role'
export const role = preview ? '開發' : roles.find(name => name === sessionStorage.getItem(key))
const manage = role === '管理'
const develop = manage || role === '開發'

export function selectRole(name: Role | null) {
  if (name) sessionStorage.setItem(key, name)
  else sessionStorage.removeItem(key)
  // Reload to dispose of all caches, drafts and synthetic writes together.
  location.reload()
}

function snapshotTime() {
  return { asOf: new Date().toISOString(), expiresAt: new Date(Date.now() + 900_000).toISOString() }
}

function read(url: URL) {
  const [, , , resource, id, section, item, child, part, leaf] = url.pathname.split('/').map(decodeURIComponent)
  if (section === 'plugins') {
    switch (item) {
      case 'capabilities': return { enabled: true, read: true, edit: develop, develop, manage, operate: false, platform: false }
      case 'templates': return { items: versions }
      case 'defaults': return { revision: 1, overrides: {} }
      case 'flows': return part ? flow(id, part) : { items: plans.get(id)?.lines[0].stages.map(stage => flow(id, stage.id)) ?? [] }
      case 'usage': return manage ? { workspaceId: id, usedBytes: 1048576, reservedBytes: 0, quotaBytes: 1073741824 } : undefined
      case 'retention': return manage ? { revision: 1, imageDays: 30, imageVersions: 3, outputDays: 14, logDays: 7 } : undefined
      case 'images': case 'credentials': case 'runs': case 'drafts': case 'audit': case 'runners': return { items: [] }
    }
  }
  if (resource === 'workspaces') {
    if (!id) return workspaces.map(({ id, name }) => ({ id, name, canManageGitLab: manage, canManageDeploymentTemplates: manage }))
    const workspace = workspaces.find(w => w.id === id)
    if (!workspace) return
    if (section === 'boards') return workspace.boards.map(({ id, workspaceId, name, repository }) => ({ id, workspaceId, name, repository }))
    if (section === 'deployment-templates') return { defaultTemplateId: null, templates: [] }
    if (section === 'settings') return { workspaceId: id, ticketUrlTemplate: '' }
    if (section === 'freezes') return { items: [] }
    if (section === 'overview') {
      const overview = fixtureOverview(workspace)
      if (!item) return { ...overview, ...snapshotTime() }
      if (child === staff.id && leaf === devColumnId) return fixtureStaffPage(url.searchParams)
      const cell = overview.rows.find(row => row.boardId === child)?.cells.find(c => c.columnId === leaf)
      if (cell) return { workspaceId: id, boardId: child, columnId: leaf, snapshotId: overview.snapshotId,
        targetId: url.searchParams.get('targetId'), totalTickets: cell.totalTickets, items: cell.preview }
    }
    if (section === 'tickets') {
      if (!item) return { ...fixtureIndex(workspace, url.searchParams.get('differentOnly') === 'true'), ...snapshotTime() }
      return child === 'metadata' ? ticketFields(id, item) : ticket(id, item)
    }
  }
  if (resource === 'boards') {
    const board = boards.find(b => b.id === id)
    if (!board) return
    if (!section) return boardView(board)
    if (section === 'lines') return plans.get(id)
    if (section === 'sync') return { lastSuccessfulScanAt: '2026-12-03T01:00:00Z' }
    if (section === 'runs' && item === 'summary') return { boardId: id,
      lists: board.targets.flatMap(t => t.latestRun ? [{ ...t.latestRun, listId: t.id, steps: t.latestRun.steps ?? [] }] : []) }
    if (section === 'runs' && item === 'history') {
      const targetId = url.searchParams.get('targetId')
      return { boardId: id, items: historyFor(board).filter(run => !targetId || run.targetId === targetId) }
    }
    if (section === 'runs' && child === 'artifacts' && !part) return { boardId: id, runId: item, items: [] }
    if (section === 'deployment-lines' && item === 'runs') return historyFor(board).find(run => run.id === child)
    if (section === 'deployment-template') return { boardId: id, revision: plans.get(id)?.revision, configRevision: 1 }
    if (section === 'governance' && item === 'events') return { items: [
      { id: 'event-2', at: '2026-12-03T02:10:00Z', actorId: 'demo-admin', actorName: '展示 · 管理', action: 'policy.updated', subjectId: id, detail: { requireSecondApprover: false } },
      { id: 'event-1', at: '2026-12-03T01:40:00Z', actorId: 'demo-admin', actorName: '展示 · 管理', action: 'gitlab.board_connected', subjectId: id, detail: { projectPath: board.repository.path } },
    ] }
    if (section === 'governance') return { boardId: id, revision: 1, requireSecondApprover: false, secondApproverForced: false }
    if (section === 'settings') return { baseBranch: 'main', ticketBranchPattern: 'ticket/*', ticketKeyPattern: '[A-Z]+-[0-9]+',
      environments: { DEV: 'DEV', SIT: 'SIT', UAT: 'UAT' }, scanIntervalSeconds: 300, debounceSeconds: 5, debounceMaxSeconds: 60,
      connection: { id, baseUrl: '', credentialRef: '', workspaceManaged: true } }
    if (section === 'deployment-lines' && part === 'runtime') {
      const target = board.targets.find(t => t.id === child)
      return { targetId: child, targetEnvironment: child.toUpperCase(), state: target?.state ?? 'empty', queue: [],
        current: target?.current && { ...target.current, lineId: 'default', stageId: child } }
    }
    if (section === 'cards') {
      const card = board.cards.find(c => c.id === item)
      if (!card) return
      const scope = { boardId: id, cardId: item }
      if (child === 'comments') return { ...scope, items: [] }
      if (child === 'incoming-merge-requests') return { ...scope, items: [], state: 'ready', provider: 'gitlab', fetchedAt: snapshotTime().asOf }
      const conflicts = board.targets.flatMap(({ latestRun }) => latestRun?.steps?.flatMap((step, stepOrdinal) =>
        step.cardId === item ? [{ ...step, stepOrdinal, runId: latestRun.id }] : []) ?? [])
      const positions = board.targets.flatMap(t => t.current?.cardIds.includes(item) ? [{
        columnId: 'role:' + t.environment, targetId: t.id, lineId: 'default', stageId: t.id,
        version: { ...t.current, candidateId: t.current.runId, operationId: t.current.deploymentId },
      }] : [])
      return { ...scope, repository: board.repository, archived: false, branchRef: card.branchRef, conflicts: { items: conflicts },
        ...ticketFields(board.workspaceId, card.ticketKey), assignments: assignments(id, item), positions }
    }
    if (section === 'archives' || section === 'rollbacks') return { items: [] }
    if (section === 'environments') return { boardId: id, environment: item }
  }
  if (resource === 'releases') {
    const plan = [...plans.values()].find(p => p.releaseBatches.some(batch => batch.id === id))
    if (plan && section === 'legacy-candidates') return { boardId: plan.boardId, releaseListId: id, listRevision: plan.revision, candidates: [] }
    if (section === 'related-services') return { items: [] }
  }
}

function write(url: URL, { method, body }: RequestInit) {
  if (typeof body !== 'string') return
  const [, , , resource, id, section, item, child, part, command] = url.pathname.split('/').map(decodeURIComponent)
  const input = JSON.parse(body)
  if (resource === 'workspaces' && section === 'tickets' && child === 'metadata' && method === 'PUT')
    return ticketFields(id, item, input)
  const plan = plans.get(id)
  if (resource === 'boards' && plan) {
    if (section === 'lines' && item === 'assignments' && method === 'PATCH') return place(id, input)
    if (section === 'cards' && !child && method === 'PATCH') return place(id, { cardId: item, localOrder: input })
    if (section === 'plugins' && item === 'flows' && part && !command && method === 'PUT') return flow(id, part, input)
    if (section === 'releases' && method === 'POST') {
      plan.releaseBatches.push({ id: crypto.randomUUID(), releaseKey: input.releaseKey, position: plan.releaseBatches.length })
      plan.revision++
      return boardView(boards.find(board => board.id === id)!)
    }
  }
  if (resource === 'releases' && section === 'priority' && method === 'PUT') {
    const board = boards.find(b => plans.get(b.id)?.releaseBatches.some(batch => batch.id === id))
    if (!board) return
    const plan = plans.get(board.id)!
    plan.releaseBatches.find(batch => batch.id === id)!.priority = input.priority
    plan.revision++
    return boardView(board)
  }
}

// No network fallback, even for unknown endpoints or failed commands.
export async function sendRequest(path: string, options: RequestInit) {
  const url = new URL('/' + path, location.origin)
  const reading = (options.method ?? 'GET') === 'GET'
  if (!role || (!reading && !develop)) return Response.json({}, { status: 403 })
  const data = path.startsWith('api/v1/') ? reading ? read(url) : write(url, options) : undefined
  if (data === undefined) return Response.json({
    message: t('demo.thisActionIsntAvailableIn'),
  }, { status: 422 })
  // Keep synthetic pipeline IDs visible without creating outbound links.
  return new Response(JSON.stringify(data, (key, value) => key === 'url' ? '' : value),
    { headers: { 'Content-Type': 'application/json' } })
}
