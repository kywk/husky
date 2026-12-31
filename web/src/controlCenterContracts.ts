import type { Repository, ServerMessage } from './contracts'

export interface TicketRef {
  notes?: string
  externalUrl?: string
  ticketKey: string
  title?: string
}

export interface Column {
  id: string
  label: string
  kind: 'local' | 'role' | 'environment' | 'target'
  role?: 'DEV' | 'SIT' | 'UAT' | 'PROD'
  environment?: string
  boardId?: string
  targetId?: string
}

export interface Version {
  runId: string
  candidateId: string
  operationId: string
  sha: string
  artifactId: string
  pipeline: { id: string; url: string }
  deploymentId: string
  deployedAt: string
  label?: string
}

export interface Failure extends ServerMessage {
  runId: string
  operationId: string
  status: 'ci_failed' | 'deployment_failed'
  at: string
}

export interface Target {
  targetId: string
  name: string
  /** name 是 Husky 的固定名稱時提供。 */
  nameCode?: string
  environment: string
  state: 'empty' | 'confirmed' | 'deploying' | 'unknown'
  current: Version | null
  lastSuccessful: Version | null
  latestFailure?: Failure
}

export interface Cell {
  columnId: string
  coverage: 'complete' | 'partial' | 'unknown' | 'unconfigured'
  totalTickets: number | null
  preview: TicketRef[]
  targets: Target[]
}

export interface Service {
  boardId: string
  name: string
  repository: Repository
}

export interface OverviewRow extends Service {
  cells: Cell[]
}

export interface Warning {
  title?: string
  notes?: string
  externalUrl?: string
  kind: 'merge_conflict'
  boardId: string
  cardId: string
  branchRef: string
  ticketKey?: string
  runId: string
  stepOrdinal: number
  targetId?: string
  lineId?: string
  stageId?: string
}

interface MatrixSnapshot {
  workspaceId: string
  snapshotId: string
  asOf: string
  expiresAt: string
  columns: Column[]
}

export interface Overview extends MatrixSnapshot {
  totals: { boards: number; tickets: number }
  rows: OverviewRow[]
  warnings: Warning[]
}

export interface CellTicketPage {
  workspaceId: string
  boardId: string
  columnId: string
  targetId?: string
  snapshotId: string
  totalTickets: number
  items: TicketRef[]
  nextCursor?: string
}

export interface Position {
  columnId: string
  targetId?: string
  lineId?: string
  stageId?: string
  version?: Version
}

export interface BranchProgress {
  cardId?: string
  branchRef: string
  state: 'local' | 'confirmed' | 'not_current' | 'unknown'
  positions: Position[]
}

export interface ServiceProgress extends Service {
  branches: BranchProgress[]
}

export interface TicketRow extends TicketRef {
  different: boolean
  services: ServiceProgress[]
}

export interface TicketIndexPage extends MatrixSnapshot {
  totalTickets: number
  items: TicketRow[]
  nextCursor?: string
}

export interface SnapshotPageQuery {
  snapshotId?: string
  cursor?: string
  limit?: number
}

export interface CellTicketQuery extends SnapshotPageQuery {
  snapshotId: string
  targetId?: string
}

export interface TicketIndexQuery extends SnapshotPageQuery {
  differentOnly?: boolean
}

export interface RelatedService {
  title?: string
  notes?: string
  externalUrl?: string
  ticketKey: string
  boardId: string
  boardName: string
  highestEnvironment?: string
  state: 'deployed' | 'not_deployed' | 'unknown'
}

export interface RelatedServices {
  items: RelatedService[]
}
