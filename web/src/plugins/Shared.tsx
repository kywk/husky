import { useQueryClient } from '@tanstack/react-query'
import {
  ClipboardList, CodeXml, FileText, Link2, Mail, Package, Search, ShieldCheck, X, Zap, type LucideIcon,
} from 'lucide-react'
import { useRef, useState, type FormEvent, type ReactNode } from 'react'
import { ApiError, isUnavailable } from '../api'
import { Dialog } from '../ui'
import { enc, key, useList, useRead, write, type Run, type Schema, type Values, type Version } from './api'
import { categoryOf, effectiveValue, type Tone } from './flowModel'
import { explain, explainCode } from './messages'
import { states } from './Summary'
import { live, t } from '../i18n'

const icons: Record<Tone | 'bolt', LucideIcon> = {
  scan: ShieldCheck, doc: FileText, mail: Mail, images: Package, library: ClipboardList, link: Link2, code: CodeXml, bolt: Zap,
}

export function Tile({ category, bolt }: { category?: string; bolt?: boolean }) {
  const tone = bolt ? 'bolt' : categoryOf(category).tone
  const Icon = icons[tone]
  return <span className={'tile ' + tone} aria-hidden="true"><Icon size={20} strokeWidth={1.8} /></span>
}

type PillTone = 'ok' | 'warn' | 'bad'
const pillTones = { ok: 'success', warn: 'warning', bad: 'danger' }
export function Pill({ tone, children }: { tone?: PillTone; children: ReactNode }) {
  return <span className="ds-status" data-tone={tone && pillTones[tone]}>{children}</span>
}

export function runTone(execution?: string, check?: string): PillTone | undefined {
  if (execution === 'succeeded') return check === 'advisory' ? 'warn' : 'ok'
  if (['failed', 'timed_out'].includes(execution ?? '')) return 'bad'
  return execution === 'unknown' ? 'warn' : undefined
}

/** page：工作區層級的外掛頁沒有其他頁面標題，改用 h1。看板內頁的 h1 在頂列。 */
export function Heading({ title, page, note, children }: { title: string; page?: boolean; note?: ReactNode; children?: ReactNode }) {
  const Title = page ? 'h1' : 'h2'
  return <div className="ds-head">
    <Title className="ds-title">{title}</Title>
    {children ? <div className="ds-actions">{children}</div> : null}
    {note ? <p className="ds-lead">{note}</p> : null}
  </div>
}

