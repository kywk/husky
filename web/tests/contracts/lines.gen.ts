// 由 internal/lines 的 Go 測試產生，請勿手改。
// 更新：HUSKY_UPDATE_CONTRACTS=1 go test ./internal/lines -run APIContract，再執行 npm run typecheck。
import type { DeploymentLines } from '../../src/deploymentLineContracts'

export const deploymentLines = {
  "boardId": "sample",
  "revision": 1,
  "configRevision": 1,
  "localListId": "sample",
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
  "releaseBatches": [
    {
      "id": "sample",
      "releaseKey": "sample",
      "position": 1,
      "lineId": "sample",
      "stageId": "sample",
      "releaseStageId": "sample",
      "priority": "hotfix"
    }
  ],
  "assignments": [
    {
      "id": "sample",
      "cardId": "sample",
      "lineId": "sample",
      "stageId": "sample",
      "releaseListId": "sample",
      "position": 1
    }
  ]
} satisfies DeploymentLines
