import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, RotateCw } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { ApiError, targetWebhookApi } from './api'
import { queries } from './queries'
import { Badge, LoadError, Loading, Notice, Time } from './ui'
import type { Tone } from './ui'
import type { WebhookDelivery, WebhookEndpoint, WebhookEndpointInput, WebhookEvent, WebhookFormat } from './webhookContracts'

import './target-webhooks.css'
import { labels, live, localError, t } from './i18n'

const events = (): Record<WebhookEvent, string> => labels('webhooks.events')

const formats = (): Record<WebhookFormat, string> => labels('webhooks.formats')

const states = (): Record<WebhookDelivery['state'], readonly [text: string, tone: Tone]> => ({
  pending: [t('webhooks.waitingToDeliver'), 'info'],
  sending: [t('webhooks.delivering'), 'info'],
  retrying: [t('webhooks.waitingToRetry'), 'warning'],
  delivered: [t('webhooks.delivered'), 'success'],
  failed: [t('webhooks.deliveryFailed'), 'danger'],
  cancelled: [t('webhooks.canceled'), 'neutral'],
})

const errors = (): Record<string, string> => labels('webhooks.errors')

type WebhookApi = ReturnType<typeof targetWebhookApi>
const stale = (error: Error | null) => error instanceof ApiError && error.code === 'revision_conflict'

export function TargetWebhooks({ workspaceId, boardId, targetId }: {
  workspaceId: string
  boardId: string
  targetId: string
}) {
  const api = targetWebhookApi(boardId, targetId)
  const key = [...queries.board(workspaceId, boardId).queryKey, 'targets', targetId, 'webhooks']
  const client = useQueryClient()
  const list = useQuery({
    queryKey: key,
    queryFn: async ({ signal }) => {
      const payload = await api.list(signal)
      if (payload.boardId !== boardId || payload.targetId !== targetId) {
        throw localError(() => t('webhooks.webhookSettingsDontMatchThis'))
      }
      return payload
    },
  })
  const heading = useId()
  const addButton = useRef<HTMLButtonElement>(null)
  const opener = useRef<HTMLButtonElement | null>(null)
  const [editor, setEditor] = useState<{ endpoint?: WebhookEndpoint }>()
  const [removing, setRemoving] = useState<WebhookEndpoint>()
  const [history, setHistory] = useState<string>()
  const [feedback, setFeedback] = useState<ReactNode>()
  useEffect(() => {
    if (!editor) {
      opener.current?.focus()
      opener.current = null
    }
  }, [editor])
  const items = list.data?.items ?? []
  const active = items.filter((item) => !item.deletedAt)
  const removed = items.filter((item) => item.deletedAt)
  const recorded = items.find((item) => item.id === history)
  const refresh = () => client.invalidateQueries({ queryKey: key })
  const remove = useMutation({
    mutationFn: (endpoint: WebhookEndpoint) => api.remove(endpoint.id, endpoint.revision),
    onSuccess: async (_, endpoint) => {
      setRemoving(undefined)
      setHistory(endpoint.id)
      setFeedback(live(() => t('webhooks.removed', { name: endpoint.name })))
      await refresh()
      addButton.current?.focus()
    },
    onError: () => { void refresh() },
  })

  function closeEditor(message?: ReactNode) {
    setEditor(undefined)
    setFeedback(message)
  }

  return <section className="webhooks-panel" aria-labelledby={heading}>
    <div className="webhook-heading">
      <div>
        <h2 id={heading}>{t('webhooks.notificationEndpoints')}</h2>
        <p className="muted">{t('webhooks.huskyNotifiesEndpointWhenAny')}</p>
      </div>
      <button ref={addButton} type="button" className="button" disabled={!list.isSuccess || remove.isPending || Boolean(editor)}
        onClick={(event) => {
          opener.current = event.currentTarget
          setRemoving(undefined)
          setEditor({})
          setFeedback(undefined)
        }}><Plus size={16} aria-hidden="true" />{t('webhooks.addWebhook')}</button>
    </div>
    <p role="status" className="webhook-feedback">{feedback}</p>
    {list.isPending ? <Loading label={t('webhooks.loadingNotificationEndpoints')} /> : null}
    {list.isError ? <LoadError error={list.error} retry={() => void list.refetch()} /> : null}
    {list.isSuccess && !active.length && !editor ? <p className="muted">{t('webhooks.thisTargetHasNoNotification')}</p> : null}
    {active.length ? <ul className="webhook-list">
      {active.map((item) => <li key={item.id}>
        <div className="webhook-endpoint">
          <div className="meta-line">
            <strong>{item.name}</strong>
            <Badge tone={item.enabled ? 'success' : 'neutral'}>{item.enabled ? t('common.enabled') : t('common.disabled')}</Badge>
          </div>
          {item.format === 'husky'
            ? <span className="webhook-url" title={item.url}>{item.url}</span>
            : <span className="webhook-url">{t('webhooks.urlFromPlatformReference', { value: formats()[item.format] })}</span>}
          <small className="muted">{t('webhooks.revision', { map: item.events.map((type) => events()[type]).join(t('common.comma')), revision: item.revision })}</small>
        </div>
        <div className="button-row">
          <button type="button" className="button" aria-label={t('webhooks.edit', { name: item.name })} disabled={remove.isPending || Boolean(editor)}
            onClick={(event) => {
              opener.current = event.currentTarget
              setRemoving(undefined)
              setEditor({ endpoint: item })
              setFeedback(undefined)
            }}>{t('common.edit')}</button>
          <button type="button" className="button" aria-label={t('webhooks.viewDeliveriesFor', { name: item.name })}
            aria-pressed={history === item.id} onClick={() => setHistory(history === item.id ? undefined : item.id)}>{t('webhooks.deliveries')}</button>
          <button type="button" className="button quiet" aria-label={t('webhooks.remove', { name: item.name })} disabled={remove.isPending || Boolean(editor)}
            onClick={() => {
              setEditor(undefined)
              setFeedback(undefined)
              remove.reset()
              setRemoving(item)
            }}>{t('common.remove')}</button>
        </div>
      </li>)}
    </ul> : null}
    {editor ? <EndpointEditor key={editor.endpoint?.id ?? 'new'} api={api} initial={editor.endpoint}
      latest={items.find((item) => item.id === editor.endpoint?.id && !item.deletedAt)}
      refresh={refresh} onClose={closeEditor} /> : null}
    {removing ? <Notice tone="warning">
      <p>{t('webhooks.removingCancelsDeliveriesThatHavent', { name: removing.name })}</p>
      {remove.isError ? <p role="alert">{stale(remove.error) ? t('webhooks.thisEndpointHasChangedSelect') : remove.error.message}</p> : null}
      <div className="button-row">
        <button className="button" type="button" disabled={remove.isPending} onClick={() => setRemoving(undefined)}>{t('common.cancel')}</button>
        <button className="button" type="button" disabled={remove.isPending || stale(remove.error)}
          onClick={() => remove.mutate(removing)}>{t('webhooks.confirmRemoval')}</button>
      </div>
    </Notice> : null}
    {removed.length ? <details className="webhook-removed">
      <summary>{t('webhooks.removedEndpoints', { count: removed.length })}</summary>
      <ul className="webhook-list">{removed.map((item) => <li key={item.id}>
        <div className="webhook-endpoint"><strong>{item.name}</strong><small className="muted">{t('webhooks.removedAt')}<Time value={item.deletedAt} /></small></div>
        <button type="button" className="button" aria-label={t('webhooks.viewDeliveriesFor', { name: item.name })}
          aria-pressed={history === item.id} onClick={() => setHistory(history === item.id ? undefined : item.id)}>{t('webhooks.deliveries')}</button>
      </li>)}</ul>
    </details> : null}
    {recorded ? <DeliveryHistory key={recorded.id} api={api} endpoint={recorded} queryKey={key} /> : null}
  </section>
}

