import { ApiError } from './api'
import type { Board, BoardList, Candidate, ConfiguredReleaseCandidates, LegacyReleaseCandidates, PublishJob } from './contracts'

export interface ReleaseCandidate extends Candidate {
  sha?: string
}

export interface Operation {
  kind: 'approve' | 'publish' | 'resume' | 'abandon'
  candidate: ReleaseCandidate
}

export function sameCandidate(left: Candidate | undefined, right: Candidate) {
  return left?.runId === right.runId && left.artifactId === right.artifactId
}

export function validationMessage(code?: string, verification = 'UAT') {
  if (code === 'main_changed') return `main 基底已變動。請重組版、部署 ${verification}，再重新核准 ${verification}。`
  if (code === 'candidate_changed') return `release 內容或目標設定已變動。請核對設定、部署新候選並重新核准 ${verification}。`
}

export const hasCode = (error: unknown, code: string) => error instanceof ApiError && error.code === code

/** 依批次是否綁定部署線，選出驗收環境、現行候選與可發版候選。查詢失敗時傳入 undefined。 */
export function releaseCandidates({ board, releaseId, release, configured, legacy }: {
  board: Board
  releaseId: string
  release?: BoardList
  configured?: ConfiguredReleaseCandidates
  legacy?: LegacyReleaseCandidates
}): { scoped: boolean; verification: string; confirmed: boolean; current?: ReleaseCandidate; available: ReleaseCandidate[] } {
  const scope = release?.releaseScope
  if (scope) {
    const batch = configured?.batch
    const matched = batch?.lineId === scope.lineId && batch.stageId === scope.stageId
      && batch.releaseStageId === scope.releaseStageId ? configured : undefined
    return {
      scoped: true, confirmed: Boolean(matched), current: matched?.current, available: matched?.candidates ?? [],
      verification: matched?.batch.verificationEnvironment ?? '驗收環境',
    }
  }
  const uat = board.environments.UAT
  return {
    scoped: false, confirmed: false, verification: 'UAT',
    current: uat?.state === 'confirmed' && uat.current?.listId === releaseId && uat.current.artifactId
      ? { runId: uat.current.runId, artifactId: uat.current.artifactId, sha: uat.current.sha } : undefined,
    available: legacy && legacy.listRevision === release?.revision ? legacy.candidates : [],
  }
}

/** 對話框開啟後資料可能已更新，送出前核對操作對象仍然有效。 */
export function isValidOperation({ kind, candidate }: Operation, { current, work, candidates, mayStart }: {
  current?: Candidate
  work?: PublishJob
  candidates: Candidate[]
  mayStart: boolean
}) {
  switch (kind) {
    case 'approve': return sameCandidate(current, candidate)
    case 'resume': return work?.status === 'retryable' && sameCandidate(work, candidate)
    case 'abandon': return Boolean(work?.abandonable) && sameCandidate(work, candidate)
    case 'publish': return mayStart && candidates.some((item) => sameCandidate(item, candidate))
  }
}
