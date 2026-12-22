import { useState, useRef, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { ApiError, isUnavailable } from '../api'
import { key, write, useRead, enc, type Values, type Schema } from './api'

export function Details({
  data,
  title = '詳細資料',
  open = false,
}: {
  data: unknown
  title?: string
  open?: boolean
}) {
  return (
    <details open={open}>
      <summary>{title}</summary>
      <pre>{JSON.stringify(data, null, 2)}</pre>
    </details>
  )
}
export function useAction(base: string) {
  const client = useQueryClient()
  const [pending, set] = useState(false)
  const [error, fail] = useState<unknown>()
  const [note, notify] = useState<ReactNode>()
  const busy = useRef(false)
  async function act(task: () => Promise<ReactNode>) {
    if (busy.current) return
    busy.current = true
    set(true)
    fail(undefined)
    notify(null)
    try {
      const result = await task()
      notify(result ?? '已完成')
      await client.invalidateQueries({ queryKey: key(base) })
    } catch (e) {
      fail(e)
      if (isUnavailable(e)) void client.invalidateQueries({ queryKey: key(base) })
    } finally {
      busy.current = false
      set(false)
    }
  }
  const status = (
    <>
      {pending ? <p role="status">處理中…</p> : null}
      {error instanceof Error ? (
        <div role="alert">
          {error.message}
          {error instanceof ApiError && (
            <>
              {error.code}
              {error.details != null && <Details open title="錯誤位置" data={error.details} />}
            </>
          )}
        </div>
      ) : note ? (
        <div role="status">{note}</div>
      ) : null}
    </>
  )
  return { pending, error, status, act }
}
export function Fields({
  schema,
  values,
  change,
  defaults = {},
  preview = false,
}: {
  schema?: Schema
  values: Values
  change: (v: Values) => void
  defaults?: Values
  preview?: boolean
}) {
  return (
    <>
      {Object.entries(schema?.parameters ?? {}).map(([k, p]) => {
        const own = Object.hasOwn(values, k)
        const current = own ? values[k] : (defaults[k] ?? p.default)
        const set = (v: Values[string]) => change({ ...values, [k]: v })
        const locked = !preview && !p.overridable
        return (
          <div key={k}>
            <label>
              {p.label || k}{' '}
              <small>
                {locked ? '鎖定' : own ? '本次覆寫' : Object.hasOwn(defaults, k) ? '看板預設' : '範本'}
              </small>
              {p.type === 'select' || p.type === 'boolean' ? (
                <select
                  disabled={locked}
                  value={String(current ?? '')}
                  onChange={(e) => set(p.type === 'boolean' ? e.target.value === 'true' : e.target.value)}
                >
                  <option disabled value="">
                    請選擇
                  </option>
                  {(p.type === 'boolean' ? ['true', 'false'] : (p.choices ?? [])).map((x) => (
                    <option key={x}>{x}</option>
                  ))}
                </select>
              ) : (
                <input
                  disabled={locked}
                  type={p.type === 'integer' ? 'number' : 'text'}
                  min={p.min}
                  max={p.max}
                  value={String(current ?? '')}
                  onChange={(e) =>
                    set(p.type === 'integer' && e.target.value !== '' ? Number(e.target.value) : e.target.value)
                  }
                />
              )}
            </label>
            {own && !locked && (
              <button
                onClick={() => {
                  const next = { ...values }
                  delete next[k]
                  change(next)
                }}
              >
                還原
              </button>
            )}
          </div>
        )
      })}
    </>
  )
}
export function TestResult({ base, id }: { base: string; id: string }) {
  const q = useRead<unknown>(base, '/tests/' + enc(id), true, 5000)
  return (
    <>
      {q.error?.message}
      <Details open title={'隔離試跑 · ' + id} data={q.data} />
    </>
  )
}
export function changeState(path: string, revision: number, extra = {}) {
  const reason = prompt('請輸入操作原因')
  if (!reason?.trim()) return Promise.resolve('已取消')
  return write(
    path,
    { expectedRevision: revision, reason, ...extra },
    path.endsWith('/lock') ? 'PUT' : 'POST',
  ).then(() => '已完成')
}
export function Failure({ error }: { error: Error | null }) {
  return error ? <p role="alert">{error.message}</p> : null
}
