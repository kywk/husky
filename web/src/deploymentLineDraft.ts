import type {
  DeploymentLineSettings, DeploymentLines, DeploymentStage, DeploymentTarget, ReleaseBatch, StageKind,
} from './deploymentLineContracts'
import { batchScope } from './lineBoard'
import { labels, t } from './i18n'

export interface DraftRow { key: string; isNew?: true }
export type StageDraft = Omit<DeploymentStage, 'targetId' | 'upstreamTargetId'> & DraftRow & {
  targetKey?: string
  upstreamKey?: string
}
export type TargetDraft = DeploymentTarget & DraftRow
export type LineDraft = { id: string; name: string; stages: StageDraft[] } & DraftRow
export interface Draft { expectedRevision: number; lines: LineDraft[]; targets: TargetDraft[] }

export const stageKinds = (): Record<StageKind, string> => labels('lines.stageKinds')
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
    if (!validId.test(item.id)) return t('lines.enterValidIdForLowercase', { name: item.name || t('lines.newItem') })
  }
  const lineId = duplicate(lines.map(({ id }) => id))
  if (lineId) return t('lines.duplicateReleaseLineId', { lineId })
  const targetId = duplicate(targets.map(({ id }) => id))
  if (targetId) return t('lines.duplicateTargetId', { targetId })
  const environment = duplicate(targets.map((target) => target.environment))
  if (environment) return t('lines.duplicateGitlabEnvironmentLinkStages', { environment })
  if (targets.some((target) => !target.name || !target.environment)) return t('lines.enterNameAndGitlabEnvironment')

  const edges = new Map(targets.map(({ id }) => [id, new Set<string>()]))
  for (const line of lines) {
    if (!line.name) return t('lines.enterNameForEveryRelease')
    const stageId = duplicate(line.stages.map(({ id }) => id))
    if (stageId) return t('lines.duplicateStageIdIn', { name: line.name, stageId })
    for (const stage of line.stages) {
      if (!stage.name) return t('lines.enterNameForEveryStage', { name: line.name })
      const fixedKind = line.id === 'default' ? defaultKinds.get(stage.id) : undefined
      if (fixedKind && stage.kind !== fixedKind) return t('lines.onDefaultLineMustHave', { id: stage.id, value: stageKinds()[fixedKind] })
      if ((stage.kind === 'deploy' && !stage.targetId) || (stage.targetId && !edges.has(stage.targetId))) {
        return t('lines.selectValidDeploymentTargetFor', { name: line.name, name2: stage.name })
      }
      if (stage.targetId && stage.upstreamTargetId) {
        if (!edges.has(stage.upstreamTargetId)) return t('lines.selectValidBuildSourceFor', { name: line.name, name2: stage.name })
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
    if (source < 0 || release <= source) return t('lines.acceptanceStageOfReleaseMust', { releaseKey: batch.releaseKey })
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
  if (targets.some(({ id }) => hasCycle(id))) return t('lines.buildSourcesFormLoopChange')
}
