import { useState } from 'react'
import { enc, useList, write, type PanelProps } from './api'
import { changeState, Details, Failure, useAction } from './Shared'
interface Asset {
  id: string
  alias: string
  status: string
  revision: number
  name: string
  reference: string
  digest: string
  locked: boolean
  actions: string[]
  versionIds: string[]
  destinations: string[]
}
export interface Runner {
  id: string
  name: string
  poolId: string
  status: string
  revision: number
  capacity: number
  concurrency: number
}
const split = (v: FormDataEntryValue | null) =>
  String(v ?? '')
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)
export function Assets({ base, section, caps }: PanelProps) {
  const images = section === 'images'
  const path = '/' + section
  const list = useList<Asset>(base, path, caps.manage || (images && caps.develop))
  const versions = useList<{ versionId: string; displayName: string; version: string }>(
    base,
    '/templates',
    !images && caps.manage,
  )
  const pools = useList<Runner>(base, '/runners', images && caps.manage)
  const [current, set] = useState<Asset>()
  const { act, status, pending } = useAction(base)
  if (!caps.manage && !(images && caps.develop)) return <p>沒有管理權限</p>
  if (list.error) return <Failure error={list.error} />
  return (
    <div className="split">
      <div className="stack">
        <form
          key={current?.id || ''}
          onSubmit={(e) => {
            e.preventDefault()
            const form = e.currentTarget
            const data = new FormData(form)
            void act(async () => {
              const file = data.get('file')
              const body = images
                ? file instanceof File && file.size
                  ? data
                  : {
                      reference: data.get('reference'),
                      pullCredentialId: data.get('pullCredentialId') || undefined,
                    }
                : {
                    alias: data.get('alias'),
                    secretRef: data.get('secretRef'),
                    ...Object.fromEntries(
                      ['actions', 'versionIds', 'destinations'].map((k) => [
                        k,
                        k === 'versionIds' ? data.getAll(k) : split(data.get(k)),
                      ]),
                    ),
                    expectedRevision: current?.revision ?? 0,
                  }
              const result = await write<{ operationId?: string }>(
                base + path + (current ? '/' + enc(current.id) : ''),
                body,
                current ? 'PUT' : 'POST',
              )
              form.reset()
              set(undefined)
              return result.operationId ? '已送出 ' + result.operationId : '已儲存'
            })
          }}
        >
          <fieldset disabled={pending}>
            {images ? (
              <>
                <h2>匯入映像檔</h2>
                <label>
                  Registry 引用
                  <input name="reference" />
                </label>
                <label>
                  拉取憑證 ID
                  <input name="pullCredentialId" />
                </label>
                <h3>或上傳本機映像</h3>
                <label>
                  名稱
                  <input name="name" />
                </label>
                <input name="file" type="file" aria-label="映像檔" />
              </>
            ) : (
              <>
                <h2>{current ? '輪替憑證' : '新增憑證'}</h2>
                <label>
                  別名
                  <input name="alias" required defaultValue={current?.alias} />
                </label>
                <label>
                  秘密參照（請勿輸入密碼）
                  <input name="secretRef" required autoComplete="off" />
                </label>
                {(['versionIds', 'destinations', 'actions'] as const).map((k, i) =>
                  k === 'versionIds' ? (
                    <label key={k}>
                      允許的元件版本（可複選）
                      <select multiple required name={k} defaultValue={current?.versionIds ?? []}>
                        {!versions.error &&
                          versions.data?.map((v) => (
                            <option key={v.versionId} value={v.versionId}>
                              {v.displayName} · {v.version}
                            </option>
                          ))}
                      </select>
                    </label>
                  ) : (
                    <label key={k}>
                      {['版本 ID', '目的地', '動作'][i]}（逗號分隔）
                      <input name={k} required defaultValue={current?.[k]?.join(',')} />
                    </label>
                  ),
                )}
              </>
            )}
            <button className="primary">{images ? '匯入待審' : '儲存憑證'}</button>
            {current && (
              <button type="button" onClick={() => set(undefined)}>
                取消
              </button>
            )}
          </fieldset>
        </form>
        {status}
        {images && caps.manage && (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              const data = new FormData(e.currentTarget)
              const poolId = data.get('poolId')
              void act(async () => {
                await write(
                  base + '/runner-bindings',
                  {
                    poolId,
                    capacity: Number(data.get('capacity')),
                    concurrency: Number(data.get('concurrency')),
                    expectedRevision: pools.data?.find((p) => p.poolId === poolId)?.revision ?? 0,
                  },
                  'PUT',
                )
                return '已綁定'
              })
            }}
          >
            <fieldset disabled={pending}>
              <h3>Runner 綁定</h3>
              <Failure error={pools.error} />
              <label>
                核准池
                <input required name="poolId" list="pools" />
                <datalist id="pools">
                  {!pools.error &&
                    pools.data?.map((p) => (
                      <option key={p.id} value={p.poolId}>
                        {p.poolId} · {p.name} · {p.status}
                      </option>
                    ))}
                </datalist>
              </label>
              <label>
                容量
                <input name="capacity" required type="number" min="1" />
              </label>
              <label>
                併發上限
                <input name="concurrency" required type="number" min="1" />
              </label>
              <button>儲存綁定</button>
              {!pools.error && <Details title="心跳與相容性" data={pools.data} />}
            </fieldset>
          </form>
        )}
      </div>
      <div className="stack">
        {list.data?.length === 0 && '尚無資料'}
        {list.data?.map((a) => {
          const url = base + path + '/' + enc(a.id)
          return (
            <article key={a.id}>
              <h3>
                {a.alias || a.name || a.reference} · {a.status}
              </h3>
              {a.digest}
              <Details title={images ? '來源、平台、大小與引用' : '允許範圍與輪替時間'} data={a} />
              {caps.manage && (
                <div className="row">
                  {images ? (
                    <>
                      <button
                        disabled={pending || a.status === 'approved'}
                        onClick={() => act(() => changeState(url + '/approve', a.revision))}
                      >
                        核准
                      </button>
                      <button
                        disabled={pending}
                        onClick={() => act(() => changeState(url + '/lock', a.revision, { locked: !a.locked }))}
                      >
                        {a.locked ? '解除鎖定' : '鎖定'}
                      </button>
                    </>
                  ) : (
                    <>
                      <button onClick={() => set(a)}>編輯與輪替</button>
                      <button
                        disabled={pending || a.status === 'revoked'}
                        onClick={() => act(() => changeState(url + '/revoke', a.revision))}
                      >
                        撤銷
                      </button>
                    </>
                  )}
                </div>
              )}
            </article>
          )
        })}
      </div>
    </div>
  )
}
