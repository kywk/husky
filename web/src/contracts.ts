import type { DeploymentTopology, TargetConfig } from './deploymentLineContracts'

export interface Workspace {
  id: string
  name: string
  canManageDeploymentTemplates?: boolean
  canManageGitLab?: boolean
}

export interface WorkspaceGitLab {
  baseUrl: string
  groupIdentifier: string
  includeSubgroups: boolean
  skipTlsVerify: boolean
  authentication: 'none' | 'token' | 'environment'
  credentialRef: string
  webhookSecretRef: string
  revision: number
}

export type WorkspaceGitLabInput = Omit<WorkspaceGitLab, 'revision'> & {
  accessToken?: string
  expectedRevision: number
}

export interface GitLabProject {
  id: string
  name: string
  path: string
  defaultBranch: string
  visibility: string
  archived: boolean
  registered: boolean
  boardId?: string
}

export interface GitLabProjectPage {
  items: GitLabProject[]
  nextCursor?: string
}

export interface Repository {
  provider: string
  instance: string
  projectId: string
  path: string
}

export interface BoardSummary {
  id: string
  workspaceId: string
  name?: string
  revision?: number
  repository: Repository
}

export type Environment = 'DEV' | 'SIT' | 'UAT'
export type ListKind = 'local' | 'dev' | 'sit' | 'release'

export interface Card {
  ticketTitle?: string
  notes?: string
  externalUrl?: string
  id: string
  branchRef: string
  ticketKey?: string
  sha: string
  branchPresent: boolean
  updatedAt: string
}

export interface BoardList {
  id: string
  kind: ListKind
  releaseKey?: string
  revision: number
  cards: Card[]
  releaseScope?: ReleaseScope
  priority?: ReleasePriority
}

export type ReleasePriority = 'normal' | 'hotfix'

interface ReleaseScope {
  lineId: string
  stageId: string
  releaseStageId: string
}

export interface Pipeline {
  id: string
  url: string
}

export interface RoutingObservation {
  controller: string
  receiptId: string
  weightBps: number
  observedAt: string
}

export interface DeploymentEvidence {
  routing?: RoutingObservation
  environment: string
  sha: string
  artifactId: string
  pipeline: Pipeline
  deploymentId: string
  deployedAt: string
}

export interface DeploymentVersion extends DeploymentEvidence {
  runId: string
  listId: string
  releaseKey?: string
}

export interface ActiveDeployment {
  runId: string
  listId: string
  releaseKey?: string
  candidateSha: string
  startedAt: string
  pipeline?: Pipeline
}

export interface QueuedRebuild {
  listId: string
  releaseKey?: string
  listRevision: number
  readyAt: string
}

export interface EnvironmentStatus {
  state: 'empty' | 'confirmed' | 'deploying' | 'unknown'
  current: DeploymentVersion | null
  lastSuccessful: DeploymentVersion | null
  active: ActiveDeployment | null
  queue: QueuedRebuild[]
  waitingReason?: string
  waitingReasonCode?: string
  waitingReasonParams?: Record<string, string>
}

export interface Board extends BoardSummary {
  revision: number
  lists: BoardList[]
  environments: Partial<Record<Environment, EnvironmentStatus>>
}

export interface BoardSyncStatus {
  lastScanAt?: string
  lastSuccessfulScanAt?: string
  scanError?: string
  eventError?: string
}

export interface MoveCard {
  expectedRevision: number
  destinationListId: string
  beforeCardId?: string
}

export type RunStatus = 'queued' | 'merging' | 'blocked' | 'deploying' | 'awaiting_reconciliation'
  | 'ref_sync_pending' | 'succeeded' | 'failed' | 'superseded'
export type MergeStepStatus = 'pending' | 'merged' | 'conflict' | 'missing_branch' | 'failed'
export type DeploymentStatus = 'pending' | 'deploying' | 'succeeded' | 'ci_failed' | 'deployment_failed' | 'unknown'

export interface CardSnapshot {
  cardId: string
  branchRef: string
  ticketKey?: string
  sha: string
  branchPresent: boolean
}

interface UpstreamSnapshot {
  runId: string
  deploymentId: string
  sha: string
}

