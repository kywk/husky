import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { ApiError, api } from './api'
import { isSamePosition, placementChange, type PlacementChange } from './cardPlacement'
import type { Board } from './contracts'
import type { AssignmentLocation, CreateRelease, DeploymentLine, DeploymentLines } from './deploymentLineContracts'
import type { BoardColumn, CardSelection } from './lineBoard'
import { cacheDeploymentLines, queries } from './queries'
import { localError, t } from './i18n'

interface WriteOptions {
  board: Board
  data?: DeploymentLines
  readOnly: boolean
  focusedCard: string | null
  laneRegion: RefObject<HTMLDivElement | null>
}

export function useBoardWrites({ board, data, readOnly, focusedCard, laneRegion }: WriteOptions) {
  const client = useQueryClient()
  const boardKey = queries.board(board.workspaceId, board.id).queryKey
  const linesKey = queries.lines(board.workspaceId, board.id).queryKey
  const runSummaryKey = queries.runSummary(board.workspaceId, board.id).queryKey
  const moveFocus = useRef<{ columnId: string; cardId: string } | null>(null)
  const [action, setAction] = useState<{ kind: 'move' | 'add'; selection: CardSelection }>()
  const [creating, setCreating] = useState<{ scope?: { line: DeploymentLine; revision: number } }>()
  const [feedback, setFeedback] = useState<{ text: string; error?: boolean; transient?: boolean }>()

  // 成功訊息浮在畫面右上，不推動版面，數秒後收起。衝突與錯誤留在原處等使用者處理。
  useEffect(() => {
    if (!feedback?.transient) return
    const timer = window.setTimeout(() => setFeedback((current) => current === feedback ? undefined : current), 3_000)
    return () => window.clearTimeout(timer)
  }, [feedback])

  async function acceptBoard(updated: Board) {
    if (updated.id !== board.id || updated.workspaceId !== board.workspaceId) {
      throw localError(() => t('board.boardIdReturnedByApi'))
    }
    await client.cancelQueries({ queryKey: boardKey, exact: true })
    client.setQueryData<Board>(boardKey, (current) =>
      current && current.revision > updated.revision ? current : updated,
    )
  }

  async function refresh(throwOnError = false) {
    await Promise.all([
      client.refetchQueries({ queryKey: boardKey, exact: true }, { throwOnError }),
      client.refetchQueries({ queryKey: linesKey, exact: true }, { throwOnError }),
    ])
  }

  function refreshDetail() {
    if (!focusedCard) return
    return client.invalidateQueries({
      queryKey: [...boardKey, 'card', focusedCard], predicate: query => query.queryKey.at(-1) === 'detail',
    })
  }

  const place = useMutation({
    mutationFn: async (change: PlacementChange) => {
      if ('localOrder' in change) {
        await acceptBoard(await api.moveCard(board.id, change.cardId, change.localOrder))
        await client.invalidateQueries({ queryKey: linesKey, exact: true })
      } else {
        const updated = await api.changeAssignments(board.id, change)
        await cacheDeploymentLines(client, board.workspaceId, board.id, updated)
        await client.invalidateQueries({ queryKey: boardKey, exact: true })
      }
      void client.invalidateQueries({ queryKey: runSummaryKey, exact: true })
      await refreshDetail()
    },
    onSuccess: (_, change) => {
      setAction(undefined)
      setFeedback({ get text() { return 'operation' in change && change.operation === 'add'
        ? t('board.assignedToColumnCount', { count: change.destinations.length }) : t('board.cardPositionSaved') }, transient: true })
    },
    onError: async (error) => {
      moveFocus.current = null
      if (error instanceof ApiError && error.code === 'revision_conflict') {
        setAction(undefined)
        setFeedback({ get text() { return t('board.boardOrderHasChangedReloading') } })
        try {
          await Promise.all([refresh(true), refreshDetail()])
          setFeedback({ get text() { return t('board.boardOrderHasChangedAnd') } })
        } catch {
          setFeedback({ get text() { return t('board.boardOrderHasChangedBut') }, error: true })
        }
        return
      }
      setFeedback({ get text() { return error.message }, error: true })
      try {
        await refresh(true)
      } catch {
        setAction(undefined)
        setFeedback({ get text() { return t('board.reloadingFailedRefreshBoard', { message: error.message }) }, error: true })
      }
    },
  })
  const create = useMutation({
    mutationFn: async (input: CreateRelease) => {
      await acceptBoard(await api.createRelease(board.id, input))
      await client.invalidateQueries({ queryKey: linesKey, exact: true })
    },
    onSuccess: () => {
      setCreating(undefined)
      setFeedback({ get text() { return t('board.releaseAdded') }, transient: true })
    },
    onError: async (error) => {
      if (error instanceof ApiError && error.code === 'revision_conflict') {
        setCreating(undefined)
        await refresh()
        setFeedback({ get text() { return t('board.releaseLinesOrBatchesHave') }, error: true })
      }
    },
  })

  const locked = readOnly || place.isPending || create.isPending

  // A successful mutation can precede the DOM commit that closes the dialog
  // and enables the destination. Focus only after both have happened.
  useLayoutEffect(() => {
    const destination = moveFocus.current
    if (!destination || action || !place.isSuccess || locked) return
    moveFocus.current = null
    const column = `[data-column-id="${CSS.escape(destination.columnId)}"]`
    const card = `[data-card-id="${CSS.escape(destination.cardId)}"]`
    const trigger = laneRegion.current?.querySelector<HTMLButtonElement>(`${column} ${card} [data-move-card]`)
    if (trigger?.getClientRects().length) {
      trigger.closest('.work-card')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
      trigger.focus({ preventScroll: true })
    } else laneRegion.current?.focus({ preventScroll: true })
  }, [action, laneRegion, locked, place.isSuccess])

  function isNoOp(selected: CardSelection, column: BoardColumn, beforeId?: string) {
    return !!data && isSamePosition(selected, column.id, beforeId, data, board.revision)
  }

  function moveCard(selected: CardSelection, column: BoardColumn, beforeId?: string) {
    if (locked || !data) return
    if (isNoOp(selected, column, beforeId)) {
      setAction(undefined)
      return
    }
    setFeedback(undefined)
    if (action?.kind === 'move') moveFocus.current = { columnId: column.id, cardId: selected.entry.card.id }
    const change = placementChange(selected, column, data.localListId, beforeId)
    if (change) place.mutate(change)
  }

  function addDestinations(selected: CardSelection, destinations: BoardColumn[]) {
    if (locked) return
    const locations = destinations.flatMap(({ location }): AssignmentLocation[] => location ? [location] : [])
    if (!locations.length) return
    setFeedback(undefined)
    place.mutate({ expectedRevision: selected.revision, cardId: selected.entry.card.id, operation: 'add', destinations: locations })
  }

  function openCardAction(kind: 'move' | 'add', selected: CardSelection) {
    place.reset()
    setFeedback(undefined)
    setAction({ kind, selection: selected })
  }

  return {
    place, create, locked, refresh, feedback, setFeedback, action, setAction, creating, setCreating,
    isNoOp, moveCard, addDestinations, openCardAction,
  }
}
