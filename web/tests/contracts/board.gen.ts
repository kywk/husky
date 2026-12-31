// 由 internal/board 的 Go 測試產生，請勿手改。
// 更新：HUSKY_UPDATE_CONTRACTS=1 go test ./internal/board -run APIContract，再執行 npm run typecheck。
import type { CardComment, CardDetail, CardMergeRequestPage, CardPage, CardScope } from '../../src/cardDetailContracts'
import type { ArchiveSummaryPage, Board, BoardRunSummary, EnvironmentRunFailure, Run, RunHistoryPage, TicketEntry } from '../../src/contracts'
import type { Freeze, FreezeList, GovernanceEventPage, GovernancePolicy } from '../../src/governanceContracts'

export const board = {
  "id": "sample",
  "workspaceId": "sample",
  "repository": {
    "provider": "sample",
    "instance": "sample",
    "projectId": "sample",
    "path": "sample"
  },
  "revision": 1,
  "lists": [
    {
      "id": "sample",
      "kind": "local",
      "releaseKey": "sample",
      "revision": 1,
      "cards": [
        {
          "ticketTitle": "sample",
          "notes": "sample",
          "externalUrl": "sample",
          "id": "sample",
          "branchRef": "sample",
          "ticketKey": "sample",
          "sha": "sample",
          "branchPresent": true,
          "updatedAt": "2026-01-02T03:04:05Z"
        }
      ],
      "releaseScope": {
        "lineId": "sample",
        "stageId": "sample",
        "releaseStageId": "sample"
      },
      "priority": "hotfix"
    }
  ],
  "environments": {
    "DEV": {
      "state": "empty",
      "current": {
        "runId": "sample",
        "listId": "sample",
        "releaseKey": "sample",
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
      "lastSuccessful": {
        "runId": "sample",
        "listId": "sample",
        "releaseKey": "sample",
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
        "listId": "sample",
        "releaseKey": "sample",
        "candidateSha": "sample",
        "startedAt": "2026-01-02T03:04:05Z",
        "pipeline": {
          "id": "sample",
          "url": "sample"
        }
      },
      "queue": [
        {
          "listId": "sample",
          "releaseKey": "sample",
          "listRevision": 1,
          "readyAt": "2026-01-02T03:04:05Z"
        }
      ],
      "waitingReason": "sample",
      "waitingReasonCode": "sample",
      "waitingReasonParams": {
        "sample": "sample"
      }
    }
  }
} satisfies Board

export const run = {
  "id": "sample",
  "boardId": "sample",
  "listId": "sample",
  "releaseKey": "sample",
  "environment": "DEV",
  "createdAt": "2026-01-02T03:04:05Z",
  "snapshot": {
    "listRevision": 1,
    "baseSha": "sample",
    "upstream": {
      "runId": "sample",
      "deploymentId": "sample",
      "sha": "sample"
    },
    "cards": [
      {
        "cardId": "sample",
        "branchRef": "sample",
        "ticketKey": "sample",
        "sha": "sample",
        "branchPresent": true
      }
    ]
  },
  "previewRef": "sample",
  "successRef": "sample",
  "candidateSha": "sample",
  "status": "queued",
  "steps": [
    {
      "kind": "card",
      "cardId": "sample",
      "inputSha": "sample",
      "status": "pending",
      "resultSha": "sample",
      "conflictFiles": [
        "sample"
      ]
    }
  ],
  "deployments": [
    {
      "operationId": "sample",
      "status": "pending",
      "pipeline": {
        "id": "sample",
        "url": "sample"
      },
      "deploymentId": "sample",
      "startedAt": "2026-01-02T03:04:05Z",
      "finishedAt": "2026-01-02T03:04:05Z",
      "evidence": {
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
      "reason": "sample",
      "reasonCode": "sample",
      "reasonParams": {
        "sample": "sample"
      }
    }
  ],
  "reason": "sample",
  "reasonCode": "sample",
  "reasonParams": {
    "sample": "sample"
  },
  "lineId": "sample",
  "stageId": "sample",
  "targetId": "sample",
  "targetEnvironment": "sample",
  "configurationRevision": 1,
  "candidateId": "sample",
  "artifactId": "sample",
  "targetConfig": {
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
} satisfies Run

export const runSummary = {
  "boardId": "sample",
  "lists": [
    {
      "id": "sample",
      "listId": "sample",
      "status": "queued",
      "steps": [
        {
          "cardId": "sample",
          "inputSha": "sample",
          "status": "pending"
        }
      ]
    }
  ]
} satisfies BoardRunSummary

export const runHistory = {
  "boardId": "sample",
  "items": [
    {
      "id": "sample",
      "listId": "sample",
      "releaseKey": "sample",
      "environment": "DEV",
      "lineId": "sample",
      "stageId": "sample",
      "targetId": "sample",
      "targetEnvironment": "sample",
      "createdAt": "2026-01-02T03:04:05Z",
      "candidateSha": "sample",
      "status": "queued",
      "deploymentStatus": "pending",
      "pipeline": {
        "id": "sample",
        "url": "sample"
      }
    }
  ],
  "nextCursor": "sample"
} satisfies RunHistoryPage

export const runFailure = {
  "boardId": "sample",
  "environment": "DEV",
  "failure": {
    "runId": "sample",
    "status": "ci_failed",
    "at": "2026-01-02T03:04:05Z",
    "reason": "sample",
    "reasonCode": "sample",
    "reasonParams": {
      "sample": "sample"
    },
    "pipeline": {
      "id": "sample",
      "url": "sample"
    }
  }
} satisfies EnvironmentRunFailure

export const ticket = [
  {
    "title": "sample",
    "notes": "sample",
    "externalUrl": "sample",
    "boardId": "sample",
    "repository": {
      "provider": "sample",
      "instance": "sample",
      "projectId": "sample",
      "path": "sample"
    },
    "branchRef": "sample",
    "cardId": "sample",
    "listKind": "local",
    "releaseKey": "sample",
    "assignments": [
      {
        "id": "sample",
        "lineId": "sample",
        "lineName": "sample",
        "stageId": "sample",
        "stageName": "sample",
        "targetId": "sample",
        "targetName": "sample",
        "releaseListId": "sample",
        "releaseKey": "sample",
        "targetState": "empty",
        "pending": true,
        "latestRun": {
          "runId": "sample",
          "runStatus": "queued",
          "candidateSha": "sample",
          "stepStatus": "pending",
          "failedStep": {
            "kind": "card",
            "cardId": "sample",
            "inputSha": "sample",
            "status": "pending",
            "resultSha": "sample",
            "conflictFiles": [
              "sample"
            ]
          },
          "deploymentStatus": "pending",
          "pipeline": {
            "id": "sample",
            "url": "sample"
          },
          "reason": "sample",
          "reasonCode": "sample",
          "reasonParams": {
            "sample": "sample"
          }
        },
        "current": {
          "runId": "sample",
          "cardSha": "sample",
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
        "lastConfirmed": {
          "runId": "sample",
          "cardSha": "sample",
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
        }
      }
    ],
    "archives": [
      {
        "id": "sample",
        "releaseKey": "sample"
      }
    ],
    "runId": "sample",
    "runStatus": "queued",
    "candidateSha": "sample",
    "stepStatus": "pending",
    "failedStep": {
      "kind": "card",
      "cardId": "sample",
      "inputSha": "sample",
      "status": "pending",
      "resultSha": "sample",
      "conflictFiles": [
        "sample"
      ]
    },
    "deploymentStatus": "pending",
    "pipeline": {
      "id": "sample",
      "url": "sample"
    },
    "reason": "sample",
    "reasonCode": "sample",
    "reasonParams": {
      "sample": "sample"
    }
  }
] satisfies TicketEntry[]

export const archives = {
  "items": [
    {
      "id": "sample",
      "releaseKey": "sample",
      "runId": "sample",
      "publishedAt": "2026-01-02T03:04:05Z"
    }
  ],
  "nextCursor": "sample"
} satisfies ArchiveSummaryPage

export const cardDetail = {
  "title": "sample",
  "notes": "sample",
  "externalUrl": "sample",
  "boardId": "sample",
  "cardId": "sample",
  "repository": {
    "provider": "sample",
    "instance": "sample",
    "projectId": "sample",
    "path": "sample"
  },
  "branchRef": "sample",
  "ticketKey": "sample",
  "archived": true,
  "assignments": [
    {
      "id": "sample",
      "lineId": "sample",
      "lineName": "sample",
      "stageId": "sample",
      "stageName": "sample",
      "targetId": "sample",
      "targetName": "sample",
      "releaseListId": "sample",
      "releaseKey": "sample",
      "targetState": "empty",
      "pending": true,
      "latestRun": {
        "runId": "sample",
        "runStatus": "queued",
        "candidateSha": "sample",
        "stepStatus": "pending",
        "failedStep": {
          "kind": "card",
          "cardId": "sample",
          "inputSha": "sample",
          "status": "pending",
          "resultSha": "sample",
          "conflictFiles": [
            "sample"
          ]
        },
        "deploymentStatus": "pending",
        "pipeline": {
          "id": "sample",
          "url": "sample"
        },
        "reason": "sample",
        "reasonCode": "sample",
        "reasonParams": {
          "sample": "sample"
        }
      },
      "current": {
        "runId": "sample",
        "cardSha": "sample",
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
      "lastConfirmed": {
        "runId": "sample",
        "cardSha": "sample",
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
      "cardId": "sample",
      "position": 1
    }
  ],
  "positions": [
    {
      "columnId": "sample",
      "targetId": "sample",
      "lineId": "sample",
      "stageId": "sample",
      "version": {
        "runId": "sample",
        "candidateId": "sample",
        "operationId": "sample",
        "sha": "sample",
        "artifactId": "sample",
        "pipeline": {
          "id": "sample",
          "url": "sample"
        },
        "deploymentId": "sample",
        "deployedAt": "2026-01-02T03:04:05Z"
      }
    }
  ],
  "conflicts": {
    "items": [
      {
        "runId": "sample",
        "stepOrdinal": 1,
        "inputSha": "sample",
        "conflictFiles": [
          "sample"
        ],
        "lineId": "sample",
        "stageId": "sample"
      }
    ],
    "nextCursor": "sample"
  }
} satisfies CardDetail

export const cardComments = {
  "boardId": "sample",
  "cardId": "sample",
  "items": [
    {
      "id": "sample",
      "boardId": "sample",
      "cardId": "sample",
      "author": {
        "id": "sample",
        "displayName": "sample",
        "email": "sample"
      },
      "body": "sample",
      "updatedAt": "2026-01-02T03:04:05Z",
      "createdAt": "2026-01-02T03:04:05Z"
    }
  ],
  "nextCursor": "sample"
} satisfies CardScope & CardPage<CardComment>

export const cardMergeRequests = {
  "boardId": "sample",
  "cardId": "sample",
  "provider": "sample",
  "state": "ready",
  "fetchedAt": "2026-01-02T03:04:05Z",
  "items": [
    {
      "provider": "sample",
      "id": "sample",
      "iid": "sample",
      "title": "sample",
      "state": "sample",
      "url": "sample",
      "source": {
        "repository": {
          "provider": "sample",
          "instance": "sample",
          "projectId": "sample",
          "path": "sample"
        },
        "branchRef": "sample"
      },
      "target": {
        "repository": {
          "provider": "sample",
          "instance": "sample",
          "projectId": "sample",
          "path": "sample"
        },
        "branchRef": "sample"
      },
      "updatedAt": "2026-01-02T03:04:05Z"
    }
  ],
  "nextCursor": "sample"
} satisfies CardMergeRequestPage

export const governanceEvents = {
  "items": [
    {
      "id": "sample",
      "at": "2026-01-02T03:04:05Z",
      "actorId": "sample",
      "actorName": "sample",
      "action": "sample",
      "subjectId": "sample",
      "detail": {
        "sample": null
      },
      "workspaceWide": true
    }
  ],
  "nextCursor": "sample"
} satisfies GovernanceEventPage

export const governancePolicy = {
  "boardId": "sample",
  "revision": 1,
  "requireSecondApprover": true,
  "secondApproverForced": true,
  "activeFreeze": {
    "id": "sample",
    "boardId": "sample",
    "startsAt": "2026-01-02T03:04:05Z",
    "endsAt": "2026-01-02T03:04:05Z",
    "reason": "sample",
    "createdBy": "sample",
    "createdAt": "2026-01-02T03:04:05Z",
    "cancelledAt": "2026-01-02T03:04:05Z",
    "cancelledBy": "sample",
    "cancelReason": "sample"
  },
  "rollbackHold": {
    "id": "sample",
    "rollbackId": "sample",
    "archiveId": "sample",
    "releaseKey": "sample",
    "targetEnvironment": "sample",
    "sha": "sample",
    "artifactId": "sample",
    "rollbackStatus": "succeeded",
    "requestReason": "sample",
    "createdAt": "2026-01-02T03:04:05Z"
  },
  "rollbackHolds": [
    {
      "id": "sample",
      "rollbackId": "sample",
      "archiveId": "sample",
      "releaseKey": "sample",
      "targetEnvironment": "sample",
      "sha": "sample",
      "artifactId": "sample",
      "rollbackStatus": "succeeded",
      "requestReason": "sample",
      "createdAt": "2026-01-02T03:04:05Z"
    }
  ]
} satisfies GovernancePolicy

export const freeze = {
  "id": "sample",
  "boardId": "sample",
  "startsAt": "2026-01-02T03:04:05Z",
  "endsAt": "2026-01-02T03:04:05Z",
  "reason": "sample",
  "createdBy": "sample",
  "createdAt": "2026-01-02T03:04:05Z",
  "cancelledAt": "2026-01-02T03:04:05Z",
  "cancelledBy": "sample",
  "cancelReason": "sample"
} satisfies Freeze

export const freezes = {
  "items": [
    {
      "id": "sample",
      "boardId": "sample",
      "startsAt": "2026-01-02T03:04:05Z",
      "endsAt": "2026-01-02T03:04:05Z",
      "reason": "sample",
      "createdBy": "sample",
      "createdAt": "2026-01-02T03:04:05Z",
      "cancelledAt": "2026-01-02T03:04:05Z",
      "cancelledBy": "sample",
      "cancelReason": "sample"
    }
  ]
} satisfies FreezeList
