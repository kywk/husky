// 由 internal/release 的 Go 測試產生，請勿手改。
// 更新：HUSKY_UPDATE_CONTRACTS=1 go test ./internal/release -run APIContract，再執行 npm run typecheck。
import type { Approval, Archive, ConfiguredReleaseCandidates, LegacyReleaseCandidates, PublishJob, Rollback, RollbackPage, RollbackVersions } from '../../src/contracts'

export const candidates = {
  "boardId": "sample",
  "releaseListId": "sample",
  "batch": {
    "lineId": "sample",
    "stageId": "sample",
    "releaseStageId": "sample",
    "configRevision": 1,
    "targetId": "sample",
    "verificationEnvironment": "sample",
    "productionTargetId": "sample",
    "productionEnvironment": "sample"
  },
  "current": {
    "runId": "sample",
    "artifactId": "sample",
    "sha": "sample"
  },
  "candidates": [
    {
      "runId": "sample",
      "artifactId": "sample",
      "sha": "sample"
    }
  ]
} satisfies ConfiguredReleaseCandidates

export const legacyCandidates = {
  "boardId": "sample",
  "releaseListId": "sample",
  "listRevision": 1,
  "candidates": [
    {
      "runId": "sample",
      "artifactId": "sample",
      "sha": "sample"
    }
  ]
} satisfies LegacyReleaseCandidates

export const approval = {
  "id": "sample",
  "boardId": "sample",
  "releaseListId": "sample",
  "releaseKey": "sample",
  "runId": "sample",
  "sha": "sample",
  "artifactId": "sample",
  "actorId": "sample",
  "approvedAt": "2026-01-02T03:04:05Z",
  "batch": {
    "lineId": "sample",
    "stageId": "sample",
    "releaseStageId": "sample",
    "configRevision": 1,
    "targetId": "sample",
    "verificationEnvironment": "sample",
    "productionTargetId": "sample",
    "productionEnvironment": "sample"
  },
  "targetConfigs": {
    "verification": {
      "targetId": "sample",
      "environment": "sample",
      "successRef": "sample",
      "configurationRevision": 1,
      "ci": {
        "triggerMode": "manual",
        "deploymentJob": "sample",
        "artifactPaths": [
          "sample"
        ]
      }
    },
    "production": {
      "targetId": "sample",
      "environment": "sample",
      "successRef": "sample",
      "configurationRevision": 1,
      "ci": {
        "triggerMode": "manual",
        "deploymentJob": "sample",
        "artifactPaths": [
          "sample"
        ]
      }
    }
  }
} satisfies Approval

export const publishJob = {
  "id": "sample",
  "releaseListId": "sample",
  "boardId": "sample",
  "runId": "sample",
  "artifactId": "sample",
  "approvalId": "sample",
  "status": "queued",
  "code": "sample",
  "reason": "sample",
  "reasonCode": "sample",
  "reasonParams": {
    "sample": "sample"
  },
  "mainSha": "sample",
  "archiveId": "sample",
  "pipeline": {
    "id": "sample",
    "url": "sample"
  },
  "requestedBy": "sample",
  "requestedAt": "2026-01-02T03:04:05Z",
  "policy": {
    "secondApproverRequired": true,
    "rollbackAcknowledgement": {
      "holdId": "sample",
      "note": "sample"
    },
    "freezeOverride": {
      "freezeId": "sample",
      "reason": "sample"
    }
  },
  "abandonable": true
} satisfies PublishJob

