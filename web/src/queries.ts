import { queryOptions } from '@tanstack/react-query'
import type { QueryClient } from '@tanstack/react-query'
import { api, isUnavailable, shareTagged } from './api'
import type { Board, BoardRunSummary, Environment, PublishJob, Rollback, RollbackPage, Run } from './contracts'
import type { DeploymentLines } from './deploymentLineContracts'
import type { GovernancePolicy } from './governanceContracts'
import { localError, t } from './i18n'

const pollMs = 5_000
// 唯讀畫面離開後暫留，返回時先顯示上次內容並立即重讀。設定表單維持不暫留，避免以舊修訂版建立草稿。
export const viewCacheMs = 5 * 60_000

/** 資料符合條件時持續輪詢。資料已無法存取時停止，避免反覆查詢必定失敗的內容。 */
const pollWhile = <T>(active: (data?: T) => boolean) => ({ state }: { state: { data?: T; error: Error | null } }) =>
  !isUnavailable(state.error) && active(state.data) ? pollMs : false
const poll = pollWhile<unknown>(() => true)

export const runQueryKey = (workspaceId: string, boardId: string): string[] =>
  [...queries.board(workspaceId, boardId).queryKey, 'runs']

export const rollbackActive = ({ status }: Rollback) =>
  status === 'queued' || status === 'preparing' || status === 'deploying' || status === 'unknown'

export function refreshTickets(client: QueryClient, workspaceId: string) {
  return client.invalidateQueries({
    queryKey: ['workspace', workspaceId],
    predicate: ({ queryKey: key }) => key[2] === 'control-center' || key[2] === 'ticket' ||
      (key[2] === 'board' && (key.length === 4 || key[4] === 'lines' || key[4] === 'runs' ||
        key.at(-1) === 'detail' || key.includes('related-services') || key.includes('events'))),
  })
}

