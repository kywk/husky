import type { DeploymentTopology } from './deploymentLineContracts'

export interface DeploymentTemplateDraft extends DeploymentTopology {
  name: string
  baseBranch: string
  ticketBranchPattern: string
  ticketBranchPatterns?: string[]
}

export interface DeploymentTemplateVersion extends DeploymentTemplateDraft {
  templateId: string
  workspaceId: string
  version: number
  createdBy: string
  createdAt: string
}

export interface DeploymentTemplateCatalog {
  defaultTemplateId: string | null
  templates: DeploymentTemplateVersion[]
}

export interface BoardTemplateState {
  boardId: string
  revision: number
  configRevision: number
  source?: {
    templateId: string
    version: number
    name: string
    configRevision: number
    appliedBy: string
    appliedAt: string
  }
}

export interface ApplyDeploymentTemplate {
  templateId: string
  version: number
  expectedRevision: number
}