export const archive = {
  "id": "sample",
  "listId": "sample",
  "releaseKey": "sample",
  "runId": "sample",
  "cards": [
    {
      "cardId": "sample",
      "branchRef": "sample",
      "ticketKey": "sample",
      "sha": "sample",
      "branchPresent": true
    }
  ],
  "baseSha": "sample",
  "candidateSha": "sample",
  "mainSha": "sample",
  "artifactId": "sample",
  "approval": {
    "id": "sample",
    "boardId": "sample",
    "releaseListId": "sample",
    "releaseKey": "sample",
    "runId": "sample",
    "sha": "sample",
    "artifactId": "sample",
    "actorId": "sample",
    "approvedAt": "2026-01-02T03:04:05Z",
    "batch": {
      "lineId": "sample",
      "stageId": "sample",
      "releaseStageId": "sample",
      "configRevision": 1,
      "targetId": "sample",
      "verificationEnvironment": "sample",
      "productionTargetId": "sample",
      "productionEnvironment": "sample"
    },
    "targetConfigs": {
      "verification": {
        "targetId": "sample",
        "environment": "sample",
        "successRef": "sample",
        "configurationRevision": 1,
        "ci": {
          "triggerMode": "manual",
          "deploymentJob": "sample",
          "artifactPaths": [
            "sample"
          ]
        }
      },
      "production": {
        "targetId": "sample",
        "environment": "sample",
        "successRef": "sample",
        "configurationRevision": 1,
        "ci": {
          "triggerMode": "manual",
          "deploymentJob": "sample",
          "artifactPaths": [
            "sample"
          ]
        }
      }
    }
  },
  "publishedBy": "sample",
  "publishedAt": "2026-01-02T03:04:05Z",
  "pipeline": {
    "id": "sample",
    "url": "sample"
  },
  "deploymentId": "sample",
  "uatDeployment": {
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
  "productionDeployment": {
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
  "policy": {
    "secondApproverRequired": true,
    "rollbackAcknowledgement": {
      "holdId": "sample",
      "note": "sample"
    },
    "freezeOverride": {
      "freezeId": "sample",
      "reason": "sample"
    }
  }
} satisfies Archive

export const rollback = {
  "id": "sample",
  "boardId": "sample",
  "archiveId": "sample",
  "releaseKey": "sample",
  "targetEnvironment": "sample",
  "sha": "sample",
  "artifactId": "sample",
  "status": "queued",
  "code": "sample",
  "reason": "sample",
  "reasonCode": "sample",
  "reasonParams": {
    "sample": "sample"
  },
  "pipeline": {
    "id": "sample",
    "url": "sample"
  },
  "requestedBy": "sample",
  "requestedAt": "2026-01-02T03:04:05Z",
  "requestReason": "sample",
  "abandonedAt": "2026-01-02T03:04:05Z",
  "abandonedBy": "sample",
  "abandonedReason": "sample",
  "retryable": true
} satisfies Rollback

export const rollbackPage = {
  "items": [
    {
      "id": "sample",
      "boardId": "sample",
      "archiveId": "sample",
      "releaseKey": "sample",
      "targetEnvironment": "sample",
      "sha": "sample",
      "artifactId": "sample",
      "status": "queued",
      "code": "sample",
      "reason": "sample",
      "reasonCode": "sample",
      "reasonParams": {
        "sample": "sample"
      },
      "pipeline": {
        "id": "sample",
        "url": "sample"
      },
      "requestedBy": "sample",
      "requestedAt": "2026-01-02T03:04:05Z",
      "requestReason": "sample",
      "abandonedAt": "2026-01-02T03:04:05Z",
      "abandonedBy": "sample",
      "abandonedReason": "sample",
      "retryable": true
    }
  ],
  "nextCursor": "sample"
} satisfies RollbackPage

export const rollbackVersions = {
  "enabled": true,
  "current": {
    "targetEnvironment": "sample",
    "releaseKey": "sample",
    "sha": "sample",
    "artifactId": "sample",
    "deployedAt": "2026-01-02T03:04:05Z"
  },
  "targets": [
    {
      "targetEnvironment": "sample",
      "current": {
        "targetEnvironment": "sample",
        "releaseKey": "sample",
        "sha": "sample",
        "artifactId": "sample",
        "deployedAt": "2026-01-02T03:04:05Z"
      }
    }
  ],
  "items": [
    {
      "archiveId": "sample",
      "releaseKey": "sample",
      "sha": "sample",
      "artifactId": "sample",
      "publishedAt": "2026-01-02T03:04:05Z",
      "publishedBy": "sample",
      "targetEnvironment": "sample"
    }
  ],
  "nextCursor": "sample"
} satisfies RollbackVersions
