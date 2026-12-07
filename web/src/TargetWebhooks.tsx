import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, RotateCw } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { ApiError, targetWebhookApi } from './api'
import { queries } from './queries'
import { Badge, LoadError, Loading, Notice, Time } from './ui'
import type { WebhookDelivery, WebhookEndpoint, WebhookEndpointInput, WebhookEvent, WebhookFormat } from './webhookContracts'

import './target-webhooks.css'

const events: Record<WebhookEvent, string> = {
  merge_failed: '合併失敗',
  deploy_failed: '部署失敗',
  deploy_succeeded: '部署成功',
}

const formats: Record<WebhookFormat, string> = {
  husky: 'Husky（簽章 JSON）',
  slack: 'Slack',
  teams: 'Microsoft Teams',
}

const states = {
  pending: ['待投遞', 'info'],
  sending: ['投遞中', 'info'],
  retrying: ['等待重試', 'warning'],
  delivered: ['已送達', 'success'],
  failed: ['投遞失敗', 'danger'],
  cancelled: ['已取消', 'neutral'],
} as const satisfies Record<WebhookDelivery['state'], readonly [string, string]>

const errors: Record<string, string> = {
  http_status: '接收端回應失敗',
  timeout: '接收端逾時',
  network_error: '連線失敗',
  dns_error: 'DNS 查詢失敗',
  destination_rejected: '目的地不符合出站政策',
  redirect_rejected: '接收端回傳重新導向',
  tls_verification_failed: 'TLS 憑證驗證失敗',
  signing_key_unavailable: '簽章金鑰無法使用',
  url_ref_unavailable: '網址參照無法使用',
  invalid_payload: '事件內容無法轉成聊天訊息',
  lease_expired: '上次投遞結果未確認',
  endpoint_changed: '端點已變更',
  invalid_response: '接收端回應格式無效',
}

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
        throw new Error('Webhook 設定與目前的部署目標不符。')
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
  const [feedback, setFeedback] = useState('')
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
      setFeedback(`已移除 ${endpoint.name}。`)
      await refresh()
      addButton.current?.focus()
    },
    onError: () => { void refresh() },
  })

  function closeEditor(message = '') {
    setEditor(undefined)
    setFeedback(message)
  }

  return <section className="webhooks-panel" aria-labelledby={heading}>
    <div className="webhook-heading">
      <div>
        <h2 id={heading}>通知端點</h2>
        <p className="muted">符合任一勾選事件時，Husky 會向該端點傳送通知。</p>
      </div>
      <button ref={addButton} type="button" className="button" disabled={!list.isSuccess || remove.isPending || Boolean(editor)}
        onClick={(event) => {
          opener.current = event.currentTarget
          setRemoving(undefined)
          setEditor({})
          setFeedback('')
        }}><Plus size={16} aria-hidden="true" />新增 Webhook</button>
    </div>
    <p role="status" className="webhook-feedback">{feedback}</p>
    {list.isPending ? <Loading label="讀取通知端點…" /> : null}
    {list.isError ? <LoadError error={list.error} retry={() => void list.refetch()} /> : null}
    {list.isSuccess && !active.length && !editor ? <p className="muted">此目標尚未設定通知端點。</p> : null}
    {active.length ? <ul className="webhook-list">
      {active.map((item) => <li key={item.id}>
        <div className="webhook-endpoint">
          <div className="meta-line">
            <strong>{item.name}</strong>
            <Badge tone={item.enabled ? 'success' : 'neutral'}>{item.enabled ? '已啟用' : '已停用'}</Badge>
          </div>
          {item.format === 'husky'
            ? <span className="webhook-url" title={item.url}>{item.url}</span>
            : <span className="webhook-url">{formats[item.format]} · 網址由平台參照提供</span>}
          <small className="muted">{item.events.map((type) => events[type]).join('、')} · 修訂 {item.revision}</small>
        </div>
        <div className="button-row">
          <button type="button" className="button" aria-label={`編輯 ${item.name}`} disabled={remove.isPending || Boolean(editor)}
            onClick={(event) => {
              opener.current = event.currentTarget
              setRemoving(undefined)
              setEditor({ endpoint: item })
              setFeedback('')
            }}>編輯</button>
          <button type="button" className="button" aria-label={`查看 ${item.name} 的投遞紀錄`}
            aria-pressed={history === item.id} onClick={() => setHistory(history === item.id ? undefined : item.id)}>投遞紀錄</button>
          <button type="button" className="button quiet" aria-label={`移除 ${item.name}`} disabled={remove.isPending || Boolean(editor)}
            onClick={() => {
              setEditor(undefined)
              setFeedback('')
              remove.reset()
              setRemoving(item)
            }}>移除</button>
        </div>
      </li>)}
    </ul> : null}
    {editor ? <EndpointEditor key={editor.endpoint?.id ?? 'new'} api={api} initial={editor.endpoint}
      latest={items.find((item) => item.id === editor.endpoint?.id && !item.deletedAt)}
      refresh={refresh} onClose={closeEditor} /> : null}
    {removing ? <Notice tone="warning">
      <p>移除 {removing.name} 會取消尚未送出的投遞。可從已移除的端點查閱歷史紀錄。</p>
      {remove.isError ? <p role="alert">{stale(remove.error) ? '端點已更新，請重新選擇要移除的端點。' : remove.error.message}</p> : null}
      <div className="button-row">
        <button className="button" type="button" disabled={remove.isPending} onClick={() => setRemoving(undefined)}>取消</button>
        <button className="button" type="button" disabled={remove.isPending || stale(remove.error)}
          onClick={() => remove.mutate(removing)}>確認移除</button>
      </div>
    </Notice> : null}
    {removed.length ? <details className="webhook-removed">
      <summary>已移除的端點（{removed.length}）</summary>
      <ul className="webhook-list">{removed.map((item) => <li key={item.id}>
        <div className="webhook-endpoint"><strong>{item.name}</strong><small className="muted">移除於 <Time value={item.deletedAt} /></small></div>
        <button type="button" className="button" aria-label={`查看 ${item.name} 的投遞紀錄`}
          aria-pressed={history === item.id} onClick={() => setHistory(history === item.id ? undefined : item.id)}>投遞紀錄</button>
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
  onClose: (message?: string) => void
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
      onClose(`已儲存 ${endpoint.name}。`)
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
    <h3 id={labelId}>{initial ? `編輯 ${initial.name}` : '新增通知端點'}</h3>
    {changed || stale(mutation.error) ? <Notice tone="warning">
      <p>{latest ? `端點已有更新，目前為修訂 ${latest.revision}。草稿仍保留。` : '此端點已移除。'}</p>
      {changed && latest ? <button className="button" type="button" onClick={() => {
        setRevision(latest.revision)
        mutation.reset()
      }}>採用修訂 {latest.revision} 繼續編輯</button> : null}
    </Notice> : null}
    {mutation.isError && !stale(mutation.error) ? <LoadError error={mutation.error} /> : null}
    <fieldset disabled={mutation.isPending}>
      <legend>通知端點</legend>
      <div className="field-grid">
        <label>名稱<input ref={nameInput} value={input.name} required maxLength={100}
          onChange={(event) => setInput({ ...input, name: event.target.value })} /></label>
        <label>通知格式<select value={input.format} onChange={(event) => {
          setInput({ ...input, format: event.target.value as WebhookFormat })
          setClearKey(false)
        }}>
          {(Object.keys(formats) as WebhookFormat[]).map((format) => <option key={format} value={format}>{formats[format]}</option>)}
        </select></label>
      </div>
      <label className="checkbox-label"><input type="checkbox" checked={input.enabled} onChange={(event) => {
        setInput({ ...input, enabled: event.target.checked })
        setClearKey(false)
      }} />啟用此端點</label>
      {chat ? <>
        <label>網址參照<input value={input.urlRef ?? ''} placeholder="ref:release-chat-url" autoComplete="off"
          spellCheck={false} required={!urlConfigured} aria-describedby={keyHelpId} maxLength={132}
          onChange={(event) => setInput({ ...input, urlRef: event.target.value })} /></label>
        <p id={keyHelpId} className="muted">{urlConfigured
          ? '已設定網址參照，留空沿用目前參照。'
          : '聊天網址等同密碼，請平台人員放入機密目錄後填寫 ref: 參照。'}</p>
      </> : <>
        <label>Webhook URL<input required type="url" value={input.url ?? ''} maxLength={2048} placeholder="https://"
          spellCheck={false} onChange={(event) => setInput({ ...input, url: event.target.value })} /></label>
        <label>簽章金鑰參照<input value={input.signingKeyRef ?? ''} placeholder="ref:release-webhook" autoComplete="off"
          spellCheck={false} disabled={clearKey} required={keyRequired} aria-describedby={keyHelpId} maxLength={132}
          onChange={(event) => setInput({ ...input, signingKeyRef: event.target.value })} /></label>
        <p id={keyHelpId} className="muted">{referenceConfigured ? '已設定簽章，留空沿用目前參照。' : '使用平台提供的 ref: 參照。'}</p>
        {!input.enabled && referenceConfigured ? <label className="checkbox-label">
          <input type="checkbox" checked={clearKey} onChange={(event) => setClearKey(event.target.checked)} />清除簽章參照
        </label> : null}
      </>}
    </fieldset>
    <fieldset disabled={mutation.isPending} aria-describedby={eventsError ? errorId : undefined}>
      <legend>觸發事件</legend>
      <div className="webhook-events">
        {(Object.keys(events) as WebhookEvent[]).map((type, index) => <label className="checkbox-label" key={type}>
          <input ref={index === 0 ? firstEvent : undefined} type="checkbox" checked={input.events.includes(type)}
            aria-invalid={eventsError || undefined} aria-describedby={eventsError ? errorId : undefined}
            onChange={(event) => {
              setEventsError(false)
              setInput({ ...input, events: event.target.checked ? [...input.events, type] : input.events.filter((value) => value !== type) })
            }} />{events[type]}
        </label>)}
      </div>
      {eventsError ? <p id={errorId} role="alert" className="webhook-error">請至少選擇一個通知事件。</p> : null}
    </fieldset>
    <div className="form-actions">
      <button className="button" type="button" disabled={mutation.isPending} onClick={() => onClose()}>取消編輯</button>
      <button className="button primary" type="submit" disabled={mutation.isPending || changed || stale(mutation.error)}>
        {mutation.isPending ? '儲存中…' : '儲存端點'}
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
      <h3 id={title}>{endpoint.name}的投遞紀錄</h3>
      <button className="button" type="button" disabled={history.isFetching} onClick={() => void history.refetch()}>
        <RotateCw size={15} aria-hidden="true" />更新紀錄
      </button>
    </div>
    <p className="webhook-feedback" role="status">{retry.isSuccess && endpoint.enabled ? '已排入重試。' : ''}</p>
    {retry.isError ? <Notice tone="danger">{retry.error instanceof ApiError && retry.error.code === 'delivery_not_retryable'
      ? '這筆投遞已變更或端點修訂已失效。請更新紀錄。' : retry.error.message}</Notice> : null}
    {history.isPending ? <Loading label="讀取投遞紀錄…" /> : null}
    {history.isError ? <LoadError error={history.error} retry={() => void history.refetch()} /> : null}
    {history.isSuccess && !items.length ? <p className="muted">尚無投遞紀錄。</p> : null}
    {items.length ? <ul className="webhook-list">
      {items.map((item) => {
        const [label, tone] = states[item.state]
        const retryable = item.state === 'failed' && endpoint.enabled && item.endpointRevision === endpoint.revision
        return <li key={item.id}>
          <div className="webhook-endpoint">
            <div className="meta-line"><strong>{events[item.type]}</strong><Badge tone={tone}>{label}</Badge></div>
            <small className="muted"><Time value={item.createdAt} /> · 嘗試 {item.attemptCount} 次 · 修訂 {item.endpointRevision}
              {item.lastHttpStatus ? ` · HTTP ${item.lastHttpStatus}` : ''}</small>
            {item.lastErrorCode ? <small className="webhook-error">{errors[item.lastErrorCode] ?? item.lastErrorCode}</small> : null}
            {item.lastAttemptAt ? <small className="muted">最近嘗試 <Time value={item.lastAttemptAt} /></small> : null}
            {item.nextAttemptAt ? <small className="muted">下次嘗試 <Time value={item.nextAttemptAt} /></small> : null}
            {item.state === 'failed' && !retryable ? <small className="muted">
              {endpoint.deletedAt ? '端點已移除' : !endpoint.enabled ? '端點已停用' : '這筆投遞使用較早的端點修訂'}
            </small> : null}
            <small className="webhook-id muted">事件 <code>{item.eventId}</code><br />投遞 <code>{item.id}</code></small>
          </div>
          {retryable ? <button type="button" className="button" disabled={retry.isPending}
            onClick={() => retry.mutate(item.id)}>重試投遞</button> : null}
        </li>
      })}
    </ul> : null}
    {history.hasNextPage ? <button className="button" type="button" disabled={history.isFetching}
      onClick={() => void history.fetchNextPage()}>載入更多投遞</button> : null}
  </section>
}