export const queries = {
  workspaceSettings: (id: string) => queryOptions({
    queryKey: ['workspace', id, 'settings'],
    queryFn: ({ signal }) => api.workspaceSettings(id, signal),
  }),
  ticketMetadata: (id: string, key: string) => queryOptions({
    queryKey: ['workspace', id, 'ticket', key, 'metadata'],
    queryFn: async ({ signal }) => {
      const data = await api.ticketMetadata(id, key, signal)
      if (data.workspaceId !== id || data.ticketKey !== key) throw localError(() => t('shell.responseDoesntMatchCurrentTicket'))
      return data
    },
  }),
  workspaces: () => queryOptions({
    queryKey: ['workspaces'],
    queryFn: ({ signal }) => api.workspaces(signal),
  }),
  boards: (workspaceId: string) => queryOptions({
    queryKey: ['workspace', workspaceId, 'boards'],
    queryFn: ({ signal }) => api.boards(workspaceId, signal),
  }),
  templates: (workspaceId: string) => queryOptions({
    queryKey: ['workspace', workspaceId, 'deployment-templates'],
    queryFn: ({ signal }) => api.deploymentTemplates(workspaceId, signal),
  }),
  templateVersions: (workspaceId: string, templateId: string) => queryOptions({
    queryKey: [...queries.templates(workspaceId).queryKey, templateId, 'versions'],
    queryFn: ({ signal }) => api.deploymentTemplateVersions(workspaceId, templateId, signal),
  }),
  board: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: ['workspace', workspaceId, 'board', boardId],
    queryFn: ({ signal, client, queryKey }) => api.board(boardId, signal, client.getQueryData<Board>(queryKey)),
    structuralSharing: shareTagged<Board>,
    gcTime: viewCacheMs,
    refetchInterval: poll,
  }),
  boardSync: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'sync'],
    gcTime: viewCacheMs,
    queryFn: ({ signal }) => api.boardSync(boardId, signal),
    refetchInterval: poll,
  }),
  settings: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'settings'],
    queryFn: ({ signal }) => api.boardSettings(boardId, signal),
  }),
  boardTemplate: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'deployment-template'],
    queryFn: async ({ signal }) => {
      const data = await api.boardTemplate(boardId, signal)
      if (data.boardId !== boardId) throw localError(() => t('shell.templateDataReturnedByApi'))
      return data
    },
    enabled: Boolean(boardId),
  }),
  lines: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'lines'],
    staleTime: pollMs,
    gcTime: viewCacheMs,
    structuralSharing: shareTagged<DeploymentLines>,
    queryFn: async ({ signal, client, queryKey }) => {
      const data = await api.deploymentLines(boardId, signal, client.getQueryData<DeploymentLines>(queryKey))
      if (data.boardId !== boardId) throw localError(() => t('shell.releaseLinesReturnedByApi'))
      return data
    },
    refetchInterval: poll,
  }),
  target: (workspaceId: string, boardId: string, targetId: string) => queryOptions({
    queryKey: [...queries.lines(workspaceId, boardId).queryKey, 'targets', targetId],
    queryFn: async ({ signal }) => {
      const data = await api.targetRuntime(boardId, targetId, signal)
      if (data.targetId !== targetId) throw localError(() => t('shell.deploymentStatusReturnedByApi'))
      return data
    },
    refetchInterval: poll,
  }),
  runSummary: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...runQueryKey(workspaceId, boardId), 'summary'],
    gcTime: viewCacheMs,
    structuralSharing: shareTagged<BoardRunSummary>,
    queryFn: async ({ signal, client, queryKey }) => {
      const data = await api.runSummary(boardId, signal, client.getQueryData<BoardRunSummary>(queryKey))
      if (data.boardId !== boardId) throw localError(() => t('shell.buildSummaryReturnedByApi'))
      return data
    },
    refetchInterval: poll,
  }),
  runHistory: (workspaceId: string, boardId: string, cursor: string, targetId = '') => queryOptions({
    queryKey: [...runQueryKey(workspaceId, boardId), 'history', cursor, targetId],
    gcTime: viewCacheMs,
    queryFn: async ({ signal }) => {
      const data = await api.runHistory(boardId, { cursor, targetId }, signal)
      if (data.boardId !== boardId) throw localError(() => t('shell.buildHistoryReturnedByApi'))
      return data
    },
    refetchOnWindowFocus: false,
  }),
  environmentRunFailure: (workspaceId: string, boardId: string, environment: Environment) => queryOptions({
    queryKey: [...runQueryKey(workspaceId, boardId), 'failure', environment],
    queryFn: async ({ signal }) => {
      const data = await api.environmentRunFailure(boardId, environment, signal)
      if (data.boardId !== boardId || data.environment !== environment) {
        throw localError(() => t('shell.failureRecordReturnedByApi'))
      }
      return data
    },
    refetchInterval: poll,
  }),
  run: (workspaceId: string, boardId: string, runId: string) => queryOptions({
    queryKey: [...runQueryKey(workspaceId, boardId), 'detail', runId],
    gcTime: viewCacheMs,
    queryFn: ({ signal }) => api.run(boardId, runId, signal),
    refetchInterval: pollWhile<Run>((run) => !run || !['succeeded', 'superseded', 'blocked', 'failed'].includes(run.status)),
  }),
  ticket: (workspaceId: string, key: string) => queryOptions({
    queryKey: ['workspace', workspaceId, 'ticket', key],
    gcTime: viewCacheMs,
    queryFn: ({ signal }) => api.ticket(workspaceId, key, signal),
    enabled: key.length > 0,
    refetchInterval: poll,
  }),
  governancePolicy: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'governance', 'policy'],
    queryFn: async ({ signal }) => {
      const data = await api.governancePolicy(boardId, signal)
      if (data.boardId !== boardId) throw localError(() => t('shell.governancePolicyReturnedByApi'))
      return data
    },
    // 退版保留由下一次正式部署成功解除，持續核對到提示消失。
    refetchInterval: pollWhile<GovernancePolicy>((policy) => Boolean(policy?.rollbackHold)),
  }),
  rollbackVersions: (workspaceId: string, boardId: string, cursor = '') => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'rollback', 'versions', cursor],
    queryFn: ({ signal }) => api.rollbackVersions(boardId, cursor, signal),
  }),
  rollbacks: (workspaceId: string, boardId: string, cursor = '') => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'rollback', 'history', cursor],
    queryFn: ({ signal }) => api.rollbacks(boardId, cursor, signal),
    refetchInterval: pollWhile<RollbackPage>((page) => Boolean(page?.items.some(rollbackActive))),
  }),
  freezes: (workspaceId: string) => queryOptions({
    queryKey: ['workspaces', workspaceId, 'freezes'],
    queryFn: ({ signal }) => api.freezes(workspaceId, signal),
  }),
  governanceEvents: (workspaceId: string, boardId: string, cursor: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'governance', 'events', cursor],
    gcTime: viewCacheMs,
    queryFn: ({ signal }) => api.governanceEvents(boardId, cursor, signal),
    refetchOnWindowFocus: false,
  }),
  archivePage: (workspaceId: string, boardId: string, cursor: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'archives', 'page', cursor],
    gcTime: viewCacheMs,
    queryFn: ({ signal }) => api.archivePage(boardId, cursor, signal),
    refetchOnWindowFocus: false,
  }),
  archive: (workspaceId: string, boardId: string, archiveId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'archives', 'detail', archiveId],
    gcTime: viewCacheMs,
    queryFn: async ({ signal }) => {
      const data = await api.archive(boardId, archiveId, signal)
      if (data.id.toLowerCase() !== archiveId.toLowerCase()) throw localError(() => t('shell.snapshotReturnedByApiDoesnt'))
      return data
    },
    refetchOnWindowFocus: false,
  }),
  relatedServices: (workspaceId: string, boardId: string, releaseId: string, revision: number) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'releases', releaseId, 'related-services', revision],
    queryFn: ({ signal }) => api.relatedServices(releaseId, signal),
  }),
  releaseCandidates: (workspaceId: string, boardId: string, releaseId: string, enabled: boolean) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'releases', releaseId, 'candidates'],
    queryFn: async ({ signal }) => {
      const data = await api.releaseCandidates(releaseId, signal)
      if (data.boardId !== boardId || data.releaseListId !== releaseId) throw localError(() => t('shell.candidatesReturnedByApiDont'))
      return data
    },
    enabled,
    refetchInterval: poll,
  }),
  legacyReleaseCandidates: (workspaceId: string, boardId: string, releaseId: string, revision?: number) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'releases', releaseId, 'legacy-candidates', revision],
    queryFn: async ({ signal }) => {
      const data = await api.legacyReleaseCandidates(releaseId, signal)
      if (data.boardId !== boardId || data.releaseListId !== releaseId) throw localError(() => t('shell.candidatesReturnedByApiDont'))
      return data
    },
    enabled: revision !== undefined,
    refetchInterval: poll,
  }),
  publish: (workspaceId: string, boardId: string, id: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'publishes', id],
    queryFn: ({ signal }) => api.publishJob(id, signal),
    enabled: id.length > 0,
    refetchInterval: pollWhile<PublishJob>((job) => job?.status === 'queued' || job?.status === 'publishing'),
  }),
}

export async function cacheDeploymentLines(client: QueryClient, workspaceId: string, boardId: string, data: DeploymentLines) {
  if (data.boardId !== boardId) throw localError(() => t('shell.releaseLinesReturnedByApi'))
  const { queryKey } = queries.lines(workspaceId, boardId)
  await client.cancelQueries({ queryKey, exact: true })
  client.setQueryData<DeploymentLines>(queryKey, (current) =>
    current && current.revision > data.revision ? current : data,
  )
}