export function SearchBox({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
  return <div className="search">
    <Search size={17} aria-hidden="true" />
    <input type="search" aria-label={label} placeholder={label} value={value} onChange={(e) => onChange(e.target.value)} />
  </div>
}

export function Table({ label, columns, children }: { label: string; columns: string[]; children: ReactNode }) {
  return <div className="table" role="region" aria-label={label} tabIndex={0}>
    <table>
      <thead><tr>{columns.map((name, i) => <th scope="col" key={i}>{name || <span className="sr">{t('common.actions')}</span>}</th>)}</tr></thead>
      <tbody>{children}</tbody>
    </table>
  </div>
}

export const shortId = (id = '') => id.slice(0, 8)
export function bytes(n?: number) {
  if (n === undefined || !Number.isFinite(n)) return '—'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let unit = 0
  while (n >= 1024 && unit < units.length - 1) {
    n /= 1024
    unit++
  }
  return `${unit && n < 100 ? Number(n.toFixed(1)) : Math.round(n)} ${units[unit]}`
}

export function Details({ data, title = t('flows.details'), open = false }: { data: unknown; title?: string; open?: boolean }) {
  return <details className="raw" open={open}>
    <summary>{title}</summary>
    <pre>{JSON.stringify(data, null, 2)}</pre>
  </details>
}

export function useAction(base: string) {
  const client = useQueryClient()
  const [pending, set] = useState(false)
  const [error, fail] = useState<unknown>()
  const [note, notify] = useState<ReactNode>()
  const busy = useRef(false)
  /** 回傳 null 代表使用者取消，不顯示結果。 */
  async function act(task: () => Promise<ReactNode>) {
    if (busy.current) return false
    busy.current = true
    set(true)
    fail(undefined)
    notify(null)
    try {
      const result = await task()
      notify(result === undefined ? live(() => t('flows.done')) : result)
      if (result !== null) await client.invalidateQueries({ queryKey: key(base) })
      return result !== null
    } catch (e) {
      fail(e)
      if (isUnavailable(e)) void client.invalidateQueries({ queryKey: key(base) })
      return false
    } finally {
      busy.current = false
      set(false)
    }
  }
  function clear() {
    fail(undefined)
    notify(null)
  }
  const dismiss = <button type="button" className="plain dismiss" aria-label={t('flows.dismissMessage')} onClick={clear}><X size={16} aria-hidden="true" /></button>
  const status = error ? <div className="message bad" role="alert">
    <div>
      {explain(error)}
      {error instanceof ApiError && error.details != null ? <Details title={t('flows.errorLocation')} data={error.details} /> : null}
    </div>
    {dismiss}
  </div> : note ? <div className="message ok" role="status"><div>{note}</div>{dismiss}</div>
    : pending ? <div className="message" role="status">{t('flows.processing')}</div> : null
  return { pending, error, status, act, clear }
}

interface Question {
  title: string
  text?: ReactNode
  ok?: string
  fields?: { name: string; label: string }[]
}
/** 以對話框詢問原因或確認。取消時得到 undefined。 */
export function useAsk() {
  const [question, set] = useState<Question & { resolve: (v?: Record<string, string>) => void }>()
  const ask = (q: Question) => new Promise<Record<string, string> | undefined>((resolve) => set({ ...q, resolve }))
  const dialog = question ? <Dialog title={question.title} onClose={() => {
    question.resolve(undefined)
    set(undefined)
  }}>
    <form onSubmit={(e) => {
      e.preventDefault()
      e.stopPropagation()
      question.resolve(Object.fromEntries([...new FormData(e.currentTarget)].map(([k, v]) => [k, String(v).trim()])))
      closeDialog(e)
    }}>
      {question.text ? <p>{question.text}</p> : null}
      {question.fields?.map(({ name, label }) => <label key={name}>{label}
        <input name={name} required pattern=".*\S.*" autoComplete="off" />
      </label>)}
      <footer>
        <button type="button" onClick={closeDialog}>{t('common.cancel')}</button>
        <button className="primary">{question.ok ?? t('flows.confirm')}</button>
      </footer>
    </form>
  </Dialog> : null
  return { ask, dialog }
}
export function closeDialog(e: { currentTarget: Element } | FormEvent<HTMLFormElement>) {
  e.currentTarget.closest('dialog')?.close()
}

/** 需要具名原因的狀態變更。 */
export async function changeState(
  ask: ReturnType<typeof useAsk>['ask'], title: string, path: string, revision: number, extra = {},
) {
  const answer = await ask({ title, fields: [{ name: 'reason', label: t('flows.reason') }] })
  if (!answer) return null
  await write(path, { expectedRevision: revision, reason: answer.reason, ...extra }, path.endsWith('/lock') ? 'PUT' : 'POST')
  return live(() => t('flows.done'))
}

export function ParameterInput({ name, parameter: p, value, disabled, optional, onChange }: {
  name: string
  parameter: Schema['parameters'][string]
  value: Values[string] | undefined
  disabled?: boolean
  optional?: boolean
  onChange: (v: Values[string]) => void
}) {
  const label = p.label || name
  if (p.type === 'select' || p.type === 'boolean') {
    const options = p.type === 'boolean' ? ['true', 'false'] : (p.choices ?? [])
    return <select aria-label={label} disabled={disabled} value={String(value ?? '')}
      onChange={(e) => onChange(p.type === 'boolean' ? e.target.value === 'true' : e.target.value)}>
      {value === undefined ? <option value="" disabled>{t('common.selectOption')}</option> : null}
      {options.map((x) => <option key={x} value={x}>{p.type === 'boolean' ? (x === 'true' ? t('flows.yes') : t('flows.no')) : x}</option>)}
    </select>
  }
  const number = p.type === 'integer'
  return <input aria-label={label} disabled={disabled} type={number ? 'number' : 'text'} step={number ? 1 : undefined}
    min={p.min} max={p.max} required={number && !optional} value={String(value ?? '')}
    onChange={(e) => onChange(number && e.target.value !== '' ? Number(e.target.value) : e.target.value)} />
}

export const shown = (value: Values[string] | undefined) =>
  value === undefined || value === '' ? t('flows.notSet') : value === true ? t('flows.yes') : value === false ? t('flows.no') : String(value)

export function Fields({ schema, values, change, defaults = {}, preview = false }: {
  schema?: Schema
  values: Values
  change: (v: Values) => void
  defaults?: Values
  preview?: boolean
}) {
  return <>{Object.entries(schema?.parameters ?? {}).map(([k, p]) => {
    const own = Object.hasOwn(values, k)
    const locked = !preview && !p.overridable
    const fallback = Object.hasOwn(defaults, k) ? t('flows.boardDefaultValue', { value: shown(defaults[k]) }) : t('flows.templateDefaultValue', { value: shown(p.default) })
    return <div className="field" key={k}>
      <label>{p.label || k}
        <ParameterInput name={k} parameter={p} disabled={locked} value={effectiveValue(schema, k, values, defaults)}
          onChange={(v) => change({ ...values, [k]: v })} />
      </label>
      {preview ? null : <div className="row">
        <small>{locked ? t('flows.lockedByTemplate') : fallback}</small>
        {own && !locked ? <button type="button" className="plain" aria-label={t('flows.restoreValue', { name: p.label || k })} onClick={() => {
          const next = { ...values }
          delete next[k]
          change(next)
        }}>{t('flows.restore')}</button> : <small>{locked ? '' : t('flows.inherited')}</small>}
      </div>}
    </div>
  })}</>
}

export function checkText(r: { check?: string; score?: number | null; threshold?: number | null }) {
  const verdict = r.check && (states()[r.check] || r.check)
  if (r.score == null) return verdict || '—'
  return t('flows.score', { score: r.score, detail: verdict ? ' · ' + verdict : '', detail2: r.threshold == null ? '' : t('flows.threshold', { threshold: r.threshold }) })
}

export function TestResult({ base, id }: { base: string; id: string }) {
  const q = useRead<Run>(base, '/tests/' + enc(id), true, 5000)
  const versions = useList<Version>(base, '/templates')
  const run = q.data
  return <div className="test-result">
    <strong>{t('flows.isolatedTestRun', { id: shortId(id) })}</strong>{' '}
    {run ? <Pill tone={runTone(run.execution, run.check)}>{states()[run.execution] || run.execution}</Pill> : null}
    {q.error ? <p>{explain(q.error)}</p> : null}
    <ul>{run?.steps?.map((s) => <li key={s.id}>
      <span>{versions.data?.find((v) => v.versionId === s.versionId)?.displayName ?? t('flows.draftComponent')}</span>
      <Pill tone={runTone(s.execution, s.check)}>{states()[s.execution] || s.execution}</Pill>
      <small>{checkText(s)}{s.reason ? ' · ' + (explainCode(s.reason) ?? s.reason) : ''}</small>
    </li>)}</ul>
    {run ? <Details title={t('flows.rawTestRunData')} data={run} /> : null}
  </div>
}

export function Failure({ error }: { error: Error | null }) {
  return error ? <p className="message bad" role="alert">{explain(error)}</p> : null
}
