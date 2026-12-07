export type WebhookEvent = 'merge_failed' | 'deploy_failed' | 'deploy_succeeded'

export type WebhookFormat = 'husky' | 'slack' | 'teams'

export interface WebhookEndpointInput {
  name: string
  format: WebhookFormat
  /** 僅 husky 格式。 */
  url?: string
  /** 僅聊天格式。留空沿用目前參照，回應不含網址。 */
  urlRef?: string
  events: WebhookEvent[]
  enabled: boolean
  signingKeyRef?: string
}

export interface WebhookEndpoint extends Omit<WebhookEndpointInput, 'signingKeyRef' | 'urlRef'> {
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
