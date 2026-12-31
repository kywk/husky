import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { Download, RotateCw } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { api, ApiError } from './api'
import type { SessionStatus } from './api'
import type { RunArtifact, RunArtifactPage } from './artifactContracts'
import type { BoardSummary } from './contracts'
import { Badge, LoadError, Loading, Notice, Sha, Time } from './ui'
import './run-artifacts.css'
import { i18n, live, localError, t } from './i18n'

type ArtifactScope = {
  board: Pick<BoardSummary, 'id' | 'workspaceId'>
  runId: string
  targetId?: string
}

export function RunArtifactSection(props: ArtifactScope) {
  const [open, setOpen] = useState(false)
  return <details className="surface artifact-disclosure" onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary>{t('runs.artifactDownloads')}</summary>
    {open ? <RunArtifactPanel {...props} /> : null}
  </details>
}

export function RunArtifactPanel({ board, runId, targetId }: ArtifactScope) {
  const client = useQueryClient()
  const session = client.getQueryData<SessionStatus>(['browser-session'])
  const user = session?.mode === 'ldap' ? session.session : undefined
  const query = useInfiniteQuery({
    queryKey: ['run-artifacts', user?.user.id, user?.expiresAt, board.workspaceId, board.id, runId, targetId],
    initialPageParam: '',
    getNextPageParam: (page: RunArtifactPage) => page.nextCursor,
    retry: false,
    queryFn: async ({ pageParam, signal }): Promise<RunArtifactPage> => {
      const data = await api.runArtifacts(board.id, runId, targetId, pageParam, signal)
      if (data.boardId !== board.id || data.runId !== runId || data.items.some((item) =>
        item.boardId !== board.id || item.runId !== runId || (targetId && item.targetId !== targetId))) {
        throw localError(() => t('runs.attachmentDataDoesntMatchThis'))
      }
      return data
    },
  })
  const items = query.data?.pages.flatMap((page) => page.items) ?? []

  function refresh() {
    void query.refetch()
  }

  if (query.isPending) return <Loading label={t('runs.loadingAttachments')} />
  if (query.isError && !query.isFetchNextPageError) return <LoadError error={query.error} retry={refresh} />
  return <div className="artifact-section">
    <div className="artifact-toolbar">
      {items.length ? <h3>{t('runs.ciReceipts')}</h3> : <p className="muted" role="status">{t('runs.thisRunHasNoAttachments')}</p>}
      <button className="button" type="button" disabled={query.isFetching} onClick={refresh}>
        <RotateCw size={15} aria-hidden="true" />{t('runs.refreshAttachments')}
      </button>
    </div>
    {items.length ? <ul className="artifact-list">
      {items.map((item) => <ArtifactRow key={item.id} item={item} onExpired={refresh} />)}
    </ul> : null}
    {query.isFetchNextPageError && query.error ? <LoadError error={query.error} retry={() => void query.fetchNextPage()} /> : null}
    {query.hasNextPage && !query.isFetchNextPageError ? <button className="button" type="button" disabled={query.isFetching}
      onClick={() => void query.fetchNextPage()}>{query.isFetchingNextPage ? t('common.loading') : t('runs.loadMoreAttachments')}</button> : null}
  </div>
}

function ArtifactRow({ item, onExpired }: { item: RunArtifact; onExpired: () => void }) {
  const download = useRef<AbortController>(null)
  const [pending, setPending] = useState(false)
  const [expired, setExpired] = useState(false)
  const [error, setError] = useState<ReactNode>()
  useEffect(() => () => download.current?.abort(), [])

  async function save() {
    if (download.current) return
    const request = new AbortController()
    download.current = request
    setPending(true)
    setError(undefined)
    try {
      const { response, ensureActive } = await api.downloadArtifact(item.boardId, item.runId, item.id, request.signal)
      if (response.headers.get('x-artifact-sha256') !== item.sha256 ||
          response.headers.get('content-type')?.split(';', 1)[0] !== 'application/octet-stream') {
        throw localError(() => t('runs.downloadsFormatOrDigestDoesnt'))
      }
      const body = await response.blob()
      if (body.size !== item.sizeBytes) throw localError(() => t('runs.downloadsLengthDoesntMatchReceipt'))
      if (globalThis.crypto?.subtle) {
        const digest = await crypto.subtle.digest('SHA-256', await body.arrayBuffer())
        const hex = Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('')
        if (hex !== item.sha256) throw localError(() => t('runs.downloadedFilesSha256Doesnt'))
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
        setError(live(() => cause instanceof Error ? cause.message : t('runs.downloadFailedTryAgainLater')))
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
      {available ? <button className="button" type="button" aria-label={t('runs.download', { filename: item.filename })} disabled={pending}
        onClick={() => void save()}><Download size={16} aria-hidden="true" />{pending ? t('runs.downloading') : t('runs.download2')}</button>
        : <Badge tone="warning">{t('runs.attachmentExpired')}</Badge>}
    </div>
    <dl className="artifact-facts">
      <div><dt>{t('runs.target')}</dt><dd>{item.targetId}</dd></div>
      <div><dt>{t('common.candidateSha')}</dt><dd><Sha value={item.candidateSha} /></dd></div>
      <div><dt>Pipeline / Job</dt><dd><code>{item.pipelineId} / {item.jobId}</code></dd></div>
      <div><dt>{t('runs.size')}</dt><dd>{i18n.number(item.sizeBytes)} B</dd></div>
      <div><dt>{t('runs.receivedAt')}</dt><dd><Time value={item.receivedAt} /></dd></div>
      <div><dt>{t('runs.keptUntil')}</dt><dd><Time value={item.expiresAt} /></dd></div>
      <div className="artifact-digest"><dt>SHA-256</dt><dd><code>{item.sha256}</code></dd></div>
    </dl>
    {error ? <Notice tone="danger">{error}</Notice> : null}
  </li>
}
