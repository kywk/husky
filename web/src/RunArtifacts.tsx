import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { Download, RotateCw } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, ApiError } from './api'
import type { SessionStatus } from './api'
import type { RunArtifact, RunArtifactPage } from './artifactContracts'
import type { BoardSummary } from './contracts'
import { Badge, LoadError, Loading, Notice, Sha, Time } from './ui'
import './run-artifacts.css'

type ArtifactScope = {
  board: Pick<BoardSummary, 'id' | 'workspaceId'>
  runId: string
  targetId?: string
}

export function RunArtifactSection(props: ArtifactScope) {
  const [open, setOpen] = useState(false)
  return <details className="surface artifact-disclosure" onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary>產物下載</summary>
    {open ? <RunArtifactPanel {...props} /> : null}
  </details>
}

export function RunArtifactPanel({ board, runId, targetId }: ArtifactScope) {
  const client = useQueryClient()
  const session = client.getQueryData<SessionStatus>(['browser-session'])
  const user = session?.mode === 'oidc' ? session.session : undefined
  const query = useInfiniteQuery({
    queryKey: ['run-artifacts', user?.user.id, user?.expiresAt, board.workspaceId, board.id, runId, targetId],
    initialPageParam: '',
    getNextPageParam: (page: RunArtifactPage) => page.nextCursor,
    retry: false,
    queryFn: async ({ pageParam, signal }): Promise<RunArtifactPage> => {
      const data = await api.runArtifacts(board.id, runId, targetId, pageParam, signal)
      if (data.boardId !== board.id || data.runId !== runId || data.items.some((item) =>
        item.boardId !== board.id || item.runId !== runId || (targetId && item.targetId !== targetId))) {
        throw new Error('附件資料與本次執行或部署目標不符。')
      }
      return data
    },
  })
  const items = query.data?.pages.flatMap((page) => page.items) ?? []

  function refresh() {
    void query.refetch()
  }

  if (query.isPending) return <Loading label="讀取附件…" />
  if (query.isError && !query.isFetchNextPageError) return <LoadError error={query.error} retry={refresh} />
  return <div className="artifact-section">
    <div className="artifact-toolbar">
      {items.length ? <h3>CI 收件紀錄</h3> : <p className="muted" role="status">這次執行尚無可下載附件。</p>}
      <button className="button" type="button" disabled={query.isFetching} onClick={refresh}>
        <RotateCw size={15} aria-hidden="true" />重新整理附件
      </button>
    </div>
    {items.length ? <ul className="artifact-list">
      {items.map((item) => <ArtifactRow key={item.id} item={item} onExpired={refresh} />)}
    </ul> : null}
    {query.isFetchNextPageError && query.error ? <LoadError error={query.error} retry={() => void query.fetchNextPage()} /> : null}
    {query.hasNextPage && !query.isFetchNextPageError ? <button className="button" type="button" disabled={query.isFetching}
      onClick={() => void query.fetchNextPage()}>{query.isFetchingNextPage ? '讀取中…' : '載入更多附件'}</button> : null}
  </div>
}

function ArtifactRow({ item, onExpired }: { item: RunArtifact; onExpired: () => void }) {
  const download = useRef<AbortController>(null)
  const [pending, setPending] = useState(false)
  const [expired, setExpired] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => () => download.current?.abort(), [])

  async function save() {
    if (download.current) return
    const request = new AbortController()
    download.current = request
    setPending(true)
    setError('')
    try {
      const { response, ensureActive } = await api.downloadArtifact(item.boardId, item.runId, item.id, request.signal)
      if (response.headers.get('x-artifact-sha256') !== item.sha256 ||
          response.headers.get('content-type')?.split(';', 1)[0] !== 'application/octet-stream') {
        throw new Error('下載回應的格式或摘要與收件紀錄不符。')
      }
      const body = await response.blob()
      if (body.size !== item.sizeBytes) throw new Error('下載長度與收件紀錄不符。')
      if (globalThis.crypto?.subtle) {
        const digest = await crypto.subtle.digest('SHA-256', await body.arrayBuffer())
        const hex = Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('')
        if (hex !== item.sha256) throw new Error('下載檔案的 SHA-256 與收件紀錄不符。')
      }
      if (request.signal.aborted) return
      ensureActive()
      const objectURL = URL.createObjectURL(body)
      const link = document.createElement('a')
      link.href = objectURL
      link.download = item.filename
      document.body.appendChild(link)
      link.click()
      link.remove()
      window.setTimeout(() => URL.revokeObjectURL(objectURL), 1_000)
    } catch (cause) {
      if (request.signal.aborted) return
      if (cause instanceof ApiError && cause.code === 'artifact_expired') {
        setExpired(true)
        onExpired()
      } else {
        setError(cause instanceof Error ? cause.message : '下載失敗，請稍後重試。')
      }
    } finally {
      download.current = null
      if (!request.signal.aborted) setPending(false)
    }
  }

  const available = item.state === 'available' && !expired
  return <li className="artifact-row">
    <div className="artifact-toolbar">
      <div><strong>{item.filename}</strong><div className="muted artifact-path"><code>{item.path}</code></div></div>
      {available ? <button className="button" type="button" aria-label={`下載 ${item.filename}`} disabled={pending}
        onClick={() => void save()}><Download size={16} aria-hidden="true" />{pending ? '下載中…' : '下載'}</button>
        : <Badge tone="warning">附件已過期</Badge>}
    </div>
    <dl className="artifact-facts">
      <div><dt>目標</dt><dd>{item.targetId}</dd></div>
      <div><dt>候選 SHA</dt><dd><Sha value={item.candidateSha} /></dd></div>
      <div><dt>Pipeline / Job</dt><dd><code>{item.pipelineId} / {item.jobId}</code></dd></div>
      <div><dt>大小</dt><dd>{item.sizeBytes.toLocaleString('zh-TW')} B</dd></div>
      <div><dt>收件時間</dt><dd><Time value={item.receivedAt} /></dd></div>
      <div><dt>保存期限</dt><dd><Time value={item.expiresAt} /></dd></div>
      <div className="artifact-digest"><dt>SHA-256</dt><dd><code>{item.sha256}</code></dd></div>
    </dl>
    {error ? <Notice tone="danger">{error}</Notice> : null}
  </li>
}
