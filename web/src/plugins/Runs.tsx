import { useEffect, useState } from 'react'
import { Link, useParams, useNavigate, useSearchParams } from 'react-router'
import { fetchApi, request } from '../api'
import { boardUrl, runUrl } from '../routes'
import { enc, useList, useRead, write, type PanelProps, type Run, type Flow } from './api'
import { Details, Failure, useAction, changeState } from './Shared'
import { flowPath, states } from './Summary'
interface Output {
  id: string
  name: string
  locked: boolean
  expired: boolean
  revision: number
  digest: string
}
interface Detail extends Run {
  sha: string
  outputs: Output[]
}
const kinds: Record<string, string> = { automatic: '正式', manual: '手動', test: '試跑', retry: '重試' }
export function Runs(props: PanelProps) {
  const { base, board, workspace, caps } = props
  const { runId } = useParams()
  const [params, set] = useSearchParams()
  const url = boardUrl(workspace, board!) + '/plugins/runs'
  const filters = ['lineId', 'stageId', 'sourceRunId', 'status', 'kind']
  const query = new URLSearchParams([...params].filter(([k, v]) => filters.includes(k) && v))
  const rows = useList<Run>(base, '/runs?' + query, !runId, 10000)
  const flows = useList<Flow>(base, '/flows', caps.operate && !runId)
  const a = useAction(base)
  const go = useNavigate()
  if (runId) return <RunDetail key={runId} {...props} id={runId} url={url} />
  return (
    <>
      <h2>執行紀錄</h2>
      {caps.operate && (
        <details className="box">
          <summary>手動執行外掛</summary>
          <p>使用目前生效流程，不重新部署。可能重複寄送通知。</p>
          <Failure error={flows.error} />
          <form
            className="row"
            onSubmit={(e) => {
              e.preventDefault()
              const form = new FormData(e.currentTarget)
              const f = flows.data?.[Number(form.get('flow'))]
              if (!f || flows.error) return
              void a.act(async () => {
                const res = await write<{ runId: string }>(base + flowPath(f.lineId, f.stageId) + '/runs', {
                  sourceRunId: form.get('sourceRunId'),
                  attemptId: form.get('attemptId'),
                  reason: form.get('reason'),
                  expectedRevision: f.revision,
                })
                if (res.runId) go(url + '/' + enc(res.runId))
                return '已送出'
              })
            }}
          >
            <label>
              生效流程
              <select name="flow" required>
                {!flows.error &&
                  flows.data?.map(
                    (f, i) =>
                      f.enabled && (
                        <option key={i} value={i}>
                          {f.lineId} / {f.stageId} · r{f.revision}
                        </option>
                      ),
                  )}
              </select>
            </label>
            <label>
              來源組版 ID
              <input name="sourceRunId" required />
            </label>
            <label>
              嘗試 ID
              <input name="attemptId" required />
            </label>
            <label>
              原因
              <input name="reason" required />
            </label>
            <button disabled={a.pending}>確認手動執行</button>
          </form>
          {a.status}
        </details>
      )}
      <form
        className="row"
        key={query.toString()}
        onSubmit={(e) => {
          e.preventDefault()
          set(new URLSearchParams([...new FormData(e.currentTarget)].map(([k, v]) => [k, String(v)])))
        }}
      >
        {filters.map((k, i) => (
          <label key={k}>
            {['發佈線', '階段', '來源組版', '狀態', '類型'][i]}
            {i === 4 ? (
              <select name={k} defaultValue={params.get(k) ?? ''}>
                <option value="">全部</option>
                {Object.entries(kinds).map(([v, t]) => (
                  <option value={v} key={v}>
                    {t}
                  </option>
                ))}
              </select>
            ) : (
              <input size={12} name={k} defaultValue={params.get(k) ?? ''} />
            )}
          </label>
        ))}
        <button>篩選</button>
      </form>
      {rows.error ? (
        <Failure error={rows.error} />
      ) : (
        <article>
          <table>
            <thead>
              <tr>
                <th>執行</th>
                <th>類型</th>
                <th>發佈線 / 階段</th>
                <th>來源</th>
                <th>執行狀態</th>
                <th>檢查</th>
              </tr>
            </thead>
            <tbody>
              {rows.data
                ?.filter((r) => r.boardId === board)
                .map((r) => (
                  <tr key={r.id}>
                    <td>
                      <Link to={url + '/' + enc(r.id)}>{r.id}</Link>
                    </td>
                    <td>{kinds[r.kind] || r.kind}</td>
                    <td>
                      {r.lineId} / {r.stageId}
                    </td>
                    <td>{r.sourceRunId}</td>
                    <td>{states[r.execution] || r.execution}</td>
                    <td>{states[r.check ?? ''] || r.check || '—'}</td>
                  </tr>
                ))}
            </tbody>
          </table>
          {!rows.data?.length && (rows.isPending ? '載入中…' : '尚無執行紀錄')}
        </article>
      )}
    </>
  )
}
function RunDetail({ base, workspace, board, caps, id, url }: PanelProps & { id: string; url: string }) {
  const path = '/runs/' + enc(id)
  const q = useRead<Detail>(base, path, true, 5000)
  const a = useAction(base)
  const r = q.data
  const [logs, show] = useState(false)
  if (q.error) return <Failure error={q.error} />
  if (!r) return <p>載入中…</p>
  if (r.id !== id || r.boardId !== board) return <p>執行來源不符</p>
  function command(action: string, decision?: string) {
    const reason = prompt('請輸入操作原因。重試採用原快照，請先確認外送狀態。')
    if (!reason?.trim()) return
    const evidence = decision === 'confirm' ? prompt('核對證據') : undefined
    if (decision === 'confirm' && !evidence) return
    void a.act(async () => {
      const res = await write<{ runId?: string }>(base + path + '/' + action, {
        reason,
        decision,
        evidence,
        expectedRevision: r?.revision,
      })
      return res.runId ? <Link to={url + '/' + enc(res.runId)}>查看新執行 {res.runId}</Link> : '已送出'
    })
  }
  return (
    <>
      <Link to={url}>返回執行紀錄</Link>
      <article>
        <h2>
          {kinds[r.kind] || r.kind} · {id}
        </h2>
        <p>
          {r.lineId} / {r.stageId} · 流程 r{r.flowRevision} · SHA {r.sha} · Pipeline {r.pipelineId} · 嘗試{' '}
          {r.attemptId}
        </p>
        {r.sourceRunId && <Link to={runUrl(workspace, board!, r.sourceRunId)}>原組版 #{r.sourceRunId}</Link>}
        <p>
          執行 {states[r.execution] || r.execution}　檢查 {states[r.check ?? ''] || r.check || '—'}　{r.reason}
        </p>
        {r.execution === 'unknown' && <p role="alert">外送結果待核對，通知可能已送出。請查核收件證據。</p>}
        {a.status}
        {caps.operate && (
          <fieldset disabled={a.pending}>
            <div className="row">
              {r.execution === 'unknown' ? (
                <>
                  <button onClick={() => command('reconcile', 'confirm')}>確認結果</button>
                  <button onClick={() => command('reconcile', 'abandon')}>具名放棄</button>
                </>
              ) : ['queued', 'preparing', 'running'].includes(r.execution) ? (
                <button onClick={() => command('cancel')}>取消執行</button>
              ) : (
                <button onClick={() => command('retry')}>重試外掛</button>
              )}
            </div>
          </fieldset>
        )}
        <table>
          <thead>
            <tr>
              <th>實例</th>
              <th>執行</th>
              <th>檢查</th>
              <th>分數 / 門檻</th>
              <th>原因</th>
            </tr>
          </thead>
          <tbody>
            {r.steps?.map((s, i) => (
              <tr key={i}>
                <td>
                  <Details title={s.id} data={s} />
                </td>
                <td>{states[s.execution] || s.execution}</td>
                <td>{states[s.check ?? ''] || s.check || '—'}</td>
                <td>
                  {s.score ?? '—'} / {s.threshold ?? '—'}
                </td>
                <td>{s.reason}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <Details data={r} title="執行快照" />
        <button onClick={() => show(!logs)}>{logs ? '關閉' : '查看'}增量日誌</button>
        {logs && <Logs path={base + path + '/logs'} />}
        <h3>輸出報告</h3>
        {r.outputs?.map((o) => {
          const root = base + path + '/outputs/' + enc(o.id)
          return (
            <div className="row" key={o.id}>
              {o.name} · {o.digest}
              {o.expired ? (
                '已過期，僅保留摘要'
              ) : (
                <>
                  <button
                    disabled={a.pending}
                    onClick={() =>
                      a.act(async () => {
                        const { response, ensureActive } = await fetchApi(root + '/download')
                        const blob = await response.blob()
                        ensureActive()
                        const link = document.createElement('a')
                        link.href = URL.createObjectURL(blob)
                        link.download = o.name
                        link.click()
                        setTimeout(() => URL.revokeObjectURL(link.href), 10000)
                        return '已下載'
                      })
                    }
                  >
                    下載
                  </button>
                  {caps.manage && (
                    <button
                      disabled={a.pending}
                      onClick={() => a.act(() => changeState(root + '/lock', o.revision, { locked: !o.locked }))}
                    >
                      {o.locked ? '解鎖' : '鎖定'}
                    </button>
                  )}
                </>
              )}
            </div>
          )
        })}
      </article>
    </>
  )
}
function Logs({ path }: { path: string }) {
  const [lines, set] = useState<string[]>([])
  const [error, fail] = useState('')
  useEffect(() => {
    const abort = new AbortController()
    let timer: number
    let cursor = ''
    async function poll() {
      try {
        const page = await request<{ items: (string | { message: string })[]; nextCursor?: string }>(
          path + '?after=' + enc(cursor),
          { signal: abort.signal },
        )
        if (abort.signal.aborted) return
        const batch = page.items.map((x) => (typeof x === 'string' ? x : x.message))
        const incremental = !!cursor
        set((prev) => (incremental ? [...prev, ...batch] : batch).slice(-2000))
        cursor = page.nextCursor || cursor
        timer = window.setTimeout(poll, 3000)
      } catch (e) {
        if (!abort.signal.aborted) {
          set([])
          fail(String(e))
        }
      }
    }
    void poll()
    return () => {
      abort.abort()
      clearTimeout(timer)
    }
  }, [path])
  return <pre>{error || lines.join('\n') || '尚無日誌'}</pre>
}
