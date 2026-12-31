import { useOutletContext } from 'react-router'
import { common } from './i18n/common'
import type { Board, BoardSummary, Workspace } from './contracts'

const segment = encodeURIComponent

export const workspaceUrl = (id: string) => `/workspaces/${segment(id)}`
export const boardUrl = (workspaceId: string, boardId: string) =>
  `${workspaceUrl(workspaceId)}/boards/${segment(boardId)}`
export const cardDetailUrl = (workspaceId: string, boardId: string, cardId: string) =>
  `${boardUrl(workspaceId, boardId)}?${new URLSearchParams({ card: cardId, detail: '1' })}`
export const boardName = ({ name, repository }: BoardSummary) =>
  name || repository.path?.split('/').at(-1) || repository.projectId || common.serviceBoard
export const boardEnvironmentsUrl = (workspaceId: string, boardId: string, targetId?: string) =>
  `${boardUrl(workspaceId, boardId)}/environments${targetId ? `?${new URLSearchParams({ target: targetId })}` : ''}`
export const runHistoryUrl = (workspaceId: string, boardId: string, targetId?: string, cursor?: string) => {
  const params = new URLSearchParams()
  if (targetId) params.set('target', targetId)
  if (cursor) params.set('cursor', cursor)
  return `${boardUrl(workspaceId, boardId)}/runs${params.size ? `?${params}` : ''}`
}
export const lineSettingsUrl = (workspaceId: string, boardId: string, selection?: { target?: string; line?: string; stage?: string }) => {
  const params = new URLSearchParams()
  if (selection?.target) {
    params.set('section', 'targets')
    params.set('target', selection.target)
  }
  if (selection?.line) params.set('line', selection.line)
  if (selection?.stage) params.set('stage', selection.stage)
  return `${boardUrl(workspaceId, boardId)}/lines/settings${params.size ? `?${params}` : ''}`
}
export const rollbackUrl = (workspaceId: string, boardId: string, abandonPublishId?: string) =>
  `${boardUrl(workspaceId, boardId)}/archives/rollback${abandonPublishId ? `?${new URLSearchParams({ abandon: abandonPublishId })}` : ''}`
export const ticketUrl = (workspaceId: string, key?: string) =>
  `${workspaceUrl(workspaceId)}/tickets${key ? `/${segment(key)}` : ''}`
export const runUrl = (workspaceId: string, boardId: string, runId: string) =>
  `${boardUrl(workspaceId, boardId)}/runs/${segment(runId)}`

export interface WorkspaceScope {
  workspace: Workspace
  boards: BoardSummary[]
}

export interface BoardRouteScope {
  detailActions: HTMLDivElement | null
  board: BoardSummary
  workspace: Workspace
}

export interface BoardScope {
  detailActions: HTMLDivElement | null
  board: Board
  stale: boolean
}

export const useWorkspace = () => useOutletContext<WorkspaceScope>()
export const useBoardRoute = () => useOutletContext<BoardRouteScope>()
export const useBoardSummary = () => useBoardRoute().board
export const useBoard = () => useOutletContext<BoardScope>()
