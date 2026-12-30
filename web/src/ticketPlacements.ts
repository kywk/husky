import type { BranchProgress, Service, ServiceProgress } from './controlCenterContracts'

export interface Placement {
  service: Service
  targetId?: string
  branches: BranchProgress[]
  parallel: boolean
}

/** 每個服務依欄位與實體目標歸位；同欄有多個目標時標為並行，須另外顯示目標。 */
export function placementsByColumn(services: ServiceProgress[]) {
  const columns = new Map<string, Placement[]>()
  for (const service of services) {
    const slots = new Map<string, Map<string | undefined, BranchProgress[]>>()
    for (const branch of service.branches) {
      for (const { columnId, targetId } of branch.positions) {
        const targets = slots.get(columnId) ?? new Map<string | undefined, BranchProgress[]>()
        const branches = targets.get(targetId) ?? []
        branches.push(branch)
        targets.set(targetId, branches)
        slots.set(columnId, targets)
      }
    }
    for (const [columnId, targets] of slots) {
      const placements = columns.get(columnId) ?? []
      for (const [targetId, branches] of targets) {
        placements.push({ service, targetId, branches, parallel: targets.size > 1 })
      }
      columns.set(columnId, placements)
    }
  }
  return columns
}
