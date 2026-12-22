import { useState } from 'react'
import { enc, useRead, useList, write, type PanelProps } from './api'
import { Failure, useAction, Details, changeState } from './Shared'
import type { Runner } from './Assets'

type Policy = { revision: number } & Record<string, number | string>
interface Usage {
  usedBytes: number
  reservedBytes: number
  quotaBytes: number
}
interface Preview {
  previewId: string
  reclaimableBytes: number
  included: unknown[]
  excluded: unknown[]
}
const size = (n: number) => (Number.isFinite(n) ? n.toLocaleString() + ' B' : '—')
const labels: Record<string, string> = {
  timezone: '時區',
  timeZone: '時區',
  cacheDays: '快取天數',
  sourceDays: '原始碼天數',
  imageDays: '映像天數',
  imageVersions: '映像保留版數',
  outputDays: '輸出天數',
  logDays: '日誌天數',
  auditDays: '稽核天數',
  quotaBytes: '配額（位元組）',
}
function Capacity({ base }: { base: string }) {
  const q = useRead<Usage>(base, '/usage', true, 15000)
  if (q.error) return <Failure error={q.error} />
  const u = q.data
  if (!u) return <p>讀取容量…</p>
  const pct = u.quotaBytes > 0 ? (100 * (u.usedBytes + (u.reservedBytes ?? 0))) / u.quotaBytes : 0
  return (
    <article>
      <h3>
        {size(u.usedBytes)} 已使用 · {size(u.reservedBytes)} 預留 · {size(u.quotaBytes)} 配額
      </h3>
      {u.quotaBytes > 0 && (
        <>
          <progress aria-label="含預留使用率" max={100} value={pct} />
          {pct.toFixed(1)}%
        </>
      )}
      {pct >= 80 && (
        <p role="alert">{pct >= 95 ? '已達限制，暫停新增資源與派送' : '容量即將用完，請預覽可回收項目'}</p>
      )}
      <Details title="分類用量與佇列" data={u} open />
    </article>
  )
}
export function Operations({ base, caps }: PanelProps) {
  const q = useRead<Policy>(base, '/retention', caps.manage)
  const [preview, set] = useState<Preview>()
  const [job, start] = useState('')
  const [action, filter] = useState('')
  const audit = useList<unknown>(base, '/audit' + (action ? '?action=' + enc(action) : ''), caps.manage)
  const a = useAction(base)
  if (!caps.manage) return <p>沒有儲存管理權限</p>
  const policy = q.data
  return (
    <>
      <h2>儲存與清理</h2>
      <div className="split">
        <Capacity base={base} />
        <div className="stack">
          {a.status}
          {q.error ? (
            <Failure error={q.error} />
          ) : (
            policy && (
              <form
                key={policy.revision}
                onSubmit={(e) => {
                  e.preventDefault()
                  const fields = Object.fromEntries(
                    [...new FormData(e.currentTarget)].map(([k, v]) => [
                      k,
                      typeof policy[k] === 'number' ? Number(v) : v,
                    ]),
                  )
                  void a.act(async () => {
                    await write(base + '/retention', { ...fields, expectedRevision: policy.revision }, 'PUT')
                    set(undefined)
                    return '已儲存保留政策'
                  })
                }}
              >
                <fieldset disabled={a.pending}>
                  <h3>保留政策 · r{policy.revision}</h3>
                  <div className="row">
                    {Object.entries(policy)
                      .filter(
                        ([k, v]) =>
                          !['id', 'revision', 'expectedRevision'].includes(k) &&
                          ['number', 'string'].includes(typeof v),
                      )
                      .map(([k, v]) => (
                        <label key={k}>
                          {labels[k] || k}
                          <input
                            required
                            name={k}
                            type={typeof v === 'number' ? 'number' : 'text'}
                            min={0}
                            defaultValue={v}
                          />
                        </label>
                      ))}
                  </div>
                  <button>儲存保留政策</button>
                  <button
                    type="button"
                    onClick={() =>
                      a.act(async () => {
                        set(await write<Preview>(base + '/cleanup/preview', { expectedRevision: policy.revision }))
                        return '預覽有效 10 分鐘'
                      })
                    }
                  >
                    預覽清理
                  </button>
                  {preview && (
                    <>
                      <h3>可回收 {size(preview.reclaimableBytes)}</h3>
                      <Details open title="預定清理" data={preview.included} />
                      <Details title="保護項目與排除原因" data={preview.excluded} />
                      <button
                        type="button"
                        onClick={() => {
                          if (confirm('確定清除此預覽中的副本？'))
                            void a.act(async () => {
                              const res = await write<{ id?: string; operationId?: string; cleanupId?: string }>(
                                base + '/cleanup/execute',
                                { previewId: preview.previewId, expectedRevision: policy.revision },
                              )
                              start(res.cleanupId || res.id || res.operationId || '')
                              set(undefined)
                              return '已送出清理'
                            })
                        }}
                      >
                        確認執行清理
                      </button>
                    </>
                  )}
                </fieldset>
              </form>
            )
          )}
          {job && <Job base={base} id={job} />}
        </div>
      </div>
      <article>
        <h3>稽核紀錄</h3>
        <form
          className="row"
          onSubmit={(e) => {
            e.preventDefault()
            filter(String(new FormData(e.currentTarget).get('action')))
          }}
        >
          <label>
            動作
            <input name="action" />
          </label>
          <button>查詢</button>
        </form>
        {audit.error ? (
          <Failure error={audit.error} />
        ) : (
          <Details
            open
            title="查詢結果"
            data={audit.data?.filter((entry) => JSON.stringify(entry).includes(action))}
          />
        )}
      </article>
      {caps.platform && <Platform />}
    </>
  )
}
function Job({ base, id }: { base: string; id: string }) {
  const q = useRead<unknown>(base, '/cleanup/' + enc(id), true, 5000)
  return q.error ? <Failure error={q.error} /> : <Details open title="清理進度" data={q.data} />
}
function PlatformUsage({ base }: { base: string }) {
  const q = useList<Usage & { workspaceId: string }>(base, '/usage', true, 15000)
  if (q.error) return <Failure error={q.error} />
  return q.data?.map((u) => (
    <Details key={u.workspaceId} title={u.workspaceId + ' · 已使用 ' + size(u.usedBytes)} data={u} />
  ))
}

