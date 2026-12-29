import { readFileSync } from 'node:fs'
import type { BoardSummary, Card, DeploymentEvidence, EnvironmentStatus, MergeStep, Run, Workspace } from '../src/contracts'

type Snapshot = DeploymentEvidence & { runId: string; cardIds: string[] }

interface Target {
  id: string
  environment: string
  state: EnvironmentStatus['state']
  current: Snapshot | null
  lastSuccessful?: Snapshot
  latestRun?: Pick<Run, 'id' | 'status'> & { steps?: MergeStep[] }
}

interface TargetScope {
  workspaceId: string
  boardId: string
  targetId: string
}

interface Cell extends TargetScope {
  state: EnvironmentStatus['state'] | 'local'
  snapshotRunId: string | null
  total: number | null
  preview: string[]
}

interface CellPage {
  snapshotRunId: string
  cursor: string | null
  nextCursor: string | null
  items: string[]
}

export interface ControlCenterFixture {
  workspaces: (Workspace & {
    boards: (BoardSummary & {
      cards: (Pick<Card, 'id' | 'branchRef'> & { ticketKey: string; plannedStage: string })[]
      targets: Target[]
    })[]
  })[]
  expected: {
    overview: {
      sixTicketCell: Cell & { pages: CellPage[] }
      localCell: Cell
      unknownCell: Cell & { lastSuccessfulRunId: string }
      warning: TargetScope & { runId: string; cardId: string }
    }
    progress: {
      workspaceId: string
      ticketKey: string
      different: boolean
      services: { boardId: string; targetId: string; environment: string; cardIds: string[] }[]
    }[]
    isolation: TargetScope & {
      visibleBoardIds: string[]
      foreignWorkspaceId: string
      foreignBoardId: string
      foreignSnapshotRunId: string
      ticketKey: string
    }
  }
}

export function loadControlCenterCC01(): ControlCenterFixture {
  const path = new URL('../../docs/api/control-center-cc01.json', import.meta.url)
  return JSON.parse(readFileSync(path, 'utf8')) as ControlCenterFixture
}
