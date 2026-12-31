import type { DeploymentTopology, TriggerMode } from './deploymentLineContracts'
import { labels } from './i18n'

export const triggerLabels = (): Record<TriggerMode, string> => labels('environments.triggerLabels')

export function isFormalTarget(topology: DeploymentTopology, targetId: string, environment: string, production?: string) {
  return Boolean(production && environment === production) ||
    topology.lines.some((line) => line.stages.some((stage) => stage.kind === 'release' && stage.targetId === targetId))
}
