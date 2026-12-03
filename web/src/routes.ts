import { useOutletContext } from 'react-router'
import type { Board, BoardSummary, Workspace } from './contracts'

const segment = encodeURIComponent

export const workspaceUrl = (id: string) => `/workspaces/${segment(id)}`
export const boardUrl = (workspaceId: string, boardId: string) =>
  `${workspaceUrl(workspaceId)}/boards/${segment(boardId)}`
export const boardEnvironmentsUrl = (workspaceId: string, boardId: string, targetId?: string) =>
  `${boardUrl(workspaceId, boardId)}/environments${targetId ? `?${new URLSearchParams({ target: targetId })}` : ''}`
export const boardLineSettingsUrl = (workspaceId: string, boardId: string, selection?: { target?: string; line?: string; stage?: string }) => {
  const params = new URLSearchParams()
  if (selection?.target) {
    params.set('section', 'targets')
    params.set('target', selection.target)
  }
  if (selection?.line) params.set('line', selection.line)
  if (selection?.stage) params.set('stage', selection.stage)
  return `${boardUrl(workspaceId, boardId)}/lines/settings${params.size ? `?${params}` : ''}`
}
export const ticketUrl = (workspaceId: string, key?: string) =>
  `${workspaceUrl(workspaceId)}/tickets${key ? `/${segment(key)}` : ''}`
export const runUrl = (workspaceId: string, boardId: string, runId: string) =>
  `${boardUrl(workspaceId, boardId)}/runs/${segment(runId)}`

export interface WorkspaceScope {
  workspace: Workspace
  boards: BoardSummary[]
}

export interface BoardScope {
  board: Board
  stale: boolean
}

export const useWorkspace = () => useOutletContext<WorkspaceScope>()
export const useBoardSummary = () => useOutletContext<BoardSummary>()
export const useBoard = () => useOutletContext<BoardScope>()
