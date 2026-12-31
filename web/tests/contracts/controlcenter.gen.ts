// 由 internal/controlcenter 的 Go 測試產生，請勿手改。
// 更新：HUSKY_UPDATE_CONTRACTS=1 go test ./internal/controlcenter -run APIContract，再執行 npm run typecheck。
import type { CellTicketPage, Overview, TicketIndexPage, RelatedServices } from '../../src/controlCenterContracts'

export const overview = {
  "workspaceId": "sample",
  "snapshotId": "sample",
  "asOf": "2026-01-02T03:04:05Z",
  "expiresAt": "2026-01-02T03:04:05Z",
  "columns": [
    {
      "id": "sample",
      "label": "sample",
      "kind": "target",
      "role": "DEV",
      "environment": "sample",
      "boardId": "sample",
      "targetId": "sample"
    }
  ],
  "totals": {
    "boards": 1,
    "tickets": 1
  },
  "rows": [
    {
      "boardId": "sample",
      "name": "sample",
      "repository": {
        "provider": "sample",
        "instance": "sample",
        "projectId": "sample",
        "path": "sample"
      },
      "cells": [
        {
          "columnId": "sample",
          "coverage": "complete",
          "totalTickets": 1,
          "preview": [
            {
              "ticketKey": "sample",
              "title": "sample",
              "notes": "sample",
              "externalUrl": "sample"
            }
          ],
          "targets": [
            {
              "targetId": "sample",
              "name": "sample",
              "nameCode": "sample",
              "environment": "sample",
              "state": "confirmed",
              "current": {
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
              },
              "lastSuccessful": {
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
              },
              "latestFailure": {
                "runId": "sample",
                "operationId": "sample",
                "status": "ci_failed",
                "at": "2026-01-02T03:04:05Z",
                "reason": "sample",
                "reasonCode": "sample",
                "reasonParams": {
                  "sample": "sample"
                }
              }
            }
          ]
        }
      ]
    }
  ],
  "warnings": [
    {
      "title": "sample",
      "notes": "sample",
      "externalUrl": "sample",
      "kind": "merge_conflict",
      "boardId": "sample",
      "cardId": "sample",
      "branchRef": "sample",
      "ticketKey": "sample",
      "runId": "sample",
      "stepOrdinal": 1,
      "targetId": "sample",
      "lineId": "sample",
      "stageId": "sample"
    }
  ]
} satisfies Overview

export const cellTickets = {
  "workspaceId": "sample",
  "boardId": "sample",
  "columnId": "sample",
  "targetId": "sample",
  "snapshotId": "sample",
  "totalTickets": 1,
  "items": [
    {
      "ticketKey": "sample",
      "title": "sample",
      "notes": "sample",
      "externalUrl": "sample"
    }
  ],
  "nextCursor": "sample"
} satisfies CellTicketPage

export const ticketIndex = {
  "workspaceId": "sample",
  "snapshotId": "sample",
  "asOf": "2026-01-02T03:04:05Z",
  "expiresAt": "2026-01-02T03:04:05Z",
  "columns": [
    {
      "id": "sample",
      "label": "sample",
      "kind": "target",
      "role": "DEV",
      "environment": "sample",
      "boardId": "sample",
      "targetId": "sample"
    }
  ],
  "totalTickets": 1,
  "items": [
    {
      "ticketKey": "sample",
      "title": "sample",
      "notes": "sample",
      "externalUrl": "sample",
      "different": true,
      "services": [
        {
          "boardId": "sample",
          "name": "sample",
          "repository": {
            "provider": "sample",
            "instance": "sample",
            "projectId": "sample",
            "path": "sample"
          },
          "branches": [
            {
              "cardId": "sample",
              "branchRef": "sample",
              "state": "confirmed",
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
              ]
            }
          ]
        }
      ]
    }
  ],
  "nextCursor": "sample"
} satisfies TicketIndexPage

export const relatedServices = {
  "items": [
    {
      "title": "sample",
      "notes": "sample",
      "externalUrl": "sample",
      "ticketKey": "sample",
      "boardId": "sample",
      "boardName": "sample",
      "highestEnvironment": "sample",
      "state": "deployed"
    }
  ]
} satisfies RelatedServices