function EndpointEditor({ api, initial, latest, refresh, onClose }: {
  api: WebhookApi
  initial?: WebhookEndpoint
  latest?: WebhookEndpoint
  refresh: () => Promise<void>
  onClose: (message?: ReactNode) => void
}) {
  const [revision, setRevision] = useState(initial?.revision)
  const [input, setInput] = useState<WebhookEndpointInput>(() => ({
    name: initial?.name ?? '',
    format: initial?.format ?? 'husky',
    url: initial?.url ?? '',
    events: initial?.events ?? [],
    enabled: initial?.enabled ?? true,
  }))
  const [clearKey, setClearKey] = useState(false)
  const [eventsError, setEventsError] = useState(false)
  const labelId = useId()
  const errorId = useId()
  const keyHelpId = useId()
  const nameInput = useRef<HTMLInputElement>(null)
  const firstEvent = useRef<HTMLInputElement>(null)
  useEffect(() => { nameInput.current?.focus() }, [])

  const changed = Boolean(initial && revision !== latest?.revision)
  const saved = latest ?? initial
  const chat = input.format !== 'husky'
  const referenceConfigured = saved?.signingConfigured
  const keyRequired = input.enabled && !referenceConfigured
  const urlConfigured = Boolean(saved && saved.format !== 'husky')
  const mutation = useMutation({
    mutationFn: (request: WebhookEndpointInput) => initial && revision
      ? api.update(initial.id, revision, request)
      : api.create(request),
    onSuccess: async (endpoint) => {
      await refresh()
      onClose(live(() => t('webhooks.saved', { name: endpoint.name })))
    },
    onError: (error) => { if (stale(error)) void refresh() },
  })
  function save(event: FormEvent) {
    event.preventDefault()
    if (!input.events.length) {
      setEventsError(true)
      firstEvent.current?.focus()
      return
    }
    const signingKeyRef = !input.enabled && clearKey ? '' : input.signingKeyRef?.trim() || undefined
    const { name, format, events: selected, enabled } = input
    mutation.mutate(chat
      ? { name, format, events: selected, enabled, urlRef: input.urlRef?.trim() || undefined }
      : { name, format, events: selected, enabled, url: input.url, signingKeyRef })
  }

  return <form className="form webhook-editor" aria-labelledby={labelId} onSubmit={save}>
    <h3 id={labelId}>{initial ? t('webhooks.edit', { name: initial.name }) : t('webhooks.addNotificationEndpoint')}</h3>
    {changed || stale(mutation.error) ? <Notice tone="warning">
      <p>{latest ? t('webhooks.thisEndpointHasChangedAnd', { revision: latest.revision }) : t('webhooks.thisEndpointHasBeenRemoved')}</p>
      {changed && latest ? <button className="button" type="button" onClick={() => {
        setRevision(latest.revision)
        mutation.reset()
      }}>{t('webhooks.continueEditingFromRevision', { revision: latest.revision })}</button> : null}
    </Notice> : null}
    {mutation.isError && !stale(mutation.error) ? <LoadError error={mutation.error} /> : null}
    <fieldset disabled={mutation.isPending}>
      <legend>{t('webhooks.notificationEndpoint')}</legend>
      <div className="field-grid">
        <label>{t('common.name')}<input ref={nameInput} value={input.name} required maxLength={100}
          onChange={(event) => setInput({ ...input, name: event.target.value })} /></label>
        <label>{t('webhooks.notificationFormat')}<select value={input.format} onChange={(event) => {
          setInput({ ...input, format: event.target.value as WebhookFormat })
          setClearKey(false)
        }}>
          {(Object.keys(formats()) as WebhookFormat[]).map((format) => <option key={format} value={format}>{formats()[format]}</option>)}
        </select></label>
      </div>
      <label className="checkbox-label"><input type="checkbox" checked={input.enabled} onChange={(event) => {
        setInput({ ...input, enabled: event.target.checked })
        setClearKey(false)
      }} />{t('webhooks.enableThisEndpoint')}</label>
      {chat ? <>
        <label>{t('webhooks.urlReference')}<input value={input.urlRef ?? ''} placeholder="ref:release-chat-url" autoComplete="off"
          spellCheck={false} required={!urlConfigured} aria-describedby={keyHelpId} maxLength={132}
          onChange={(event) => setInput({ ...input, urlRef: event.target.value })} /></label>
        <p id={keyHelpId} className="muted">{urlConfigured
          ? t('webhooks.urlReferenceIsSetLeave')
          : t('webhooks.treatChatUrlLikePassword')}</p>
      </> : <>
        <label>Webhook URL<input required type="url" value={input.url ?? ''} maxLength={2048} placeholder="https://"
          spellCheck={false} onChange={(event) => setInput({ ...input, url: event.target.value })} /></label>
        <label>{t('webhooks.signingKeyReference')}<input value={input.signingKeyRef ?? ''} placeholder="ref:release-webhook" autoComplete="off"
          spellCheck={false} disabled={clearKey} required={keyRequired} aria-describedby={keyHelpId} maxLength={132}
          onChange={(event) => setInput({ ...input, signingKeyRef: event.target.value })} /></label>
        <p id={keyHelpId} className="muted">{referenceConfigured ? t('webhooks.signatureIsSetLeaveBlank') : t('webhooks.useRefReferenceProvidedBy')}</p>
        {!input.enabled && referenceConfigured ? <label className="checkbox-label">
          <input type="checkbox" checked={clearKey} onChange={(event) => setClearKey(event.target.checked)} />{t('webhooks.clearSignatureReference')}
        </label> : null}
      </>}
    </fieldset>
    <fieldset disabled={mutation.isPending} aria-describedby={eventsError ? errorId : undefined}>
      <legend>{t('webhooks.triggerEvents')}</legend>
      <div className="webhook-events">
        {(Object.keys(events()) as WebhookEvent[]).map((type, index) => <label className="checkbox-label" key={type}>
          <input ref={index === 0 ? firstEvent : undefined} type="checkbox" checked={input.events.includes(type)}
            aria-invalid={eventsError || undefined} aria-describedby={eventsError ? errorId : undefined}
            onChange={(event) => {
              setEventsError(false)
              setInput({ ...input, events: event.target.checked ? [...input.events, type] : input.events.filter((value) => value !== type) })
            }} />{events()[type]}
        </label>)}
      </div>
      {eventsError ? <p id={errorId} role="alert" className="webhook-error">{t('webhooks.selectAtLeastOneEvent')}</p> : null}
    </fieldset>
    <div className="form-actions">
      <button className="button" type="button" disabled={mutation.isPending} onClick={() => onClose()}>{t('webhooks.cancelEditing')}</button>
      <button className="button primary" type="submit" disabled={mutation.isPending || changed || stale(mutation.error)}>
        {mutation.isPending ? t('common.saving') : t('webhooks.saveEndpoint')}
      </button>
    </div>
  </form>
}

