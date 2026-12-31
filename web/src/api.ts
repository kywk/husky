import { sendRequest } from './transport'
import { replaceEqualDeep } from '@tanstack/react-query'
import type { ConfiguredReleaseCandidates,
  Approval, Archive, ArchiveSummaryPage, Board, BoardConfiguration, BoardSettingsPatch, BoardSummary, BoardSyncStatus, Candidate, ConnectBoard,
  BoardRunSummary, Environment, EnvironmentRunFailure, LegacyReleaseCandidates, MoveCard, PublishInput, PublishJob, ReleasePriority,
  Rollback, RollbackInput, RollbackPage, RollbackVersions,
  GitLabProjectPage, Run, RunHistoryPage, TicketEntry, Workspace, WorkspaceGitLab, WorkspaceGitLabInput,
} from './contracts'
import type { Freeze, FreezeInput, FreezeList, GovernanceEventPage, GovernancePolicy, GovernancePolicyInput } from './governanceContracts'
import type {
  AssignmentChange, CreateRelease, DeploymentLineSettings, DeploymentLines, TargetRuntime,
} from './deploymentLineContracts'
import type {
  ApplyDeploymentTemplate, BoardTemplateState, DeploymentTemplateCatalog, DeploymentTemplateDraft, DeploymentTemplateVersion,
} from './deploymentTemplateContracts'
import type { RunArtifactPage } from './artifactContracts'
import type { CardComment, CardCommentInput, CardDetail, CardMergeRequestPage, CardPage, CardScope } from './cardDetailContracts'
import type {
  CellTicketPage, CellTicketQuery, Overview, SnapshotPageQuery, RelatedServices, TicketIndexPage, TicketIndexQuery,
} from './controlCenterContracts'
import type { TargetWebhookEndpoints, WebhookDelivery, WebhookDeliveryPage, WebhookEndpoint, WebhookEndpointInput } from './webhookContracts'
import { i18n, localError, t, withMessage } from './i18n'

export class ApiError extends Error {
  constructor(readonly status: number, message: string, readonly code?: string, readonly details?: unknown) {
    super(message)
    this.name = 'ApiError'
  }
}

export function isUnavailable(error: unknown) {
  return error instanceof ApiError && [401, 403, 404].includes(error.status)
}

const segment = encodeURIComponent
let developmentSession: { token: string; requests: AbortController } | undefined
let browserSession: { userId: string; csrfToken: string; expire: () => void; requests: AbortController } | undefined
let workspaceRequests: AbortController | undefined
let sessionGeneration = 0

export function setBearerToken(token: string) {
  if ((developmentSession?.token ?? '') !== token) sessionGeneration++
  developmentSession?.requests.abort()
  developmentSession = token ? { token, requests: new AbortController() } : undefined
}

export function activateBrowserSession(csrfToken: string, expire: () => void, userId: string) {
  const session = { userId, csrfToken, expire, requests: new AbortController() }
  sessionGeneration++
  browserSession = session
  return () => {
    if (browserSession === session) browserSession = undefined
    session.requests.abort()
  }
}

export const apiSessionScope = () => ({
  userId: browserSession?.userId ?? 'development-admin', generation: sessionGeneration, named: Boolean(browserSession),
})

export function activateWorkspaceRequests() {
  const requests = new AbortController()
  workspaceRequests = requests
  return () => {
    if (workspaceRequests === requests) workspaceRequests = undefined
    requests.abort()
  }
}

