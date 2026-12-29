import { previewPlacement } from '../src/cardPlacement'
import type { PlacementChange } from '../src/cardPlacement'
import type { Board, TicketEntry } from '../src/contracts'
import type { DeploymentLines } from '../src/deploymentLineContracts'
import type { Flow } from '../src/plugins/api'
import { commerce, identity } from '../tests/control-center-pages-fixture'

export const workspaces = [commerce, identity]
export const boards = workspaces.flatMap(workspace => workspace.boards)
const time = '2026-12-03T01:00:00Z'
const metadata = new Map<string, { title: string; notes: string }>()

export function ticketFields(workspaceId: string, ticketKey: string, input?: { title: string; notes: string }) {
  const key = workspaceId + '/' + ticketKey
  if (input) metadata.set(key, { title: input.title, notes: input.notes })
  return { workspaceId, ticketKey, externalUrl: '', ...metadata.get(key) ?? {
    title: ticketKey === 'COM-248' ? '會員資料同步' : '', notes: '',
  } }
}

function createLines(board: typeof boards[number]): DeploymentLines {
  const targets = ['DEV', 'SIT', 'UAT'].map(environment => ({ id: environment.toLowerCase(), name: environment, environment }))
  return {
    boardId: board.id, revision: 1, configRevision: 1, localListId: 'local',
    targets, lines: [{ id: 'default', name: '主要發佈線', stages: [
      ...targets.map(({ id, name }, index) => ({ id, name, kind: 'deploy' as const, targetId: id, upstreamTargetId: targets[index + 1]?.id })),
      { id: 'release', name: '正式發版', kind: 'release' },
    ] }],
    releaseBatches: [{ id: board.id + '-dec', releaseKey: '2026.12', position: 0 }],
    assignments: board.cards.flatMap(({ id, plannedStage }, position) => plannedStage === 'LOCAL' ? [] : [{
      id: 'plan-' + id, cardId: id, position, lineId: 'default', stageId: plannedStage.toLowerCase(),
    }]),
  }
}

export const plans = new Map(boards.map(board => [board.id, createLines(board)]))

const localOrder = new Map<string, string[]>()

export function place(boardId: string, change: PlacementChange) {
  const source = boards.find(board => board.id === boardId)!
  const plan = plans.get(boardId)!
  const { board, lines } = previewPlacement(boardView(source), plan, change)
  if ('localOrder' in change) {
    localOrder.set(boardId, board.lists[0].cards.map(card => card.id))
  } else {
    plan.assignments = lines.assignments.map(row => row.id.startsWith('pending-') ? { ...row, id: crypto.randomUUID() } : row)
  }
  plan.revision++
  return 'localOrder' in change ? boardView(source) : plan
}

export function boardView(board: typeof boards[number]): Board {
  const { id, workspaceId, name, repository } = board
  const plan = plans.get(id)!
  const cards = board.cards.map(card => ({ ...card, ticketTitle: ticketFields(workspaceId, card.ticketKey).title,
    sha: cardSha(board, card.id), branchPresent: true, updatedAt: time }))
  const environments = Object.fromEntries(board.targets.map(target => [target.environment, {
    state: target.state, current: target.current && { ...target.current, listId: target.id },
    lastSuccessful: target.lastSuccessful ?? target.current, active: null, queue: [],
  }]))
  const order = localOrder.get(id) ?? []
  const local = cards.filter(card => !plan.assignments.some(a => a.cardId === card.id))
  local.sort((a, b) => order.indexOf(a.id) - order.indexOf(b.id))
  return { id, workspaceId, name, repository, revision: plan.revision, environments, lists: [
    { id: 'local', kind: 'local', revision: plan.revision, cards: local },
    ...(['dev', 'sit'] as const).map(kind => ({ id: kind, kind, revision: plan.revision,
      cards: cards.filter(card => plan.assignments.some(a => a.cardId === card.id && a.stageId === kind)) })),
    ...plan.releaseBatches.map(batch => ({ ...batch, kind: 'release' as const, revision: plan.revision,
      cards: cards.filter(card => plan.assignments.some(a => a.cardId === card.id && a.releaseListId === batch.id)) })),
  ] }
}

