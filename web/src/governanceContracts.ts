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
