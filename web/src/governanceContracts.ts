export interface GovernanceEvent {
  id: string
  at: string
  actorId: string
  actorName: string
  action: string
  subjectId: string
  detail: Record<string, unknown>
  workspaceWide?: boolean
}

export interface GovernanceEventPage {
  items: GovernanceEvent[]
  nextCursor?: string
}

export interface GovernancePolicy {
  boardId: string
  revision: number
  /** 看板自己的開關；secondApproverForced 為 true 時一律生效。 */
  requireSecondApprover: boolean
  secondApproverForced: boolean
  /** 目前阻擋新發版工作的凍結期。 */
  activeFreeze?: Freeze
  rollbackHold?: RollbackHold
  rollbackHolds?: RollbackHold[]
}

export interface RollbackHold {
  id: string
  rollbackId: string
  archiveId: string
  releaseKey: string
  targetEnvironment: string
  sha: string
  artifactId: string
  rollbackStatus: 'queued' | 'preparing' | 'deploying' | 'succeeded' | 'failed'
  requestReason: string
  createdAt: string
}

export interface Freeze {
  id: string
  /** 省略表示整個工作區。 */
  boardId?: string
  startsAt: string
  endsAt: string
  reason: string
  createdBy: string
  createdAt: string
  cancelledAt?: string
  cancelledBy?: string
  cancelReason?: string
}

export interface FreezeList {
  items: Freeze[]
}

export interface FreezeInput {
  boardId?: string
  startsAt: string
  endsAt: string
  reason: string
}

export interface GovernancePolicyInput {
  expectedRevision: number
  requireSecondApprover: boolean
}
