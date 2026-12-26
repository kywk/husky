import { queryOptions } from '@tanstack/react-query'
import type { QueryClient } from '@tanstack/react-query'
import { api, isUnavailable, shareTagged } from './api'
import type { Board, BoardRunSummary, Environment, Rollback } from './contracts'
import type { DeploymentLines } from './deploymentLineContracts'

const pollMs = 5_000
// 唯讀畫面離開後暫留，返回時先顯示上次內容並立即重讀。設定表單維持不暫留，避免以舊修訂版建立草稿。
export const viewCacheMs = 5 * 60_000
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
      if (data.workspaceId !== id || data.ticketKey !== key) throw new Error('回應與目前主單不符。')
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
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  boardSync: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'sync'],
    gcTime: viewCacheMs,
    queryFn: ({ signal }) => api.boardSync(boardId, signal),
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  settings: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'settings'],
    queryFn: ({ signal }) => api.boardSettings(boardId, signal),
  }),
  boardTemplate: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'deployment-template'],
    queryFn: async ({ signal }) => {
      const data = await api.boardTemplate(boardId, signal)
      if (data.boardId !== boardId) throw new Error('API 回應的樣板套用資訊與目前看板不符。')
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
      if (data.boardId !== boardId) throw new Error('API 回應的部署線與目前看板不符。')
      return data
    },
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  target: (workspaceId: string, boardId: string, targetId: string) => queryOptions({
    queryKey: [...queries.lines(workspaceId, boardId).queryKey, 'targets', targetId],
    queryFn: async ({ signal }) => {
      const data = await api.targetRuntime(boardId, targetId, signal)
      if (data.targetId !== targetId) throw new Error('API 回應的部署狀態與目前目標不符。')
      return data
    },
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  runSummary: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...runQueryKey(workspaceId, boardId), 'summary'],
    gcTime: viewCacheMs,
    structuralSharing: shareTagged<BoardRunSummary>,
    queryFn: async ({ signal, client, queryKey }) => {
      const data = await api.runSummary(boardId, signal, client.getQueryData<BoardRunSummary>(queryKey))
      if (data.boardId !== boardId) throw new Error('API 回應的組版摘要與目前看板不符。')
      return data
    },
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  runHistory: (workspaceId: string, boardId: string, cursor: string, targetId = '') => queryOptions({
    queryKey: [...runQueryKey(workspaceId, boardId), 'history', cursor, targetId],
    gcTime: viewCacheMs,
    queryFn: async ({ signal }) => {
      const data = await api.runHistory(boardId, { cursor, targetId }, signal)
      if (data.boardId !== boardId) throw new Error('API 回應的組版紀錄與目前看板不符。')
      return data
    },
    refetchOnWindowFocus: false,
  }),
  environmentRunFailure: (workspaceId: string, boardId: string, environment: Environment) => queryOptions({
    queryKey: [...runQueryKey(workspaceId, boardId), 'failure', environment],
    queryFn: async ({ signal }) => {
      const data = await api.environmentRunFailure(boardId, environment, signal)
      if (data.boardId !== boardId || data.environment !== environment) {
        throw new Error('API 回應的失敗紀錄與目前目標不符。')
      }
      return data
    },
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  run: (workspaceId: string, boardId: string, runId: string) => queryOptions({
    queryKey: [...runQueryKey(workspaceId, boardId), 'detail', runId],
    gcTime: viewCacheMs,
    queryFn: ({ signal }) => api.run(boardId, runId, signal),
    refetchInterval: (query) => {
      if (isUnavailable(query.state.error)) return false
      const status = query.state.data?.status
      return status && ['succeeded', 'superseded', 'blocked', 'failed'].includes(status) ? false : pollMs
    },
  }),
  ticket: (workspaceId: string, key: string) => queryOptions({
    queryKey: ['workspace', workspaceId, 'ticket', key],
    gcTime: viewCacheMs,
    queryFn: ({ signal }) => api.ticket(workspaceId, key, signal),
    enabled: key.length > 0,
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  governancePolicy: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'governance', 'policy'],
    queryFn: async ({ signal }) => {
      const data = await api.governancePolicy(boardId, signal)
      if (data.boardId !== boardId) throw new Error('API 回應的治理政策與目前看板不符。')
      return data
    },
    // 退版保留由下一次正式部署成功解除，持續核對到提示消失。
    refetchInterval: (query) => !isUnavailable(query.state.error) && query.state.data?.rollbackHold ? pollMs : false,
  }),
  rollbackVersions: (workspaceId: string, boardId: string, cursor = '') => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'rollback', 'versions', cursor],
    queryFn: ({ signal }) => api.rollbackVersions(boardId, cursor, signal),
  }),
  rollbacks: (workspaceId: string, boardId: string, cursor = '') => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'rollback', 'history', cursor],
    queryFn: ({ signal }) => api.rollbacks(boardId, cursor, signal),
    refetchInterval: (query) => !isUnavailable(query.state.error) && query.state.data?.items.some(rollbackActive)
      ? pollMs : false,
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
      if (data.id.toLowerCase() !== archiveId.toLowerCase()) throw new Error('API 回應的快照與指定的封存紀錄不符。')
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
      if (data.boardId !== boardId || data.releaseListId !== releaseId) throw new Error('API 回應的候選與此發版批次不符。')
      return data
    },
    enabled,
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  legacyReleaseCandidates: (workspaceId: string, boardId: string, releaseId: string, revision?: number) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'releases', releaseId, 'legacy-candidates', revision],
    queryFn: async ({ signal }) => {
      const data = await api.legacyReleaseCandidates(releaseId, signal)
      if (data.boardId !== boardId || data.releaseListId !== releaseId) throw new Error('API 回應的候選與此發版批次不符。')
      return data
    },
    enabled: revision !== undefined,
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  publish: (workspaceId: string, boardId: string, id: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'publishes', id],
    queryFn: ({ signal }) => api.publishJob(id, signal),
    enabled: id.length > 0,
    refetchInterval: (query) => {
      if (isUnavailable(query.state.error)) return false
      const status = query.state.data?.status
      return status === 'queued' || status === 'publishing' ? pollMs : false
    },
  }),
}

export async function cacheDeploymentLines(client: QueryClient, workspaceId: string, boardId: string, data: DeploymentLines) {
  if (data.boardId !== boardId) throw new Error('API 回應的部署線與目前看板不符。')
  const { queryKey } = queries.lines(workspaceId, boardId)
  await client.cancelQueries({ queryKey, exact: true })
  client.setQueryData<DeploymentLines>(queryKey, (current) =>
    current && current.revision > data.revision ? current : data,
  )
}
