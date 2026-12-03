export interface RunArtifact {
  id: string
  boardId: string
  runId: string
  candidateId: string
  targetId: string
  operationId: string
  pipelineId: string
  jobId: string
  candidateSha: string
  deploymentArtifactId?: string
  path: string
  filename: string
  sizeBytes: number
  sha256: string
  receivedAt: string
  expiresAt: string
  state: 'available' | 'expired'
}

export interface RunArtifactPage {
  boardId: string
  runId: string
  items: RunArtifact[]
  nextCursor?: string
}
