import type { Pipeline, Repository } from './contracts'
import type { DeploymentAssignment } from './deploymentLineContracts'

export interface CardScope {
  boardId: string
  cardId: string
}

export interface CardPage<T> {
  items: T[]
  nextCursor?: string
}

export interface CardConflict {
  runId: string
  stepOrdinal: number
  inputSha: string
  conflictFiles: string[]
  lineId?: string
  stageId?: string
}

export interface CardPosition {
  columnId: string
  targetId: string
  lineId?: string
  stageId?: string
  version: {
    runId: string
    candidateId: string
    operationId: string
    sha: string
    artifactId: string
    pipeline: Pipeline
    deploymentId: string
    deployedAt: string
  }
}

export interface CardDetail extends CardScope {
  repository: Repository
  branchRef: string
  ticketKey?: string
  title?: string
  archived: boolean
  assignments: (DeploymentAssignment & { lineName: string; stageName: string; releaseKey?: string })[]
  positions: CardPosition[]
  conflicts: CardPage<CardConflict>
}

export interface CardComment extends CardScope {
  id: string
  author: { id: string; displayName: string }
  body: string
  createdAt: string
}

export interface CardCommentInput {
  body: string
  clientRequestId: string
}

interface MergeRequestBranch {
  repository: Repository
  branchRef: string
}

export interface CardMergeRequest {
  provider: string
  id: string
  iid: string
  title: string
  state: string
  url: string
  source: MergeRequestBranch
  target: MergeRequestBranch
  updatedAt: string
}

export interface CardMergeRequestPage extends CardScope, CardPage<CardMergeRequest> {
  provider: string
  state: 'ready' | 'stale'
  fetchedAt: string
}
