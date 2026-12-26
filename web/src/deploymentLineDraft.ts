import type {
  DeploymentLineSettings, DeploymentLines, DeploymentStage, DeploymentTarget, ReleaseBatch, StageKind,
} from './deploymentLineContracts'
import { batchScope } from './lineBoard'

export interface DraftRow { key: string; isNew?: true }
export type StageDraft = Omit<DeploymentStage, 'targetId' | 'upstreamTargetId'> & DraftRow & {
  targetKey?: string
  upstreamKey?: string
}
export type TargetDraft = DeploymentTarget & DraftRow
export type LineDraft = { id: string; name: string; stages: StageDraft[] } & DraftRow
export interface Draft { expectedRevision: number; lines: LineDraft[]; targets: TargetDraft[] }

export const stageKinds: Record<StageKind, string> = { tracking: '追蹤', deploy: '部署', release: '正式發版' }
export const defaultKinds = new Map<string, StageKind>([['dev', 'deploy'], ['sit', 'deploy'], ['uat', 'deploy'], ['release', 'release']])
export const idPattern = '[a-z0-9][a-z0-9_\\-]{0,63}'
const savedTargetPrefix = 'target-'

export function savedTargetKey(id: string) {
  return `${savedTargetPrefix}${id}`
}

export function savedTargetId(key: string) {
  return key.startsWith(savedTargetPrefix) ? key.slice(savedTargetPrefix.length) : undefined
}

export function snapshot(data: DeploymentLines): Draft {
  return {
    expectedRevision: data.revision,
    lines: data.lines.map((line) => ({
      ...line, key: `line-${line.id}`, stages: line.stages.map(({ targetId, upstreamTargetId, ...stage }) => ({
        ...stage, key: `stage-${stage.id}`,
        targetKey: targetId ? savedTargetKey(targetId) : undefined,
        upstreamKey: upstreamTargetId ? savedTargetKey(upstreamTargetId) : undefined,
      })),
    })),
    targets: data.targets.map((target) => ({ ...target, key: savedTargetKey(target.id) })),
  }
}

export function requestFrom(draft: Draft): DeploymentLineSettings {
  const ids = new Map(draft.targets.map(({ key, id }) => [key, id]))
  // 已儲存的目標消失時保留原識別碼，讓驗證指出失效的引用。
  function targetId(key?: string) {
    if (!key) return undefined
    return ids.get(key) ?? savedTargetId(key)
  }
  return {
    expectedRevision: draft.expectedRevision,
    lines: draft.lines.map((line) => ({
      id: line.id, name: line.name.trim(), stages: line.stages.map(({ id, name, kind, targetKey, upstreamKey }) => ({
        id, name: name.trim(), kind,
        targetId: kind === 'tracking' ? undefined : targetId(targetKey),
        upstreamTargetId: kind === 'deploy' ? targetId(upstreamKey) : undefined,
      })),
    })),
    targets: draft.targets.map(({ key: _key, isNew: _isNew, name, environment, successBranch, ...target }) => ({
      ...target, name: name.trim(), environment: environment.trim(), successBranch: successBranch || undefined,
    })),
  }
}

function duplicate(values: string[]) {
  const seen = new Set<string>()
  for (const value of values) {
    if (seen.has(value)) return value
    seen.add(value)
  }
}

export function validate({ lines, targets }: DeploymentLineSettings, batches: ReleaseBatch[]) {
  const validId = /^[a-z0-9][a-z0-9_-]{0,63}$/
  for (const item of [...targets, ...lines, ...lines.flatMap(line => line.stages)]) {
    if (!validId.test(item.id)) return `請為「${item.name || '新增項目'}」填寫有效識別碼（小寫英數、底線或連字號）。`
  }
  const lineId = duplicate(lines.map(({ id }) => id))
  if (lineId) return `部署線識別碼重複：${lineId}。`
  const targetId = duplicate(targets.map(({ id }) => id))
  if (targetId) return `目標識別碼重複：${targetId}。`
  const environment = duplicate(targets.map((target) => target.environment))
  if (environment) return `GitLab 環境名稱重複：${environment}。請讓共用環境的階段綁定同一個目標。`
  if (targets.some((target) => !target.name || !target.environment)) return '請填寫每個部署目標的名稱與 GitLab 環境。'

  const edges = new Map(targets.map(({ id }) => [id, new Set<string>()]))
  for (const line of lines) {
    if (!line.name) return '請填寫每條部署線的名稱。'
    const stageId = duplicate(line.stages.map(({ id }) => id))
    if (stageId) return `${line.name} 的階段識別碼重複：${stageId}。`
    for (const stage of line.stages) {
      if (!stage.name) return `請填寫 ${line.name} 的各階段名稱。`
      const fixedKind = line.id === 'default' ? defaultKinds.get(stage.id) : undefined
      if (fixedKind && stage.kind !== fixedKind) return `${stage.id} 在預設線的用途須為「${stageKinds[fixedKind]}」。`
      if ((stage.kind === 'deploy' && !stage.targetId) || (stage.targetId && !edges.has(stage.targetId))) {
        return `請為 ${line.name} / ${stage.name} 選擇有效的部署目標。`
      }
      if (stage.targetId && stage.upstreamTargetId) {
        if (!edges.has(stage.upstreamTargetId)) return `請為 ${line.name} / ${stage.name} 選擇有效的組版來源。`
        edges.get(stage.targetId)?.add(stage.upstreamTargetId)
      }
    }
  }
  const byLine = new Map(lines.map(line => [line.id, line.stages]))
  for (const batch of batches) {
    const scope = batchScope(batch)
    if (scope.lineId === 'default') continue
    const stages = byLine.get(scope.lineId) ?? []
    const source = stages.findIndex(({ id, kind }) => id === scope.stageId && kind === 'deploy')
    const release = stages.findIndex(({ id, kind }) => id === scope.releaseStageId && kind === 'release')
    if (source < 0 || release <= source) return `release/${batch.releaseKey} 的驗收階段須排在正式發版階段之前。`
  }
  const visiting = new Set<string>()
  const visited = new Set<string>()
  function hasCycle(id: string): boolean {
    if (visiting.has(id)) return true
    if (visited.has(id)) return false
    visiting.add(id)
    if ([...(edges.get(id) ?? [])].some(hasCycle)) return true
    visiting.delete(id)
    visited.add(id)
    return false
  }
  if (targets.some(({ id }) => hasCycle(id))) return '組版來源形成循環。請調整目標之間的組版來源。'
}
