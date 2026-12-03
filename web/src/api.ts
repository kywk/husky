import type { ConfiguredReleaseCandidates,
  Approval, Archive, ArchiveSummaryPage, Board, BoardConfiguration, BoardSettingsPatch, BoardSummary, BoardSyncStatus, Candidate, ConnectBoard,
  BoardRunSummary, Environment, EnvironmentRunFailure, LegacyReleaseCandidates, MoveCard, PublishInput, PublishJob,
  GitLabProjectPage, Run, RunHistoryPage, TicketEntry, Workspace, WorkspaceGitLab, WorkspaceGitLabInput,
} from './contracts'
import type {
  AssignmentChange, CreateRelease, DeploymentLineSettings, DeploymentLines, TargetRuntime,
} from './deploymentLineContracts'
import type {
  ApplyDeploymentTemplate, BoardTemplateState, DeploymentTemplateCatalog, DeploymentTemplateDraft, DeploymentTemplateVersion,
} from './deploymentTemplateContracts'
import type {
  CellTicketPage, CellTicketQuery, Overview, SnapshotPageQuery, TicketIndexPage, TicketIndexQuery,
} from './controlCenterContracts'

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
let bearerToken = ''
let browserSession: { csrfToken: string; expire: () => void } | undefined

export function setBearerToken(token: string) {
  bearerToken = token
}

export function activateBrowserSession(csrfToken: string, expire: () => void) {
  const session = { csrfToken, expire }
  browserSession = session
  return () => {
    if (browserSession === session) browserSession = undefined
  }
}

async function fetchFromHusky(path: string, options: RequestInit = {}): Promise<Response> {
  const session = browserSession
  const method = options.method ?? 'GET'
  const headers = new Headers({ Accept: 'application/json' })
  if (session && !['GET', 'HEAD', 'OPTIONS'].includes(method)) {
    headers.set('X-CSRF-Token', session.csrfToken)
  }
  if (!session && bearerToken) headers.set('Authorization', `Bearer ${bearerToken}`)
  if (options.body) headers.set('Content-Type', 'application/json')

  let response: Response
  try {
    response = await fetch(import.meta.env.BASE_URL + path, {
      ...options, cache: 'no-store', credentials: 'same-origin', mode: 'same-origin', headers,
    })
  } catch (error) {
    if (options.signal?.aborted) throw error
    throw new Error('無法連線至 Husky API。請稍後重試。')
  }
  if (!response.ok) {
    if (response.status === 401 && session && browserSession === session) {
      browserSession = undefined
      session.expire()
    }
    const body = await response.json().catch(() => null)
    const error = body?.error ?? body
    const code = typeof error?.code === 'string' ? error.code : undefined
    const message = code === 'repository_already_registered' ? '此 GitLab 專案已有看板。'
      : response.status === 401 ? '登入已失效，請重新登入。'
      : response.status === 403 ? '你的身分無法執行這項操作。'
      : typeof error?.message === 'string' ? error.message : `Husky API 回應 HTTP ${response.status}。`
    throw new ApiError(response.status, message, code, error?.details)
  }
  return response
}

function fetchApi(path: string, options?: RequestInit) {
  return fetchFromHusky('api/v1' + path, options)
}

async function readJSON<T>(response: Response): Promise<T> {
  if (!(response.headers.get('content-type') ?? '').includes('json')) {
    throw new Error('Husky API 回應格式錯誤。請確認 API 服務可用。')
  }
  return response.json()
}

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  return readJSON<T>(await fetchApi(path, options))
}

export interface NamedSession {
  user: { id: string; displayName: string; email?: string }
  expiresAt: string
  csrfToken: string
}

export type SessionStatus = { mode: 'development' } | { mode: 'oidc'; session?: NamedSession }

export async function loadBrowserSession(signal: AbortSignal): Promise<SessionStatus> {
  try {
    const session = await request<NamedSession>('/session', { signal })
    if (!session?.user?.id || typeof session.user.displayName !== 'string' ||
      typeof session.csrfToken !== 'string' || !session.csrfToken ||
      !Number.isFinite(Date.parse(session.expiresAt))) {
      throw new Error('登入工作階段回應格式錯誤。')
    }
    return { mode: 'oidc', session }
  } catch (error) {
    if (error instanceof ApiError) {
      if (error.status === 401 && error.code === 'unauthenticated') return { mode: 'oidc' }
      if (error.status === 404 && error.code === 'oidc_not_enabled') return { mode: 'development' }
    }
    throw error
  }
}

