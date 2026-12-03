import type { DeploymentTopology, TriggerMode } from './deploymentLineContracts'

export const triggerLabels: Record<TriggerMode, string> = {
  after_merge: '組版成功後自動派送',
  manual: '手動派送已驗證候選',
  approval_only: '發版核准',
}

export function isFormalTarget(topology: DeploymentTopology, targetId: string, environment: string, production?: string) {
  return Boolean(production && environment === production) ||
    topology.lines.some((line) => line.stages.some((stage) => stage.kind === 'release' && stage.targetId === targetId))
}
