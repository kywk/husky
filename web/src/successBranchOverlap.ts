import { ApiError } from './api'
import type { DeploymentTarget } from './deploymentLineContracts'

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
    return name && name !== id ? `${name}（${id}）` : id
  }

  const targetIds = targets.filter(({ id, successBranch }) =>
    (id === targetId && successBranch?.trim() === branch) ||
    (id === otherTargetId && successBranch?.trim() === otherBranch),
  ).map(({ id }) => id)
  return {
    message: `部署目標「${label(targetId)}」的成功部署分支「${branch}」與「${label(otherTargetId)}」的分支「${otherBranch}」衝突。請改用不同路徑的分支名稱。`,
    targetIds,
  }
}