export async function logoutBrowserSession() {
  const response = await fetchFromHusky('auth/logout', { method: 'POST' })
  if (response.status === 204) return
  const { redirectTo } = await readJSON<{ redirectTo: string }>(response)
  const url = new URL(redirectTo)
  if (url.protocol !== 'https:' || url.username || url.password) throw new Error('登出網址無效。')
  return url.href
}

const boardPath = (id: string) => `/boards/${segment(id)}`
const workspacePath = (id: string) => `/workspaces/${segment(id)}`
const workspaceGitLabPath = (id: string) => `${workspacePath(id)}/gitlab`
const templatesPath = (id: string) => `${workspacePath(id)}/deployment-templates`
const runPath = (boardId: string, id: string) => `${boardPath(boardId)}/deployment-lines/runs/${segment(id)}`
const releasePath = (id: string) => `/releases/${segment(id)}`
const linesPath = (id: string) => `${boardPath(id)}/lines`

function write<T>(path: string, method: 'POST' | 'PATCH' | 'PUT', body?: object) {
  return request<T>(path, { method, body: body ? JSON.stringify(body) : undefined })
}

async function submitCommand(path: string) {
  const response = await fetchApi(path, { method: 'POST' })
  if (response.status !== 202 && response.status !== 204) {
    throw new Error('Husky API 未確認接受操作。請重新讀取狀態。')
  }
}

function snapshotPageParams(query: SnapshotPageQuery) {
  const params = new URLSearchParams()
  if (query.snapshotId !== undefined) params.set('snapshotId', query.snapshotId)
  if (query.cursor !== undefined) params.set('cursor', query.cursor)
  if (query.limit !== undefined) params.set('limit', String(query.limit))
  return params
}

export const api = {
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
  board: (id: string, signal: AbortSignal) => request<Board>(boardPath(id), { signal }),
  boardSync: (id: string, signal: AbortSignal) => request<BoardSyncStatus>(`${boardPath(id)}/sync`, { signal }),
  deploymentLines: (id: string, signal: AbortSignal) => request<DeploymentLines>(linesPath(id), { signal }),
  targetRuntime: (id: string, targetId: string, signal: AbortSignal) => request<TargetRuntime>(
    `${boardPath(id)}/deployment-lines/targets/${segment(targetId)}/runtime`, { signal },
  ),
  boardSettings: (id: string, signal: AbortSignal) =>
    request<BoardConfiguration>(`${boardPath(id)}/settings`, { signal }),
  runSummary: (boardId: string, signal: AbortSignal) => request<BoardRunSummary>(
    `${boardPath(boardId)}/runs/summary`, { signal },
  ),
  runHistory: (boardId: string, cursor: string, signal: AbortSignal) => request<RunHistoryPage>(
    `${boardPath(boardId)}/runs/history${cursor ? `?cursor=${segment(cursor)}` : ''}`, { signal },
  ),
  environmentRunFailure: (boardId: string, environment: Environment, signal: AbortSignal) =>
    request<EnvironmentRunFailure>(`${boardPath(boardId)}/environments/${environment}/run-failure`, { signal }),
  run: (boardId: string, id: string, signal: AbortSignal) => request<Run>(runPath(boardId, id), { signal }),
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
  ticket: (workspaceId: string, key: string, signal: AbortSignal) =>
    request<TicketEntry[]>(`${workspacePath(workspaceId)}/tickets/${segment(key)}`, { signal }),
  archivePage: (boardId: string, cursor: string, signal: AbortSignal) => request<ArchiveSummaryPage>(
    `${boardPath(boardId)}/archives/page${cursor ? `?cursor=${segment(cursor)}` : ''}`, { signal },
  ),
  archive: (boardId: string, archiveId: string, signal: AbortSignal) => request<Archive>(
    `${boardPath(boardId)}/archives/${segment(archiveId)}`, { signal },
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
}