function Platform() {
  const base = '/platform/plugins'
  const q = useList<Runner>(base, '/runners', true, 15000)
  const a = useAction(base)
  return (
    <>
      <h2>平台總覽</h2>
      <PlatformUsage base={base} />
      <article>
        <h3>Runner</h3>
        {a.status}
        <form
          className="row"
          onSubmit={(e) => {
            e.preventDefault()
            const data = Object.fromEntries(new FormData(e.currentTarget))
            void a.act(async () => {
              const res = await write<{ id: string }>(base + '/runners', {
                ...data,
                capacity: Number(data.capacity),
              })
              return '已註冊 ' + res.id
            })
          }}
        >
          {['name', 'platform', 'poolId', 'capacity', 'fingerprint'].map((k, i) => (
            <label key={k}>
              {['名稱', '平台', '池 ID', '容量', '憑證指紋（sha256:…）'][i]}
              <input name={k} type={i === 3 ? 'number' : 'text'} min={1} required />
            </label>
          ))}
          <button disabled={a.pending}>註冊 Runner</button>
        </form>
        {q.error ? (
          <Failure error={q.error} />
        ) : (
          q.data?.map((r) => (
            <div key={r.id} className="row">
              <Details title={r.name + ' · ' + r.status} data={r} />
              <button
                disabled={a.pending}
                onClick={() => a.act(() => changeState(base + '/runners/' + enc(r.id) + '/drain', r.revision))}
              >
                排空
              </button>
            </div>
          ))
        )}
      </article>
    </>
  )
}
