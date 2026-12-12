import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { ApiError, api } from './api'
import type { Rollback, RollbackStatus, RollbackVersion, RollbackVersions } from './contracts'
import { compactId } from './displayText'
import './operations.css'
import { queries, rollbackActive } from './queries'
import { boardUrl, rollbackUrl, useBoardSummary } from './routes'
import { Dialog, Empty, LoadError, Loading, Notice, PipelineLink, Sha, StatusBadge, Time } from './ui'

const rollbackStatuses = {
  queued: ['退版排隊中', 'info'],
  preparing: ['退版準備中', 'info'],
  deploying: ['退版部署中', 'info'],
  succeeded: ['退版完成', 'success'],
  unknown: ['退版部署待核對', 'warning'],
  abandoned: ['已放棄退版', 'neutral'],
  failed: ['退版失敗', 'danger'],
} satisfies Record<RollbackStatus, Parameters<typeof StatusBadge>[0]['value']>

type Operation = { kind: 'create'; version: RollbackVersion } | { kind: 'retry'; rollback: Rollback } | { kind: 'abandon'; rollback: Rollback }

export function RollbackPage() {
  const board = useBoardSummary()
  const client = useQueryClient()
  const [search, setSearch] = useSearchParams()
  const versionCursor = search.get('versions') ?? ''
  const historyCursor = search.get('history') ?? ''
  const abandonId = search.get('abandon') ?? ''
  const versions = useQuery(queries.rollbackVersions(board.workspaceId, board.id, versionCursor))
  // 進行中的退版只會是最新一筆，翻閱舊紀錄時仍以第一頁判斷。
  const recent = useQuery(queries.rollbacks(board.workspaceId, board.id))
  const history = useQuery(queries.rollbacks(board.workspaceId, board.id, historyCursor))
  const stuck = useQuery(queries.publish(board.workspaceId, board.id, abandonId))
  const [operation, setOperation] = useState<Operation>()
  const [reason, setReason] = useState('')
  const [acknowledged, setAcknowledged] = useState(false)
  const latest = recent.data?.items[0]
  const active = recent.data?.items.find(rollbackActive)
  const abandoning = stuck.data?.boardId === board.id && stuck.data.abandonable ? stuck.data : undefined
  const enabled = versions.data?.enabled === true

  const refresh = () => {
    const prefix = queries.board(board.workspaceId, board.id).queryKey
    void client.invalidateQueries({ queryKey: [...prefix, 'rollback'] })
    void client.invalidateQueries({ queryKey: queries.governancePolicy(board.workspaceId, board.id).queryKey })
  }
  // 退版結束時，現行版本與保留狀態會跟著改變。
  const progress = latest ? `${latest.id}:${latest.status}` : ''
  useEffect(() => {
    if (!progress) return
    const prefix = queries.board(board.workspaceId, board.id).queryKey
    void client.invalidateQueries({ queryKey: [...prefix, 'rollback', 'versions'] })
    void client.invalidateQueries({ queryKey: queries.governancePolicy(board.workspaceId, board.id).queryKey })
  }, [client, board.workspaceId, board.id, progress])

  const submit = useMutation({
    mutationFn: (next: Operation) => {
      if (next.kind === 'abandon') return api.abandonRollback(next.rollback.id, reason.trim())
      if (next.kind === 'retry') return api.retryRollback(board.id, next.rollback.id)
      return api.createRollback(board.id, {
        archiveId: next.version.archiveId, reason: reason.trim(), dataCompatibilityAcknowledged: true,
        ...(abandoning ? { abandonPublishId: abandoning.id } : {}),
      })
    },
    onSuccess: () => {
      setOperation(undefined)
      if (abandonId) void client.invalidateQueries({ queryKey: queries.publish(board.workspaceId, board.id, abandonId).queryKey })
      setSearch({}, { replace: true })
      refresh()
    },
    onError: refresh,
  })

  function begin(next: Operation) {
    submit.reset()
    setReason('')
    setAcknowledged(false)
    setOperation(next)
  }

  function pageLink(name: 'versions' | 'history', cursor?: string) {
    const next = new URLSearchParams(search)
    if (cursor) next.set(name, cursor)
    else next.delete(name)
    return `?${next}`
  }

  const base = boardUrl(board.workspaceId, board.id)
  const creating = operation?.kind === 'create'
  const givingUp = operation?.kind === 'abandon'
  const reasonLength = Array.from(reason.trim()).length
  const ready = operation?.kind === 'abandon'
    ? active?.id === operation.rollback.id && active?.status === 'unknown' && reasonLength > 0 && reasonLength <= 500
    : !active && enabled && (!creating || (Boolean(reason.trim()) && acknowledged && !(abandonId && stuck.isPending)))

  return <section className="page-stack" aria-labelledby="rollback-heading">
    <Link className="inline-link back-link" to={`${base}/archives`}><ArrowLeft size={16} aria-hidden="true" />回到發版封存</Link>
    <div className="section-heading">
      <div><h2 id="rollback-heading">退版</h2><p>重新部署先前成功上線的產物，main 保持不變。不受凍結期與雙人規則限制。</p></div>
    </div>
    {versions.data && !enabled ? <Notice tone="info">這個部署尚未啟用退版。</Notice> : null}
    {abandoning ? <Notice tone="warning">
      送出退版時會一併放棄發版工作 #{compactId(abandoning.id)}，退版原因同時記為放棄原因。
      <p><Link to={rollbackUrl(board.workspaceId, board.id)}>不放棄該工作</Link></p>
    </Notice> : abandonId && !stuck.isPending ? <Notice tone="warning">
      指定的發版工作目前無法放棄，送出退版不會變更它。
    </Notice> : null}
    {active ? <Notice tone="info">release/{active.releaseKey} 的退版進行中，結束前無法建立其他退版或正式發版。</Notice> : null}

    {versions.isPending ? <Loading label="讀取可退版版本…" />
      : versions.isError ? <LoadError error={versions.error} retry={() => void versions.refetch()} />
      : enabled ? <>
        <CurrentVersions data={versions.data} />
        <section className="page-stack" aria-labelledby="versions-heading">
          <h3 id="versions-heading">可退版版本</h3>
          {versions.data.items.length ? <div className="table-wrap run-register" role="region" aria-labelledby="versions-heading" tabIndex={0}>
            <table>
              <thead><tr>
                <th scope="col">版本</th><th scope="col">上線時間與發版者</th><th scope="col">正式目標</th>
                <th scope="col">SHA 與產物</th><th scope="col">操作</th>
              </tr></thead>
              <tbody>{versions.data.items.map((version) => <tr key={version.archiveId}>
                <th scope="row"><Link to={`${base}/archives?archive=${encodeURIComponent(version.archiveId)}`}>release/{version.releaseKey}</Link></th>
                <td><div className="cell-stack"><Time value={version.publishedAt} /><span className="muted">{compactId(version.publishedBy)}</span></div></td>
                <td><code>{version.targetEnvironment}</code></td>
                <td><div className="cell-stack"><Sha value={version.sha} /><code title={version.artifactId}>{compactId(version.artifactId)}</code></div></td>
                <td><button className="button" type="button" disabled={Boolean(active) || submit.isPending}
                  onClick={() => begin({ kind: 'create', version })}>退到此版本</button></td>
              </tr>)}</tbody>
            </table>
          </div> : <p className="muted">{versions.data.targets.length
            ? '沒有可退版的版本。需有成功部署過、且與現行版本不同的封存。'
            : '此看板沒有正式部署目標，無法退版。'}</p>}
          {versionCursor || versions.data.nextCursor ? <nav className="button-row" aria-label="可退版版本分頁">
            {versionCursor ? <Link className="button" to={pageLink('versions')}>回到最新版本</Link> : null}
            {versions.data.nextCursor ? <Link className="button" to={pageLink('versions', versions.data.nextCursor)}>較早的版本</Link> : null}
          </nav> : null}
        </section>
      </> : null}

    <section className="page-stack" aria-labelledby="rollback-history-heading">
      <h3 id="rollback-history-heading">退版紀錄</h3>
      {history.isPending ? <Loading label="讀取退版紀錄…" />
        : history.isError ? <LoadError error={history.error} retry={() => void history.refetch()} />
        : history.data.items.length ? <div className="table-wrap run-register" role="region" aria-labelledby="rollback-history-heading" tabIndex={0}>
          <table>
            <thead><tr>
              <th scope="col">要求時間與操作者</th><th scope="col">版本與目標</th><th scope="col">進度</th>
              <th scope="col">原因與結果</th><th scope="col">操作</th>
            </tr></thead>
            <tbody>{history.data.items.map((item) => <tr key={item.id}>
              <th scope="row"><div className="cell-stack"><Time value={item.requestedAt} /><span className="muted">{compactId(item.requestedBy)}</span></div></th>
              <td><div className="cell-stack">
                <span>release/{item.releaseKey} · <Sha value={item.sha} /></span><code>{item.targetEnvironment}</code>
              </div></td>
              <td><span role={item.id === latest?.id ? 'status' : undefined}><StatusBadge
                value={rollbackStatuses[item.status]} /></span></td>
              <td><div className="cell-stack">
                <span>原因：{item.requestReason}</span>
                {item.reason ? <span className="muted">{item.reason}</span> : null}
                {item.abandonedReason ? <span>放棄原因：{item.abandonedReason}</span> : null}
                {item.abandonedAt ? <span className="muted"><Time value={item.abandonedAt} /> · {item.abandonedBy}</span> : null}
                {item.pipeline ? <PipelineLink pipeline={item.pipeline} /> : null}
              </div></td>
              <td>{item.status === 'unknown' ? <button className="button" type="button" disabled={submit.isPending}
                onClick={() => begin({ kind: 'abandon', rollback: item })}>放棄退版</button> : null}
                {item.retryable && enabled ? <button className="button" type="button" disabled={Boolean(active) || submit.isPending}
                onClick={() => begin({ kind: 'retry', rollback: item })}>重試退版</button> : null}</td>
            </tr>)}</tbody>
          </table>
        </div> : <Empty title="尚無退版紀錄" />}
      {historyCursor || history.data?.nextCursor ? <nav className="button-row" aria-label="退版紀錄分頁">
        {historyCursor ? <Link className="button" to={pageLink('history')}>回到最新紀錄</Link> : null}
        {history.data?.nextCursor ? <Link className="button" to={pageLink('history', history.data.nextCursor)}>下一頁</Link> : null}
      </nav> : null}
    </section>

    {operation ? <Dialog title={givingUp ? '放棄退版' : creating ? '確認退版' : '重試退版'} busy={submit.isPending} onClose={() => setOperation(undefined)}>
      <form className="form" onSubmit={(event) => {
        event.preventDefault()
        if (ready && !submit.isPending) submit.mutate(operation)
      }}>
        <VersionFacts version={operation.kind === 'create' ? operation.version : operation.rollback} />
        {operation.kind === 'create' ? <>
          <p>退版只重新部署這個版本的既有產物，不重新建置、不更動 main。Husky 不會還原服務的資料庫遷移。</p>
          {abandoning ? <p>同時放棄發版工作 #{compactId(abandoning.id)}。</p> : null}
          <label>退版原因
            <textarea required maxLength={500} rows={3} value={reason} onChange={(event) => setReason(event.target.value)} />
          </label>
          <label className="checkbox-label">
            <input type="checkbox" required checked={acknowledged} onChange={(event) => setAcknowledged(event.target.checked)} />
            我已評估舊版本與目前資料的相容性
          </label>
        </> : givingUp ? <>
          <p>請先人工核對正式環境。放棄會解除看板鎖定，不會中止外部部署，也不會更動 main 或現行版本證據。</p>
          <label>放棄原因（1～500 字）
            <textarea required rows={3} value={reason} onChange={(event) => setReason(event.target.value)} />
          </label>
          {reasonLength > 500 ? <Notice tone="danger">放棄原因超過 500 字。</Notice> : null}
          {active?.status !== 'unknown' || active.id !== operation.rollback.id
            ? <Notice tone="warning">退版狀態已變更，請關閉視窗查看最新紀錄。</Notice> : null}
        </> : <p>以相同版本與產物開始一次新的部署嘗試。</p>}
        {submit.error ? <Notice tone="danger">
          {submit.error.message}
          {submit.error instanceof ApiError && submit.error.code === 'release_publishing'
            ? ' 請到該批次的發版頁處理；正式部署已失敗時，可用「放棄並退版」。' : null}
        </Notice> : null}
        <div className="form-actions">
          <button className="button" type="button" autoFocus disabled={submit.isPending} onClick={() => setOperation(undefined)}>取消</button>
          <button className="button primary" disabled={!ready || submit.isPending}>
            {submit.isPending ? '提交中…' : givingUp ? '確認放棄退版' : creating ? '確認退版' : '確認重試'}
          </button>
        </div>
      </form>
    </Dialog> : null}
  </section>
}

function CurrentVersions({ data }: { data: RollbackVersions }) {
  if (!data.targets.length) return null
  return <section className="surface section-stack" aria-labelledby="current-heading">
    <h3 id="current-heading">正式環境現行版本</h3>
    {data.targets.map(({ targetEnvironment, current }) => <dl className="facts" key={targetEnvironment}>
      <div><dt>正式目標</dt><dd><code>{targetEnvironment}</code></dd></div>
      {current ? <>
        <div><dt>版本</dt><dd>release/{current.releaseKey}</dd></div>
        <div><dt>SHA</dt><dd><Sha value={current.sha} /></dd></div>
        <div><dt>產物</dt><dd><code title={current.artifactId}>{compactId(current.artifactId)}</code></dd></div>
        <div><dt>部署時間</dt><dd><Time value={current.deployedAt} /></dd></div>
      </> : <div><dt>版本</dt><dd>目前無法確認，最後成功的版本也列為可退版</dd></div>}
    </dl>)}
  </section>
}

function VersionFacts({ version }: { version: Pick<RollbackVersion, 'releaseKey' | 'targetEnvironment' | 'sha' | 'artifactId'> }) {
  return <dl className="facts">
    <div><dt>版本</dt><dd>release/{version.releaseKey}</dd></div>
    <div><dt>正式目標</dt><dd><code>{version.targetEnvironment}</code></dd></div>
    <div><dt>SHA</dt><dd><Sha value={version.sha} full /></dd></div>
    <div><dt>產物</dt><dd><code title={version.artifactId}>{compactId(version.artifactId)}</code></dd></div>
  </dl>
}