async function fetchFromHusky(path: string, options: RequestInit = {}) {
  const probingSession = path === 'api/v1/session' || path === 'auth/login'
  const session = probingSession ? undefined : browserSession
  const development = probingSession || session ? undefined : developmentSession
  const scopedToWorkspace = path.startsWith('api/v1/') && !probingSession && path !== 'api/v1/workspaces'
  const signals = [options.signal, scopedToWorkspace ? workspaceRequests?.signal : undefined,
    session?.requests.signal ?? development?.requests.signal].filter((signal) => signal != null)
  const signal = AbortSignal.any?.(signals) ?? signals[0]
  function ensureActive() {
    for (const scope of signals) scope.throwIfAborted()
  }

  const method = options.method ?? 'GET'
  const headers = new Headers({ Accept: 'application/json' })
  if (session && !['GET', 'HEAD', 'OPTIONS'].includes(method)) {
    headers.set('X-CSRF-Token', session.csrfToken)
  }
  if (development) headers.set('Authorization', `Bearer ${development.token}`)
  if (path === 'auth/login') headers.set('Cache-Control', 'no-store')
  const key = new Headers(options.headers).get('Idempotency-Key')
  if (key) headers.set('Idempotency-Key', key)
  if (options.body && !(options.body instanceof FormData)) headers.set('Content-Type', 'application/json')
  const knownVersion = new Headers(options.headers).get('If-None-Match')
  if (knownVersion) headers.set('If-None-Match', knownVersion)

  let response: Response
  try {
    response = await sendRequest(path, {
      ...options, signal, cache: 'no-store', credentials: 'same-origin', mode: 'same-origin', headers,
    })
  } catch {
    ensureActive()
    throw localError(() => t('shell.couldntReachHuskyApiTry'))
  }
  ensureActive()
  if (!response.ok && !(knownVersion && response.status === 304)) {
    const body = await response.json().catch(() => null)
    ensureActive()
    if (response.status === 401 && session && browserSession === session) {
      browserSession = undefined
      session.requests.abort()
      session.expire()
    }
    const error = body?.error ?? body
    const code = typeof error?.code === 'string' ? error.code : undefined
    const details = error?.details ?? (error?.field || (error?.reason && !error.message) ? error : undefined)
    throw withMessage(new ApiError(response.status, '', code, details), () =>
      code === 'repository_already_registered' ? t('shell.thisGitlabProjectAlreadyHas')
        : response.status === 401 ? t('shell.yourSessionHasExpiredSign')
        : response.status === 403 ? t('shell.youDontHavePermissionTo')
        // reason 是比 code 更細的句子代碼。
        : typeof error?.message === 'string' ? i18n.server(error.reason, error.params, i18n.server(code, error.params, error.message))
        : t('shell.huskyApiRespondedWithHttp', { statusText: response.status }))
  }
  return { response, ensureActive }
}

export function fetchApi(path: string, options?: RequestInit) {
  return fetchFromHusky('api/v1' + path, options)
}

async function readJSON<T>(response: Response): Promise<T> {
  if (!(response.headers.get('content-type') ?? '').includes('json')) {
    throw localError(() => t('shell.huskyApiResponseHasInvalid'))
  }
  return response.json()
}

export async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const { response, ensureActive } = await fetchApi(path, options)
  const data = await readJSON<T>(response)
  ensureActive()
  return data
}

// 輪詢資料的版本標籤只跟著記憶體中的物件，工作階段或快取清除時一併消失。
const versionTags = new WeakMap<object, string>()

/** 沿用舊物件的標籤到 React Query 結構共享後實際保存的物件。 */
export function shareTagged<T extends object>(previous: unknown, next: unknown) {
  const shared = replaceEqualDeep(previous, next) as T
  const tag = versionTags.get(next as T)
  if (tag) versionTags.set(shared, tag)
  else if (shared !== previous) versionTags.delete(shared)
  return shared
}

async function readTagged<T extends object>(path: string, signal: AbortSignal, previous?: T) {
  const tag = previous && versionTags.get(previous)
  const { response, ensureActive } = await fetchApi(path, { signal, headers: tag ? { 'If-None-Match': tag } : undefined })
  if (previous && response.status === 304) return previous
  const data = await readJSON<T>(response)
  ensureActive()
  const next = response.headers.get('etag')
  if (next) versionTags.set(data, next)
  return data
}

export interface NamedSession {
  user: { id: string; displayName: string; email?: string }
  expiresAt: string
  csrfToken: string
}

export type SessionStatus = { mode: 'development' } | { mode: 'ldap'; session?: NamedSession }

function validateSession(session: NamedSession) {
  if (!session?.user?.id || typeof session.user.displayName !== 'string' ||
    typeof session.csrfToken !== 'string' || !session.csrfToken ||
    !Number.isFinite(Date.parse(session.expiresAt))) {
    throw localError(() => t('shell.signInSessionResponseHas'))
  }
  return session
}

export async function loginBrowserSession(username: string, password: string) {
  const { response } = await fetchFromHusky('auth/login', {
    method: 'POST', redirect: 'error', body: JSON.stringify({ username, password }),
  })
  return validateSession(await readJSON<NamedSession>(response))
}

export async function loadBrowserSession(signal: AbortSignal): Promise<SessionStatus> {
  try {
    const session = await request<NamedSession>('/session', { signal })
    return { mode: 'ldap', session: validateSession(session) }
  } catch (error) {
    if (error instanceof ApiError) {
      if (error.status === 401 && error.code === 'unauthenticated') return { mode: 'ldap' }
      if (error.status === 404 && error.code === 'auth_not_enabled') return { mode: 'development' }
    }
    throw error
  }
}