export function assignments(boardId: string, cardId: string) {
  const plan = plans.get(boardId)!
  return plan.assignments.filter(item => item.cardId === cardId).map(item => ({
    ...item, lineName: plan.lines[0].name, stageName: item.stageId.toUpperCase(), targetId: item.stageId,
    releaseKey: plan.releaseBatches.find(batch => batch.id === item.releaseListId)?.releaseKey,
  }))
}

export function ticket(workspaceId: string, key: string): TicketEntry[] {
  return boards.filter(board => board.workspaceId === workspaceId).flatMap(board =>
    board.cards.filter(card => card.ticketKey === key).map(card => ({
      ...ticketFields(workspaceId, key), boardId: board.id, repository: board.repository,
      cardId: card.id, branchRef: card.branchRef, archives: [], assignments: assignments(board.id, card.id),
    })))
}

export const versions = [
  ['scan', '弱點掃描', 'security'], ['docs', '更新文件', 'documentation'], ['mail', '寄送通知', 'notification'],
].map(([id, displayName, category]) => ({
  id, versionId: id, templateId: id, status: 'published', displayName, name: id, category, version: '1.0.0',
  yaml: 'name: ' + id, schema: { inputs: { source: 'none', artifacts: 'none', upstream: [] },
    outputs: [], runtime: { imageId: 'demo' }, parameters: id === 'scan'
      ? { threshold: { type: 'integer', label: '門檻', default: 80, overridable: true } } : {} },
}))

const flows = new Map<string, Flow>()
export function flow(boardId: string, stageId: string, input?: Partial<Flow>) {
  const key = boardId + '/' + stageId
  const initial: Flow = { lineId: 'default', stageId, revision: 1, topologyRevision: 1, defaultsRevision: 1,
    trigger: 'deployment.succeeded', enabled: true, source: { mode: 'sha' },
    groups: [{ id: 'checks', steps: [{ id: 'scan', versionId: 'scan', enabled: true, overrides: {}, onError: 'stop' }] }] }
  const current = flows.get(key) ?? initial
  if (!input) return { ...current, groups: current.groups.map(group => ({ ...group,
    steps: group.steps.map(step => ({ ...step, displayName: versions.find(v => v.id === step.versionId)?.displayName })),
  })) }
  const next = { ...current, ...input, revision: current.revision + 1 }
  flows.set(key, next)
  return next
}

// Runs remain tied to the fixture snapshot, independent of local planning changes.
export function historyFor(board: typeof boards[number]) {
  return board.targets.flatMap(target => {
    const version = target.current ?? target.lastSuccessful
    const latest = target.latestRun
    const scope = { boardId: board.id, lineId: 'default', stageId: target.id, listId: target.id,
      targetId: target.id, targetEnvironment: target.environment, environment: target.environment, previewRef: 'demo/' + target.id }
    const snapshot = (ids: string[]) => ({ listRevision: 1, baseSha: 'ba5eba5e',
      cards: board.cards.filter(card => ids.includes(card.id)).map(card => ({
        ...card, cardId: card.id, sha: cardSha(board, card.id), branchPresent: true,
      })) })
    return [
      ...latest ? [{ ...scope, ...latest, createdAt: time, steps: latest.steps ?? [], deployments: [],
        snapshot: snapshot(latest.steps?.flatMap(step => step.cardId ?? []) ?? []) }] : [],
      ...version ? [{ ...scope, id: version.runId, status: 'succeeded', createdAt: version.deployedAt,
        candidateSha: version.sha, pipeline: version.pipeline, snapshot: snapshot(version.cardIds),
        steps: version.cardIds.map(cardId => ({ kind: 'card', cardId, inputSha: cardSha(board, cardId), status: 'merged' })),
        deployments: [{ operationId: version.deploymentId, status: 'succeeded', startedAt: version.deployedAt,
          finishedAt: version.deployedAt, evidence: version, pipeline: version.pipeline }] }] : [],
    ]
  })
}

function cardSha(board: typeof boards[number], id: string) {
  return board.targets.flatMap(target => target.latestRun?.steps ?? []).find(step => step.cardId === id)?.inputSha ?? 'caceb001'
}
