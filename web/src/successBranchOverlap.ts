import { ApiError } from './api'
import type { DeploymentTarget } from './deploymentLineContracts'
import { t } from './i18n'

export interface SuccessBranchOverlap {
  message: string
  targetIds: string[]
}

export function describeSuccessBranchOverlap(error: unknown, targets: DeploymentTarget[]): SuccessBranchOverlap | undefined {
  if (!(error instanceof ApiError) || error.code !== 'success_branch_overlap' ||
      !error.details || typeof error.details !== 'object') return
  const { targetId, branch, otherTargetId, otherBranch } = error.details as Record<string, unknown>
  if (typeof targetId !== 'string' || typeof branch !== 'string' ||
      typeof otherTargetId !== 'string' || typeof otherBranch !== 'string') return

  function label(id: string) {
    const name = targets.find(target => target.id === id)?.name.trim()
    return name && name !== id ? t('lines.targetWithId', { name, id }) : id
  }

  const targetIds = targets.filter(({ id, successBranch }) =>
    (id === targetId && successBranch?.trim() === branch) ||
    (id === otherTargetId && successBranch?.trim() === otherBranch),
  ).map(({ id }) => id)
  return {
    message: t('lines.successfulDeploymentBranchOfTarget', { label: label(targetId), branch, label2: label(otherTargetId), otherBranch }),
    targetIds,
  }
}
