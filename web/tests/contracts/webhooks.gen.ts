// 由 internal/webhooks 的 Go 測試產生，請勿手改。
// 更新：HUSKY_UPDATE_CONTRACTS=1 go test ./internal/webhooks -run APIContract，再執行 npm run typecheck。
import type { TargetWebhookEndpoints, WebhookDelivery, WebhookDeliveryPage, WebhookEndpoint } from '../../src/webhookContracts'

export const endpoints = {
  "boardId": "sample",
  "targetId": "sample",
  "items": [
    {
      "id": "sample",
      "name": "sample",
      "format": "husky",
      "url": "sample",
      "events": [
        "deploy_failed"
      ],
      "enabled": true,
      "revision": 1,
      "signingConfigured": true,
      "deletedAt": "2026-01-02T03:04:05Z"
    }
  ]
} satisfies TargetWebhookEndpoints

export const webhookEndpoint = {
  "id": "sample",
  "name": "sample",
  "format": "husky",
  "url": "sample",
  "events": [
    "deploy_failed"
  ],
  "enabled": true,
  "revision": 1,
  "signingConfigured": true,
  "deletedAt": "2026-01-02T03:04:05Z"
} satisfies WebhookEndpoint

export const webhookDelivery = {
  "id": "sample",
  "eventId": "sample",
  "type": "deploy_failed",
  "endpointRevision": 1,
  "state": "pending",
  "attemptCount": 1,
  "createdAt": "2026-01-02T03:04:05Z",
  "lastAttemptAt": "2026-01-02T03:04:05Z",
  "nextAttemptAt": "2026-01-02T03:04:05Z",
  "lastHttpStatus": 1,
  "lastErrorCode": "sample"
} satisfies WebhookDelivery

export const deliveries = {
  "items": [
    {
      "id": "sample",
      "eventId": "sample",
      "type": "deploy_failed",
      "endpointRevision": 1,
      "state": "pending",
      "attemptCount": 1,
      "createdAt": "2026-01-02T03:04:05Z",
      "lastAttemptAt": "2026-01-02T03:04:05Z",
      "nextAttemptAt": "2026-01-02T03:04:05Z",
      "lastHttpStatus": 1,
      "lastErrorCode": "sample"
    }
  ],
  "nextCursor": "sample"
} satisfies WebhookDeliveryPage