function DeliveryHistory({ api, endpoint, queryKey }: {
  api: WebhookApi
  endpoint: WebhookEndpoint
  queryKey: readonly string[]
}) {
  const client = useQueryClient()
  const key = [...queryKey, endpoint.id, 'deliveries']
  const history = useInfiniteQuery({
    queryKey: key,
    queryFn: ({ pageParam, signal }) => api.deliveries(endpoint.id, pageParam, signal),
    initialPageParam: '',
    getNextPageParam: (last) => last.nextCursor,
  })
  const retry = useMutation({
    mutationFn: (id: string) => api.retry(endpoint.id, id),
    onSuccess: () => client.invalidateQueries({ queryKey: key, exact: true }),
  })
  const items = history.data?.pages.flatMap((page) => page.items) ?? []
  const title = useId()
  return <section className="webhook-history" aria-labelledby={title}>
    <div className="webhook-heading">
      <h3 id={title}>{t('webhooks.deliveriesFor', { name: endpoint.name })}</h3>
      <button className="button" type="button" disabled={history.isFetching} onClick={() => void history.refetch()}>
        <RotateCw size={15} aria-hidden="true" />{t('webhooks.refreshDeliveries')}
      </button>
    </div>
    <p className="webhook-feedback" role="status">{retry.isSuccess && endpoint.enabled ? t('webhooks.retryQueued') : ''}</p>
    {retry.isError ? <Notice tone="danger">{retry.error instanceof ApiError && retry.error.code === 'delivery_not_retryable'
      ? t('webhooks.thisDeliveryHasChangedOr') : retry.error.message}</Notice> : null}
    {history.isPending ? <Loading label={t('webhooks.loadingDeliveries')} /> : null}
    {history.isError ? <LoadError error={history.error} retry={() => void history.refetch()} /> : null}
    {history.isSuccess && !items.length ? <p className="muted">{t('webhooks.noDeliveries')}</p> : null}
    {items.length ? <ul className="webhook-list">
      {items.map((item) => {
        const [label, tone] = states()[item.state]
        const retryable = item.state === 'failed' && endpoint.enabled && item.endpointRevision === endpoint.revision
        return <li key={item.id}>
          <div className="webhook-endpoint">
            <div className="meta-line"><strong>{events()[item.type]}</strong><Badge tone={tone}>{label}</Badge></div>
            <small className="muted"><Time value={item.createdAt} />{t('webhooks.attemptCountRevision', { count: item.attemptCount, endpointRevision: item.endpointRevision, detail: item.lastHttpStatus ? ` · HTTP ${item.lastHttpStatus}` : '' })}</small>
            {item.lastErrorCode ? <small className="webhook-error">{errors()[item.lastErrorCode] ?? item.lastErrorCode}</small> : null}
            {item.lastAttemptAt ? <small className="muted">{t('webhooks.lastAttempt')}<Time value={item.lastAttemptAt} /></small> : null}
            {item.nextAttemptAt ? <small className="muted">{t('webhooks.nextAttempt')}<Time value={item.nextAttemptAt} /></small> : null}
            {item.state === 'failed' && !retryable ? <small className="muted">
              {endpoint.deletedAt ? t('webhooks.endpointRemoved') : !endpoint.enabled ? t('webhooks.endpointDisabled') : t('webhooks.thisDeliveryUsedEarlierEndpoint')}
            </small> : null}
            <small className="webhook-id muted">{t('webhooks.event')}<code>{item.eventId}</code><br />{t('webhooks.delivery')}<code>{item.id}</code></small>
          </div>
          {retryable ? <button type="button" className="button" disabled={retry.isPending}
            onClick={() => retry.mutate(item.id)}>{t('webhooks.retryDelivery')}</button> : null}
        </li>
      })}
    </ul> : null}
    {history.hasNextPage ? <button className="button" type="button" disabled={history.isFetching}
      onClick={() => void history.fetchNextPage()}>{t('webhooks.loadMoreDeliveries')}</button> : null}
  </section>
}
