import type { DeploymentTopology, TriggerMode } from './deploymentLineContracts'
import { environments as t } from './i18n/environments'

export const triggerLabels = (): Record<TriggerMode, string> => t.triggerLabels

export function isFormalTarget(topology: DeploymentTopology, targetId: string, environment: string, production?: string) {
  return Boolean(production && environment === production) ||
    topology.lines.some((line) => line.stages.some((stage) => stage.kind === 'release' && stage.targetId === targetId))
}