interface RunSnapshot {
  listRevision: number
  baseSha: string
  upstream?: UpstreamSnapshot
  cards: CardSnapshot[]
}

export interface MergeStep {
  kind: 'upstream' | 'card'
  cardId?: string
  inputSha: string
  status: MergeStepStatus
  resultSha?: string
  conflictFiles?: string[]
}

/** 後端固定句。中文介面直接顯示 reason，其他語言以代碼與參數翻譯。舊資料沒有代碼。 */
export interface ServerMessage {
  reason?: string
  reasonCode?: string
  reasonParams?: Record<string, string>
}

export interface DeploymentAttempt extends ServerMessage {
  operationId: string
  status: DeploymentStatus
  pipeline?: Pipeline
  deploymentId?: string
  startedAt: string
  finishedAt?: string
  evidence?: DeploymentEvidence
}

export interface Run extends ServerMessage {
  lineId?: string
  stageId?: string
  targetId?: string
  targetEnvironment?: string
  configurationRevision?: number
  targetConfig?: TargetConfig
  candidateId?: string
  artifactId?: string
  id: string
  boardId: string
  listId: string
  releaseKey?: string
  environment: Environment
  createdAt: string
  snapshot: RunSnapshot
  previewRef: string
  successRef?: string
  candidateSha?: string
  status: RunStatus
  steps: MergeStep[]
  deployments: DeploymentAttempt[]
}

export interface BoardRunSummary {
  boardId: string
  lists: {
    id: string
    listId: string
    status: RunStatus
    steps: { cardId: string; inputSha: string; status: MergeStepStatus }[]
  }[]
}

export interface RunHistoryPage {
  boardId: string
  items: {
    id: string
    listId?: string
    releaseKey?: string
    environment: string
    lineId: string
    stageId: string
    targetId: string
    targetEnvironment: string
    createdAt: string
    candidateSha?: string
    status: RunStatus
    deploymentStatus?: DeploymentStatus
    pipeline?: Pipeline
  }[]
  nextCursor?: string
}

export interface EnvironmentRunFailure {
  boardId: string
  environment: Environment
  failure?: {
    runId: string
    status: 'ci_failed' | 'deployment_failed'
    at: string
    pipeline?: Pipeline
  } & ServerMessage
}

export interface BoardSettings {
  baseBranch: string
  ticketBranchPattern: string
  ticketBranchPatterns?: string[]
  ticketKeyPattern: string
  environments: Record<Environment, string>
  scanIntervalSeconds: number
  debounceSeconds: number
  debounceMaxSeconds: number
  productionEnvironment?: string
}

export type BoardSettingsPatch = Partial<Omit<BoardSettings, 'environments'>> & {
  environments?: Partial<BoardSettings['environments']>
}

export interface BoardConfiguration extends BoardSettings {
  productionEnvironment?: string
  connection: {
    id: string
    baseUrl: string
    credentialRef: string
    webhookSecretRef?: string
    workspaceManaged?: boolean
  }
}

export type ConnectBoard = {
  name: string
  settings?: BoardSettingsPatch
  topology?: DeploymentTopology
  skipWorkspaceTemplate?: boolean
} & ({
  workspaceGitLab?: never
  gitlab: {
    baseUrl: string
    projectId: string
    projectPath: string
    credentialRef: string
    webhookSecretRef?: string
  }
} | {
  gitlab?: never
  workspaceGitLab: { projectId: string; revision: number }
})

export interface TicketRunProgress extends ServerMessage {
  runId?: string
  runStatus?: RunStatus
  candidateSha?: string
  stepStatus?: MergeStepStatus
  failedStep?: MergeStep
  deploymentStatus?: DeploymentStatus
  pipeline?: Pipeline
}

interface TicketCandidateProof extends DeploymentEvidence {
  runId: string
  cardSha: string
}

export interface TicketAssignment {
  id: string
  lineId: string
  lineName: string
  stageId: string
  stageName: string
  targetId?: string
  targetName?: string
  releaseListId?: string
  releaseKey?: string
  targetState?: EnvironmentStatus['state']
  pending?: boolean
  latestRun?: TicketRunProgress
  current?: TicketCandidateProof
  lastConfirmed?: TicketCandidateProof
}

