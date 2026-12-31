// 由 internal/orchestration 的 Go 測試產生，請勿手改。
// 更新：HUSKY_UPDATE_CONTRACTS=1 go test ./internal/orchestration -run APIContract，再執行 npm run typecheck。
import type { TargetRuntime } from '../../src/deploymentLineContracts'

export const targetRuntime = {
  "targetId": "sample",
  "targetEnvironment": "sample",
  "state": "empty",
  "current": {
    "runId": "sample",
    "candidateId": "sample",
    "lineId": "sample",
    "stageId": "sample",
    "listId": "sample",
    "releaseKey": "sample",
    "archiveId": "sample",
    "environment": "DEV",
    "sha": "sample",
    "artifactId": "sample",
    "pipeline": {
      "id": "sample",
      "url": "sample"
    },
    "deploymentId": "sample",
    "deployedAt": "2026-01-02T03:04:05Z",
    "routing": {
      "controller": "sample",
      "receiptId": "sample",
      "weightBps": 1,
      "observedAt": "2026-01-02T03:04:05Z"
    }
  },
  "active": {
    "runId": "sample",
    "lineId": "sample",
    "stageId": "sample",
    "listId": "sample",
    "status": "queued",
    "candidateSha": "sample",
    "reason": "sample",
    "reasonCode": "sample",
    "reasonParams": {
      "sample": "sample"
    },
    "readyAt": "2026-01-02T03:04:05Z",
    "pipeline": {
      "id": "sample",
      "url": "sample"
    }
  },
  "latest": {
    "runId": "sample",
    "lineId": "sample",
    "stageId": "sample",
    "listId": "sample",
    "status": "queued",
    "candidateSha": "sample",
    "reason": "sample",
    "reasonCode": "sample",
    "reasonParams": {
      "sample": "sample"
    },
    "readyAt": "2026-01-02T03:04:05Z",
    "pipeline": {
      "id": "sample",
      "url": "sample"
    }
  },
  "queue": [
    {
      "runId": "sample",
      "lineId": "sample",
      "stageId": "sample",
      "listId": "sample",
      "status": "queued",
      "candidateSha": "sample",
      "reason": "sample",
      "reasonCode": "sample",
      "reasonParams": {
        "sample": "sample"
      },
      "readyAt": "2026-01-02T03:04:05Z",
      "pipeline": {
        "id": "sample",
        "url": "sample"
      }
    }
  ]
} satisfies TargetRuntime
