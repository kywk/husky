import type { Candidate, Pipeline, ReleasePriority, RoutingObservation, RunStatus } from './contracts'

export type StageKind = 'tracking' | 'deploy' | 'release'
export type TriggerMode = 'after_merge' | 'manual' | 'approval_only'

export interface TargetCI {
  triggerMode: TriggerMode
  deploymentJob: string | null
  artifactPaths: string[]
}

export interface TargetConfig {
  targetId: string
  environment: string
  successRef?: string
  configurationRevision?: number
  ci: TargetCI
}

export interface DeploymentStage {
  id: string
  name: string
  kind: StageKind
  targetId?: string
  upstreamTargetId?: string
}

export interface DeploymentLine {
  id: string
  name: string
  stages: DeploymentStage[]
}

export interface DeploymentTarget {
  id: string
  name: string
  environment: string
  successBranch?: string
  ci?: TargetCI
}

export interface DeploymentTopology {
  lines: DeploymentLine[]
  targets: DeploymentTarget[]
}

export interface ReleaseBatch {
  id: string
  releaseKey: string
  position: number
  lineId?: string
  stageId?: string
  releaseStageId?: string
  priority?: ReleasePriority
}

export interface ReleaseBatchScope {
  lineId: string
  stageId: string
  releaseStageId: string
}

export type CreateRelease = { releaseKey: string } | (ReleaseBatchScope & { releaseKey: string; expectedRevision: number })

export interface ConfiguredReleaseCandidates {
  boardId: string
  releaseListId: string
  batch: (ReleaseBatchScope & {
    configRevision: number
    targetId: string
    verificationEnvironment: string
    productionTargetId?: string
    productionEnvironment?: string
  }) | null
  current?: Candidate & { sha: string }
  candidates: (Candidate & { sha: string })[]
}

export interface AssignmentLocation {
  lineId: string
  stageId: string
  releaseListId?: string
}

export interface DeploymentAssignment extends AssignmentLocation {
  id: string
  cardId: string
  position: number
}

export interface DeploymentLines extends DeploymentTopology {
  boardId: string
  revision: number
  configRevision: number
  localListId: string
  releaseBatches: ReleaseBatch[]
  assignments: DeploymentAssignment[]
}

export interface DeploymentLineSettings extends DeploymentTopology {
  expectedRevision: number
}

type AssignmentDestination = AssignmentLocation & { beforeAssignmentId?: string }

export type AssignmentChange = { expectedRevision: number; cardId: string } & (
  | { operation: 'add'; destinations: AssignmentDestination[] }
  | { operation: 'move'; assignmentId: string; destinations: [] | [AssignmentDestination] }
)

export interface TargetVersion {
  runId: string
  candidateId?: string
  lineId: string
  stageId: string
  listId?: string
  releaseKey?: string
  environment?: string
  sha: string
  artifactId: string
  pipeline?: Pipeline
  deploymentId: string
  deployedAt: string
  routing?: RoutingObservation
  archiveId?: string
}

export interface TargetRun {
  runId?: string
  lineId: string
  stageId: string
  listId?: string
  status: RunStatus
  candidateSha?: string
  reason?: string
  readyAt?: string
  pipeline?: Pipeline
}

export interface TargetRuntime {
  targetId: string
  targetEnvironment: string
  state: 'empty' | 'confirmed' | 'deploying' | 'unknown'
  current?: TargetVersion
  active?: TargetRun
  latest?: TargetRun
  queue: TargetRun[]
}
