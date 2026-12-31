import { infiniteQueryOptions, queryOptions, skipToken } from '@tanstack/react-query'
import { ApiError, api } from './api'
import { viewCacheMs } from './queries'
import { localError, t } from './i18n'

export interface OverviewCellScope {
  boardId: string
  columnId: string
  targetId?: string
  snapshotId: string
}

const cellLimit = 5
const indexLimit = 25
const snapshotOptions = {
  staleTime: Infinity,
  gcTime: 0,
  refetchOnWindowFocus: false,
  refetchOnReconnect: false,
}

// 返回矩陣時先顯示上次的快照，同時取得新的快照。
const revisitOptions = { gcTime: viewCacheMs, refetchOnMount: 'always' } as const

const controlCenterQueryKey = (workspaceId: string) => ['workspace', workspaceId, 'control-center'] as const

export function overviewQuery(workspaceId: string) {
  return queryOptions({
    ...snapshotOptions,
    ...revisitOptions,
    queryKey: [...controlCenterQueryKey(workspaceId), 'overview'],
    queryFn: async ({ signal }) => {
      const data = await api.overview(workspaceId, signal)
      if (data.workspaceId !== workspaceId) throw localError(() => t('overview.overviewReturnedByApiDoesnt'))
      return data
    },
  })
}

export function overviewCellQuery(workspaceId: string, scope: OverviewCellScope | null) {
  return infiniteQueryOptions({
    ...snapshotOptions,
    queryKey: [...controlCenterQueryKey(workspaceId), 'cell', scope, cellLimit],
    queryFn: scope ? async ({ signal, pageParam: cursor }) => {
      const { boardId, columnId, targetId, snapshotId } = scope
      const data = await api.overviewCellTickets(workspaceId, boardId, columnId, { targetId, snapshotId, cursor, limit: cellLimit }, signal)
      if (data.workspaceId !== workspaceId || data.boardId !== boardId ||
        data.columnId !== columnId || data.targetId !== targetId || data.snapshotId !== snapshotId) {
        throw localError(() => t('overview.ticketListReturnedByApi'))
      }
      return data
    } : skipToken,
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page) => page.nextCursor,
  })
}

type IndexCursor = { snapshotId: string; cursor: string }

export function ticketIndexQuery(workspaceId: string, differentOnly: boolean) {
  return infiniteQueryOptions({
    ...snapshotOptions,
    ...revisitOptions,
    queryKey: [...controlCenterQueryKey(workspaceId), 'ticket-index', differentOnly, indexLimit],
    queryFn: async ({ signal, pageParam }) => {
      const data = await api.ticketIndex(workspaceId, { ...pageParam, differentOnly, limit: indexLimit }, signal)
      if (data.workspaceId !== workspaceId || (pageParam && data.snapshotId !== pageParam.snapshotId)) {
        throw localError(() => t('overview.ticketIndexReturnedByApi'))
      }
      return data
    },
    initialPageParam: undefined as IndexCursor | undefined,
    getNextPageParam: (page) => page.nextCursor
      ? { cursor: page.nextCursor, snapshotId: page.snapshotId }
      : undefined,
  })
}

export function snapshotIssue(error: unknown) {
  if (!(error instanceof ApiError)) return undefined
  switch (error.code) {
    case 'snapshot_scope_changed':
      return t('overview.visibleServicesHaveChangedReload')
    case 'snapshot_expired':
      return t('overview.querySnapshotHasExpiredReload')
    case 'invalid_snapshot':
    case 'invalid_cursor':
      return t('overview.thisResultsPageIsNo')
  }
}
