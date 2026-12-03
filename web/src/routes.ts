import { useOutletContext } from 'react-router'
import type { Board, BoardSummary, Workspace } from './contracts'

const segment = encodeURIComponent

export const workspaceUrl = (id: string) => `/workspaces/${segment(id)}`
export const boardUrl = (workspaceId: string, boardId: string) =>
  `${workspaceUrl(workspaceId)}/boards/${segment(boardId)}`
export const boardEnvironmentsUrl = (workspaceId: string, boardId: string, targetId?: string) =>
  `${boardUrl(workspaceId, boardId)}/environments${targetId ? `?${new URLSearchParams({ target: targetId })}` : ''}`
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