export async function logoutBrowserSession() {
  const { response } = await fetchFromHusky('auth/logout', { method: 'POST', redirect: 'error' })
  if (response.status !== 204) throw localError(() => t('shell.signOutCouldntBeConfirmed'))
}

const boardPath = (id: string) => `/boards/${segment(id)}`
const cardPath = (boardId: string, cardId: string) => `${boardPath(boardId)}/cards/${segment(cardId)}`
const pageCursor = (cursor: string) => cursor ? `?cursor=${segment(cursor)}` : ''
const workspacePath = (id: string) => `/workspaces/${segment(id)}`
const workspaceGitLabPath = (id: string) => `${workspacePath(id)}/gitlab`
const templatesPath = (id: string) => `${workspacePath(id)}/deployment-templates`
const runPath = (boardId: string, id: string) => `${boardPath(boardId)}/deployment-lines/runs/${segment(id)}`
const artifactsPath = (boardId: string, runId: string) => `${boardPath(boardId)}/runs/${segment(runId)}/artifacts`
const releasePath = (id: string) => `/releases/${segment(id)}`
const linesPath = (id: string) => `${boardPath(id)}/lines`
const targetPath = (boardId: string, targetId: string) =>
  `${boardPath(boardId)}/deployment-lines/targets/${segment(targetId)}`

function write<T>(path: string, method: 'POST' | 'PATCH' | 'PUT', body?: object) {
  return request<T>(path, { method, body: body ? JSON.stringify(body) : undefined })
}

async function submitCommand(path: string) {
  const { response } = await fetchApi(path, { method: 'POST' })
  if (response.status !== 202 && response.status !== 204) {
    throw localError(() => t('shell.huskyApiDidntConfirmAction'))
  }
}

function snapshotPageParams(query: SnapshotPageQuery) {
  const params = new URLSearchParams()
  if (query.snapshotId !== undefined) params.set('snapshotId', query.snapshotId)
  if (query.cursor !== undefined) params.set('cursor', query.cursor)
  if (query.limit !== undefined) params.set('limit', String(query.limit))
  return params
}

interface WorkspaceSettings { workspaceId: string; ticketUrlTemplate: string }
interface TicketFields { title: string; notes: string }
interface TicketMetadata extends TicketFields { workspaceId: string; ticketKey: string; externalUrl: string }
interface KeyChanges {
  dryRun: boolean
  changedCount: number
  changes: { cardId: string; branchRef: string; oldTicketKey: string; newTicketKey: string }[]
}

const metadataPath = (id: string, key: string) => `${workspacePath(id)}/tickets/${segment(key)}/metadata`
const commentPath = (board: string, card: string, id: string) => `${cardPath(board, card)}/comments/${segment(id)}`

