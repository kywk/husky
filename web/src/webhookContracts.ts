export type WebhookEvent = 'merge_failed' | 'deploy_failed' | 'deploy_succeeded'

export interface WebhookEndpointInput {
  name: string
  url: string
  events: WebhookEvent[]
  enabled: boolean
  signingKeyRef?: string
}

export interface WebhookEndpoint extends Omit<WebhookEndpointInput, 'signingKeyRef'> {
  id: string
  revision: number
  signingConfigured: boolean
  deletedAt?: string
}

export interface TargetWebhookEndpoints {
  boardId: string
  targetId: string
  items: WebhookEndpoint[]
}

export interface WebhookDelivery {
  id: string
  eventId: string
  type: WebhookEvent
  endpointRevision: number
  state: 'pending' | 'sending' | 'retrying' | 'delivered' | 'failed' | 'cancelled'
  attemptCount: number
  createdAt: string
  lastAttemptAt?: string
  nextAttemptAt?: string
  lastHttpStatus?: number
  lastErrorCode?: string
}

export interface WebhookDeliveryPage {
  items: WebhookDelivery[]
  nextCursor?: string
}