export interface TicketEntry extends TicketRunProgress {
  title?: string
  notes?: string
  externalUrl?: string
  boardId: string
  repository: Repository
  cardId?: string
  branchRef: string
  listKind?: ListKind
  releaseKey?: string
  assignments?: TicketAssignment[]
  archives: { id: string; releaseKey: string }[]
}

export interface Candidate {
  runId: string
  artifactId: string
}

interface ReleaseBatchBinding extends ReleaseScope {
  configRevision: number
  targetId: string
  verificationEnvironment: string
  productionTargetId?: string
  productionEnvironment?: string
}

interface ReleaseCandidates {
  boardId: string
  releaseListId: string
  candidates: (Candidate & { sha: string })[]
}

export interface LegacyReleaseCandidates extends ReleaseCandidates {
  listRevision: number
}

export interface ConfiguredReleaseCandidates extends ReleaseCandidates {
  batch: ReleaseBatchBinding
  current?: Candidate & { sha: string }
}

export interface Approval extends Candidate {
  id: string
  boardId?: string
  releaseListId?: string
  releaseKey?: string
  actorId: string
  approvedAt: string
  sha: string
  batch?: ReleaseBatchBinding
  targetConfigs?: { verification: TargetConfig; production?: TargetConfig }
}

export interface ReleasePolicy {
  secondApproverRequired: boolean
  rollbackAcknowledgement?: RollbackAcknowledgement
  freezeOverride?: { freezeId: string; reason: string }
}

export interface RollbackAcknowledgement {
  holdId: string
  note: string
}

export interface PublishInput extends Candidate {
  approvalId?: string
  rollbackAcknowledgement?: RollbackAcknowledgement
  freezeOverride?: { reason: string }
}

export type PublishStatus = 'queued' | 'publishing' | 'retryable' | 'revalidation_required' | 'succeeded' | 'abandoned'

export interface PublishJob extends Candidate, ServerMessage {
  id: string
  boardId: string
  releaseListId: string
  status: PublishStatus
  approvalId?: string
  code?: string
  mainSha?: string
  pipeline?: Pipeline
  archiveId?: string
  policy?: ReleasePolicy
  abandonable?: boolean
  requestedBy?: string
  requestedAt?: string
}

export type RollbackStatus = 'unknown' | 'abandoned' | 'queued' | 'preparing' | 'deploying' | 'succeeded' | 'failed'

export interface Rollback extends ServerMessage {
  id: string
  boardId: string
  archiveId: string
  releaseKey: string
  targetEnvironment: string
  sha: string
  artifactId: string
  status: RollbackStatus
  abandonedAt?: string
  abandonedBy?: string
  abandonedReason?: string
  code?: string
  pipeline?: Pipeline
  requestedBy: string
  requestedAt: string
  requestReason: string
  retryable?: boolean
}

export interface RollbackPage {
  items: Rollback[]
  nextCursor?: string
}

export interface RollbackInput {
  archiveId: string
  reason: string
  dataCompatibilityAcknowledged: true
  abandonPublishId?: string
}

export interface ProductionVersion {
  targetEnvironment: string
  releaseKey: string
  sha: string
  artifactId: string
  deployedAt: string
}

export interface RollbackVersion {
  archiveId: string
  releaseKey: string
  sha: string
  artifactId: string
  publishedAt: string
  publishedBy: string
  targetEnvironment: string
}

export interface RollbackVersions {
  enabled: boolean
  current?: ProductionVersion
  targets: { targetEnvironment: string; current?: ProductionVersion }[]
  items: RollbackVersion[]
  nextCursor?: string
}

export interface ArchiveSummary {
  id: string
  releaseKey: string
  runId: string
  publishedAt: string
}

export interface ArchiveSummaryPage {
  items: ArchiveSummary[]
  nextCursor?: string
}

export interface Archive extends ArchiveSummary {
  listId?: string
  uatDeployment?: DeploymentEvidence
  cards: CardSnapshot[] | null
  baseSha: string
  candidateSha: string
  mainSha: string
  artifactId: string
  approval: Approval
  publishedBy: string
  pipeline?: Pipeline
  deploymentId?: string
  productionDeployment?: DeploymentEvidence
  policy?: ReleasePolicy
}
