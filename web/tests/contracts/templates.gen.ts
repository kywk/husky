// 由 internal/templates 的 Go 測試產生，請勿手改。
// 更新：HUSKY_UPDATE_CONTRACTS=1 go test ./internal/templates -run APIContract，再執行 npm run typecheck。
import type { BoardTemplateState, DeploymentTemplateCatalog, DeploymentTemplateVersion } from '../../src/deploymentTemplateContracts'

export const templateCatalog = {
  "defaultTemplateId": "sample",
  "templates": [
    {
      "templateId": "sample",
      "workspaceId": "sample",
      "version": 1,
      "name": "sample",
      "baseBranch": "sample",
      "ticketBranchPattern": "sample",
      "ticketBranchPatterns": [
        "sample"
      ],
      "lines": [
        {
          "id": "sample",
          "name": "sample",
          "stages": [
            {
              "id": "sample",
              "name": "sample",
              "kind": "deploy",
              "targetId": "sample",
              "upstreamTargetId": "sample"
            }
          ]
        }
      ],
      "targets": [
        {
          "id": "sample",
          "name": "sample",
          "environment": "sample",
          "successBranch": "sample",
          "ci": {
            "triggerMode": "manual",
            "deploymentJob": "sample",
            "artifactPaths": [
              "sample"
            ]
          }
        }
      ],
      "createdBy": "sample",
      "createdAt": "2026-01-02T03:04:05Z"
    }
  ]
} satisfies DeploymentTemplateCatalog

export const templateVersions = [
  {
    "templateId": "sample",
    "workspaceId": "sample",
    "version": 1,
    "name": "sample",
    "baseBranch": "sample",
    "ticketBranchPattern": "sample",
    "ticketBranchPatterns": [
      "sample"
    ],
    "lines": [
      {
        "id": "sample",
        "name": "sample",
        "stages": [
          {
            "id": "sample",
            "name": "sample",
            "kind": "deploy",
            "targetId": "sample",
            "upstreamTargetId": "sample"
          }
        ]
      }
    ],
    "targets": [
      {
        "id": "sample",
        "name": "sample",
        "environment": "sample",
        "successBranch": "sample",
        "ci": {
          "triggerMode": "manual",
          "deploymentJob": "sample",
          "artifactPaths": [
            "sample"
          ]
        }
      }
    ],
    "createdBy": "sample",
    "createdAt": "2026-01-02T03:04:05Z"
  }
] satisfies DeploymentTemplateVersion[]

export const boardTemplate = {
  "boardId": "sample",
  "revision": 1,
  "configRevision": 1,
  "source": {
    "templateId": "sample",
    "version": 1,
    "name": "sample",
    "configRevision": 1,
    "appliedBy": "sample",
    "appliedAt": "2026-01-02T03:04:05Z"
  }
} satisfies BoardTemplateState
