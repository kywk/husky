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
}

export interface GovernancePolicyInput {
  expectedRevision: number
  requireSecondApprover: boolean
}