export const api = {
  workspaceSettings: (id: string, signal: AbortSignal) =>
    request<WorkspaceSettings>(`${workspacePath(id)}/settings`, { signal }),
  saveWorkspaceSettings: (id: string, ticketUrlTemplate: string) =>
    write<WorkspaceSettings>(`${workspacePath(id)}/settings`, 'PUT', { ticketUrlTemplate }),
  ticketMetadata: (id: string, key: string, signal: AbortSignal) =>
    request<TicketMetadata>(metadataPath(id, key), { signal }),
  saveTicketMetadata: (id: string, key: string, input: TicketFields) =>
    write<TicketMetadata>(metadataPath(id, key), 'PUT', input),
  archiveOrphan: (board: string, card: string, expectedRevision: number, reason: string) =>
    write<{ cardId: string; revision: number; archived: boolean }>(`${cardPath(board, card)}/archive`, 'POST', { expectedRevision, reason }),
  reextractTicketKeys: (board: string, dryRun: boolean) =>
    write<KeyChanges>(`${boardPath(board)}/cards/reextract-ticket-keys`, 'POST', { dryRun }),
  editComment: (board: string, card: string, id: string, body: string) =>
    write<CardComment>(commentPath(board, card, id), 'PATCH', { body }),
  deleteComment: async (board: string, card: string, id: string) => {
    const { response } = await fetchApi(commentPath(board, card, id), { method: 'DELETE' })
    if (response.status !== 204) throw localError(() => t('shell.couldntConfirmWhetherCommentWas'))
  },
  workspaces: (signal?: AbortSignal) => request<Workspace[]>('/workspaces', { signal }),
  workspaceGitLab: (id: string, signal: AbortSignal) =>
    request<WorkspaceGitLab>(workspaceGitLabPath(id), { signal }),
  saveWorkspaceGitLab: (id: string, input: WorkspaceGitLabInput, signal: AbortSignal) =>
    request<WorkspaceGitLab>(workspaceGitLabPath(id), { method: 'PUT', body: JSON.stringify(input), signal }),
  workspaceGitLabProjects: (id: string, revision: number, search: string, cursor: string, signal: AbortSignal) => {
    const params = new URLSearchParams({ revision: String(revision), search, cursor })
    return request<GitLabProjectPage>(`${workspaceGitLabPath(id)}/projects?${params}`, { signal })
  },
  boards: (workspaceId: string, signal: AbortSignal) =>
    request<BoardSummary[]>(`${workspacePath(workspaceId)}/boards`, { signal }),
  deploymentTemplates: (workspaceId: string, signal: AbortSignal) =>
    request<DeploymentTemplateCatalog>(templatesPath(workspaceId), { signal }),
  deploymentTemplateVersions: (workspaceId: string, templateId: string, signal: AbortSignal) =>
    request<DeploymentTemplateVersion[]>(`${templatesPath(workspaceId)}/${segment(templateId)}/versions`, { signal }),
  boardTemplate: (boardId: string, signal: AbortSignal) =>
    request<BoardTemplateState>(`${boardPath(boardId)}/deployment-template`, { signal }),
  board: (id: string, signal: AbortSignal, previous?: Board) => readTagged(boardPath(id), signal, previous),
  cardDetail: (boardId: string, cardId: string, cursor: string, signal: AbortSignal) =>
    request<CardDetail>(cardPath(boardId, cardId) + pageCursor(cursor), { signal }),
  cardComments: (boardId: string, cardId: string, cursor: string, signal: AbortSignal) =>
    request<CardScope & CardPage<CardComment>>(`${cardPath(boardId, cardId)}/comments${pageCursor(cursor)}`, { signal }),
  postCardComment: (boardId: string, cardId: string, input: CardCommentInput) =>
    write<CardComment>(`${cardPath(boardId, cardId)}/comments`, 'POST', input),
  cardMergeRequests: (boardId: string, cardId: string, cursor: string, signal: AbortSignal) =>
    request<CardMergeRequestPage>(`${cardPath(boardId, cardId)}/incoming-merge-requests${pageCursor(cursor)}`, { signal }),
  boardSync: (id: string, signal: AbortSignal) => request<BoardSyncStatus>(`${boardPath(id)}/sync`, { signal }),
  deploymentLines: (id: string, signal: AbortSignal, previous?: DeploymentLines) => readTagged(linesPath(id), signal, previous),
  targetRuntime: (boardId: string, targetId: string, signal: AbortSignal) => request<TargetRuntime>(
    `${targetPath(boardId, targetId)}/runtime`, { signal },
  ),
  boardSettings: (id: string, signal: AbortSignal) =>
    request<BoardConfiguration>(`${boardPath(id)}/settings`, { signal }),
  runSummary: (boardId: string, signal: AbortSignal, previous?: BoardRunSummary) =>
    readTagged(`${boardPath(boardId)}/runs/summary`, signal, previous),
  runHistory: (boardId: string, { cursor, targetId }: { cursor: string; targetId: string }, signal: AbortSignal) => {
    const query = new URLSearchParams()
    if (cursor) query.set('cursor', cursor)
    if (targetId) query.set('targetId', targetId)
    return request<RunHistoryPage>(`${boardPath(boardId)}/runs/history${query.size ? `?${query}` : ''}`, { signal })
  },
  environmentRunFailure: (boardId: string, environment: Environment, signal: AbortSignal) =>
    request<EnvironmentRunFailure>(`${boardPath(boardId)}/environments/${environment}/run-failure`, { signal }),
  run: (boardId: string, id: string, signal: AbortSignal) => request<Run>(runPath(boardId, id), { signal }),
  runArtifacts: (boardId: string, runId: string, targetId: string | undefined, cursor: string, signal: AbortSignal) => {
    const params = new URLSearchParams()
    if (targetId) params.set('targetId', targetId)
    if (cursor) params.set('cursor', cursor)
    return request<RunArtifactPage>(`${artifactsPath(boardId, runId)}?${params}`, { signal })
  },
  downloadArtifact: (boardId: string, runId: string, artifactId: string, signal: AbortSignal) =>
    fetchApi(`${artifactsPath(boardId, runId)}/${segment(artifactId)}/download`, { signal }),
  overview: (workspaceId: string, signal: AbortSignal) =>
    request<Overview>(`${workspacePath(workspaceId)}/overview`, { signal }),
  overviewCellTickets: (workspaceId: string, boardId: string, columnId: string, query: CellTicketQuery, signal: AbortSignal) => {
    const params = snapshotPageParams(query)
    if (query.targetId !== undefined) params.set('targetId', query.targetId)
    return request<CellTicketPage>(
      `${workspacePath(workspaceId)}/overview${boardPath(boardId)}/cells/${segment(columnId)}/tickets?${params}`, { signal },
    )
  },
  ticketIndex: (workspaceId: string, query: TicketIndexQuery, signal: AbortSignal) => {
    const params = snapshotPageParams(query)
    if (query.differentOnly !== undefined) params.set('differentOnly', String(query.differentOnly))
    return request<TicketIndexPage>(`${workspacePath(workspaceId)}/tickets?${params}`, { signal })
  },
  relatedServices: (releaseId: string, signal: AbortSignal) =>
    request<RelatedServices>(`${releasePath(releaseId)}/related-services`, { signal }),
  ticket: (workspaceId: string, key: string, signal: AbortSignal) =>
    request<TicketEntry[]>(`${workspacePath(workspaceId)}/tickets/${segment(key)}`, { signal }),
  governancePolicy: (boardId: string, signal: AbortSignal) =>
    request<GovernancePolicy>(`${boardPath(boardId)}/governance`, { signal }),
  updateGovernancePolicy: (boardId: string, input: GovernancePolicyInput) =>
    write<GovernancePolicy>(`${boardPath(boardId)}/governance`, 'PUT', input),
  freezes: (workspaceId: string, signal: AbortSignal) =>
    request<FreezeList>(`/workspaces/${segment(workspaceId)}/freezes`, { signal }),
  createFreeze: (workspaceId: string, input: FreezeInput) =>
    write<Freeze>(`/workspaces/${segment(workspaceId)}/freezes`, 'POST', input),
  cancelFreeze: (workspaceId: string, id: string, reason: string) =>
    write<Freeze>(`/workspaces/${segment(workspaceId)}/freezes/${segment(id)}/cancel`, 'POST', { reason }),
  governanceEvents: (boardId: string, cursor: string, signal: AbortSignal) => request<GovernanceEventPage>(
    `${boardPath(boardId)}/governance/events${cursor ? `?cursor=${segment(cursor)}` : ''}`, { signal },
  ),
  archivePage: (boardId: string, cursor: string, signal: AbortSignal) => request<ArchiveSummaryPage>(
    `${boardPath(boardId)}/archives/page${cursor ? `?cursor=${segment(cursor)}` : ''}`, { signal },
  ),
  archive: (boardId: string, archiveId: string, signal: AbortSignal) => request<Archive>(
    `${boardPath(boardId)}/archives/${segment(archiveId)}`, { signal },
  ),
  rollbackVersions: (boardId: string, cursor: string, signal: AbortSignal) => request<RollbackVersions>(
    `${boardPath(boardId)}/rollback-versions${cursor ? `?cursor=${segment(cursor)}` : ''}`, { signal },
  ),
  rollbacks: (boardId: string, cursor: string, signal: AbortSignal) => request<RollbackPage>(
    `${boardPath(boardId)}/rollbacks${cursor ? `?cursor=${segment(cursor)}` : ''}`, { signal },
  ),
  publishJob: (id: string, signal: AbortSignal) => request<PublishJob>(`/publishes/${segment(id)}`, { signal }),
  releaseCandidates: (releaseId: string, signal: AbortSignal) =>
    request<ConfiguredReleaseCandidates>(`${releasePath(releaseId)}/candidates`, { signal }),
  legacyReleaseCandidates: (releaseId: string, signal: AbortSignal) =>
    request<LegacyReleaseCandidates>(`${releasePath(releaseId)}/legacy-candidates`, { signal }),

  createWorkspace: (name: string) => write<Workspace>('/workspaces', 'POST', { name }),
  connectBoard: (workspaceId: string, input: ConnectBoard) =>
    write<BoardSummary>(`${workspacePath(workspaceId)}/boards`, 'POST', input),
  createDeploymentTemplate: (workspaceId: string, input: DeploymentTemplateDraft) =>
    write<DeploymentTemplateVersion>(templatesPath(workspaceId), 'POST', input),
  updateDeploymentTemplate: (workspaceId: string, templateId: string, expectedVersion: number, input: DeploymentTemplateDraft) =>
    write<DeploymentTemplateVersion>(`${templatesPath(workspaceId)}/${segment(templateId)}`, 'PUT', { ...input, expectedVersion }),
  setDefaultDeploymentTemplate: async (workspaceId: string, templateId: string | null) => {
    await fetchApi(`${templatesPath(workspaceId)}/default`, { method: 'PUT', body: JSON.stringify({ templateId }) })
  },
  applyDeploymentTemplate: (boardId: string, input: ApplyDeploymentTemplate) =>
    write<BoardTemplateState>(`${boardPath(boardId)}/deployment-template`, 'POST', input),
  updateBoardSettings: (id: string, settings: BoardSettingsPatch) =>
    write<BoardConfiguration>(`${boardPath(id)}/settings`, 'PATCH', settings),
  reconcile: (id: string, env: Environment) =>
    submitCommand(`${boardPath(id)}/environments/${env}/reconcile`),
  createRelease: (boardId: string, input: CreateRelease) =>
    write<Board>(`${boardPath(boardId)}/releases`, 'POST', input),
  setReleasePriority: (releaseId: string, input: { expectedRevision: number; priority: ReleasePriority }) =>
    write<Board>(`${releasePath(releaseId)}/priority`, 'PUT', input),
  moveCard: (boardId: string, cardId: string, input: MoveCard) =>
    write<Board>(`${boardPath(boardId)}/cards/${segment(cardId)}`, 'PATCH', input),
  updateDeploymentLines: (boardId: string, input: DeploymentLineSettings) =>
    write<DeploymentLines>(linesPath(boardId), 'PUT', input),
  changeAssignments: (boardId: string, input: AssignmentChange) =>
    write<DeploymentLines>(`${linesPath(boardId)}/assignments`, 'PATCH', input),
  deployCandidate: (boardId: string, candidateId: string, expectedRevision: number, targetIds: string[]) =>
    write<{ runs: Run[] }>(`${boardPath(boardId)}/deployment-lines/candidates/${segment(candidateId)}/deployments`,
      'POST', { expectedRevision, targetIds }),
  retryRun: (boardId: string, id: string) => submitCommand(`${runPath(boardId, id)}/retry`),
  approve: (releaseId: string, candidate: Candidate) =>
    write<Approval>(`${releasePath(releaseId)}/approvals`, 'POST', candidate),
  publish: (releaseId: string, input: PublishInput) =>
    write<PublishJob>(`${releasePath(releaseId)}/publish`, 'POST', input),
  createRollback: (boardId: string, input: RollbackInput) =>
    write<Rollback>(`${boardPath(boardId)}/rollbacks`, 'POST', input),
  abandonRollback: (id: string, reason: string) =>
    write<Rollback>(`/rollbacks/${segment(id)}/abandon`, 'POST', { reason }),
  retryRollback: (boardId: string, id: string) =>
    write<Rollback>(`${boardPath(boardId)}/rollbacks/${segment(id)}/retry`, 'POST'),
  abandonPublish: (id: string, reason: string) =>
    write<PublishJob>(`/publishes/${segment(id)}/abandon`, 'POST', { reason }),
}

export function targetWebhookApi(boardId: string, targetId: string) {
  const path = `${targetPath(boardId, targetId)}/webhooks`
  const endpoint = (id: string) => `${path}/${segment(id)}`
  return {
    list: (signal: AbortSignal) => request<TargetWebhookEndpoints>(`${path}?includeDeleted=true`, { signal }),
    create: (input: WebhookEndpointInput) => write<WebhookEndpoint>(path, 'POST', input),
    update: (id: string, expectedRevision: number, input: WebhookEndpointInput) =>
      write<WebhookEndpoint>(endpoint(id), 'PUT', { ...input, expectedRevision }),
    remove: async (id: string, revision: number) => {
      await fetchApi(`${endpoint(id)}?expectedRevision=${revision}`, { method: 'DELETE' })
    },
    deliveries: (id: string, cursor: string, signal: AbortSignal) => request<WebhookDeliveryPage>(
      `${endpoint(id)}/deliveries${cursor ? `?cursor=${segment(cursor)}` : ''}`, { signal },
    ),
    retry: (id: string, deliveryId: string) =>
      write<WebhookDelivery>(`${endpoint(id)}/deliveries/${segment(deliveryId)}/retry`, 'POST'),
  }
}
