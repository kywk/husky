import { queryOptions } from '@tanstack/react-query'
import type { QueryClient } from '@tanstack/react-query'
import { api, isUnavailable } from './api'
import type { DeploymentLines } from './deploymentLineContracts'

const pollMs = 5_000

export const queries = {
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
    queryFn: ({ signal }) => api.board(boardId, signal),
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
    queryFn: async ({ signal }) => {
      const data = await api.deploymentLines(boardId, signal)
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
  runs: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'runs'],
    queryFn: ({ signal }) => api.runs(boardId, signal),
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  run: (workspaceId: string, boardId: string, runId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'runs', runId],
    queryFn: ({ signal }) => api.run(runId, signal),
    refetchInterval: (query) => {
      if (isUnavailable(query.state.error)) return false
      const status = query.state.data?.status
      return status && ['succeeded', 'superseded', 'blocked', 'failed'].includes(status) ? false : pollMs
    },
  }),
  ticket: (workspaceId: string, key: string) => queryOptions({
    queryKey: ['workspace', workspaceId, 'ticket', key],
    queryFn: ({ signal }) => api.ticket(workspaceId, key, signal),
    enabled: key.length > 0,
    refetchInterval: (query) => isUnavailable(query.state.error) ? false : pollMs,
  }),
  archives: (workspaceId: string, boardId: string) => queryOptions({
    queryKey: [...queries.board(workspaceId, boardId).queryKey, 'archives'],
    queryFn: ({ signal }) => api.archives(boardId, signal),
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
