import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ApiError, api, apiSessionScope } from './api'
import type { Board, Candidate, PublishInput, PublishJob, ReleasePriority } from './contracts'
import { queries } from './queries'
import { sameCandidate, validationMessage, type Operation } from './releaseModel'
import { localError } from './i18n'
import { releases as t } from './i18n/releases'

export type ReleaseActions = ReturnType<typeof useReleaseActions>

/** 發版頁的寫入命令、確認對話框與填寫中的理由。 */
export function useReleaseActions({ board, releaseId, onPublished }: {
  board: Board
  releaseId: string
  onPublished: (publishId: string) => void
}) {
  const client = useQueryClient()
  const [operation, setOperation] = useState<Operation>()
  const [needsRevalidation, setNeedsRevalidation] = useState<Candidate>()
  const [needsReapproval, setNeedsReapproval] = useState(false)
  const [holdId, setHoldId] = useState('')
  const [overrideReason, setOverrideReason] = useState('')
  const [rollbackNote, setRollbackNote] = useState('')
  const [abandonReason, setAbandonReason] = useState('')

  const refreshPolicy = () =>
    void client.invalidateQueries({ queryKey: queries.governancePolicy(board.workspaceId, board.id).queryKey })
  const cacheJob = (work: PublishJob) =>
    client.setQueryData(queries.publish(board.workspaceId, board.id, work.id).queryKey, work)

  const approval = useMutation({
    mutationFn: (candidate: Candidate) => api.approve(releaseId, candidate),
    onSuccess: () => {
      setNeedsReapproval(false)
      setOperation(undefined)
    },
  })
  const publish = useMutation({
    mutationFn: (input: PublishInput) => api.publish(releaseId, input),
    onError: (error, candidate) => {
      if (!(error instanceof ApiError)) return
      if (validationMessage(error.code)) setNeedsRevalidation(candidate)
      if (error.code === 'rollback_acknowledgement_required') {
        const required = (error.details as { holdId?: string } | undefined)?.holdId ?? ''
        if (required !== holdId) setRollbackNote('')
        setHoldId(required)
        refreshPolicy()
      }
      if (error.code === 'approval_predates_rollback') {
        // 讓同一人可以重新核准同一候選，之後不再帶舊的核准 ID。
        approval.reset()
        setNeedsReapproval(true)
        refreshPolicy()
      }
      if (error.code === 'release_frozen' || error.code === 'rollback_in_progress') refreshPolicy()
    },
    onSuccess: (work) => {
      if (work.boardId !== board.id || work.releaseListId !== releaseId) {
        throw localError(() => t.releaseJobReturnedByApi)
      }
      cacheJob(work)
      onPublished(work.id)
      setHoldId('')
      setRollbackNote('')
      setNeedsReapproval(false)
      setOperation(undefined)
    },
  })
  const abandon = useMutation({
    mutationFn: ({ id, reason }: { id: string; reason: string }) => api.abandonPublish(id, reason),
    onSuccess: (work) => {
      cacheJob(work)
      setOperation(undefined)
    },
  })
  const priority = useMutation({
    mutationFn: (value: ReleasePriority) =>
      api.setReleasePriority(releaseId, { expectedRevision: board.revision, priority: value }),
    onSuccess: (updated) => {
      client.setQueryData<Board>(queries.board(board.workspaceId, board.id).queryKey,
        (cached) => cached && cached.revision > updated.revision ? cached : updated)
      void client.invalidateQueries({ queryKey: queries.lines(board.workspaceId, board.id).queryKey, exact: true })
    },
    onError: () => void client.invalidateQueries({ queryKey: queries.board(board.workspaceId, board.id).queryKey, exact: true }),
  })

  const receipt = approval.data
  const ownApproval = receipt?.actorId === apiSessionScope().userId
  const acknowledging = operation?.kind === 'publish' && Boolean(holdId)

  function begin(next: Operation) {
    if (next.kind === 'abandon') {
      abandon.reset()
      setAbandonReason('')
    } else if (next.kind !== 'approve') {
      publish.reset()
      setOverrideReason('')
    }
    setOperation(next)
  }

  /** 必填理由尚未填寫。 */
  function missingReason(overriding: boolean) {
    if (operation?.kind === 'abandon') return !abandonReason.trim()
    return (operation?.kind === 'publish' && overriding && !overrideReason.trim()) || (acknowledging && !rollbackNote.trim())
  }

  function submit({ work, overriding, secondApprover }: { work?: PublishJob; overriding: boolean; secondApprover: boolean }) {
    if (!operation || missingReason(overriding)) return
    const { runId, artifactId } = operation.candidate
    if (operation.kind === 'approve') return approval.mutate({ runId, artifactId })
    if (operation.kind === 'abandon') {
      if (work) abandon.mutate({ id: work.id, reason: abandonReason.trim() })
      return
    }
    const override = operation.kind === 'publish' && overriding
    publish.mutate({
      ...(override ? { freezeOverride: { reason: overrideReason.trim() } } : {}),
      ...(acknowledging ? { rollbackAcknowledgement: { holdId, note: rollbackNote.trim() } } : {}),
      runId,
      artifactId,
      approvalId: (operation.kind === 'resume' ? work?.approvalId : undefined)
        // 雙人規則下自己的核准不能用來發版，交由伺服器挑選其他人的核准。
        ?? (sameCandidate(receipt, operation.candidate) && !((secondApprover || override) && ownApproval)
          ? receipt?.id : undefined),
    })
  }

  return {
    operation, begin, submit, missingReason, cancel: () => setOperation(undefined),
    pending: approval.isPending || publish.isPending || abandon.isPending,
    error: operation?.kind === 'approve' ? approval.error : operation?.kind === 'abandon' ? abandon.error : publish.error,
    receipt, ownApproval, needsRevalidation, needsReapproval, priority, acknowledging, holdId,
    reasons: {
      override: [overrideReason, setOverrideReason], rollback: [rollbackNote, setRollbackNote], abandon: [abandonReason, setAbandonReason],
    } as const,
  }
}
