import { AlertCircle, ArrowUpRight, CircleCheck, RotateCw, X } from 'lucide-react'
import { useEffect, useId, useRef } from 'react'
import type { ReactNode } from 'react'
import { isUnavailable } from './api'
import type { BoardList, DeploymentStatus, MergeStepStatus, Pipeline, RunStatus } from './contracts'

type Tone = 'neutral' | 'info' | 'success' | 'warning' | 'danger'
type Status = [text: string, tone: Tone]

export const runStatuses: Record<RunStatus, Status> = {
  queued: ['待組版', 'info'],
  merging: ['組版中', 'info'],
  blocked: ['組版阻塞', 'danger'],
  deploying: ['部署中', 'info'],
  awaiting_reconciliation: ['部署待核對', 'warning'],
  ref_sync_pending: ['已部署，分支待同步', 'warning'],
  succeeded: ['部署成功', 'success'],
  failed: ['執行失敗', 'danger'],
  superseded: ['已取代', 'neutral'],
}

export const stepStatuses: Record<MergeStepStatus, Status> = {
  pending: ['尚未處理', 'neutral'],
  merged: ['已合入', 'success'],
  conflict: ['合併衝突', 'danger'],
  missing_branch: ['分支已刪除', 'danger'],
  failed: ['合併失敗', 'danger'],
}

export const deploymentStatuses: Record<DeploymentStatus, Status> = {
  pending: ['待部署', 'info'],
  deploying: ['部署中', 'info'],
  succeeded: ['部署成功', 'success'],
  ci_failed: ['CI 失敗', 'danger'],
  deployment_failed: ['部署失敗', 'danger'],
  unknown: ['部署結果待核對', 'warning'],
}

export function Badge({ children, tone = 'neutral' }: { children: ReactNode; tone?: Tone }) {
  return <span className={`badge badge-${tone}`}><span className="badge-dot" aria-hidden="true" />{children}</span>
}

export function HotfixBadge() {
  return <Badge tone="warning">Hotfix</Badge>
}

export function StatusBadge({ value }: { value?: Status }) {
  return <Badge tone={value?.[1]}>{value?.[0] ?? '狀態待辨識'}</Badge>
}

export function listName(list: Pick<BoardList, 'kind' | 'releaseKey'>) {
  if (list.kind === 'release') return `release/${list.releaseKey}`
  return list.kind === 'local' ? 'local' : list.kind.toUpperCase()
}

const dateTime = new Intl.DateTimeFormat('zh-TW', { dateStyle: 'medium', timeStyle: 'short' })

const shortTime = new Intl.DateTimeFormat('zh-TW', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })

export function Time({ value, short = false }: { value?: string; short?: boolean }) {
  if (!value || !Number.isFinite(Date.parse(value)) || value.startsWith('0001-')) return <>—</>
  const date = new Date(value)
  return short ? <time dateTime={value} title={dateTime.format(date)}>{shortTime.format(date)}</time>
    : <time dateTime={value}>{dateTime.format(date)}</time>
}

export function Sha({ value, full = false }: { value?: string; full?: boolean }) {
  return value ? <code title={value}>{full ? value : value.slice(0, 12)}</code> : <>—</>
}

export function PipelineLink({ pipeline }: { pipeline?: Pipeline }) {
  if (!pipeline?.id) return <>—</>
  let url: URL | undefined
  try {
    url = new URL(pipeline.url)
  } catch {
    // 不完整的外部連結仍可顯示 pipeline ID。
  }
  return url && ['https:', 'http:'].includes(url.protocol)
    ? <a className="inline-link" href={url.href} target="_blank" rel="noreferrer">
        Pipeline #{pipeline.id}<ArrowUpRight size={14} aria-hidden="true" />
      </a>
    : <>Pipeline #{pipeline.id}</>
}

export function Notice({ children, tone = 'neutral' }: { children: ReactNode; tone?: Tone }) {
  return <div className={`notice notice-${tone}`} role={tone === 'danger' ? 'alert' : undefined}>
    {tone === 'danger' || tone === 'warning' ? <AlertCircle size={18} aria-hidden="true" /> : null}
    {tone === 'success' ? <CircleCheck size={18} aria-hidden="true" /> : null}
    <div>{children}</div>
  </div>
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return <section className="empty">
    <h2>{title}</h2>
    {children ? <div className="muted">{children}</div> : null}
  </section>
}

export function Loading({ label = '讀取中…' }: { label?: string }) {
  return <div className="loading" aria-busy="true">{label}</div>
}

export function LoadError({ error, retry }: { error: Error; retry?: () => void }) {
  const unavailable = isUnavailable(error)
  return <Notice tone="danger">
    <p>{unavailable ? '找不到此資料，或你的身分無法存取。' : error.message}</p>
    {retry ? <button className="button" type="button" onClick={retry}><RotateCw size={15} aria-hidden="true" />重新載入</button> : null}
  </Notice>
}

export function Dialog({ title, children, busy, onClose }: {
  title: string
  children: ReactNode
  busy?: boolean
  onClose: () => void
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  const opener = useRef<HTMLElement | null>(null)
  const pressedOutside = useRef(false)

  function onBackdrop(event: React.MouseEvent<HTMLDialogElement>) {
    if (event.target !== event.currentTarget) return false
    const rect = event.currentTarget.getBoundingClientRect()
    return event.clientX < rect.left || event.clientX >= rect.right ||
      event.clientY < rect.top || event.clientY >= rect.bottom
  }

  useEffect(() => {
    const dialog = ref.current
    if (!dialog || dialog.open) return
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    dialog.showModal()
  }, [])

  return <dialog
    ref={ref}
    aria-labelledby={titleId}
    onPointerDown={(event) => { pressedOutside.current = !busy && onBackdrop(event) }}
    onClick={(event) => {
      if (!busy && pressedOutside.current && onBackdrop(event)) event.currentTarget.close()
      pressedOutside.current = false
    }}
    onClose={() => {
      opener.current?.focus({ preventScroll: true })
      onClose()
    }}
    onCancel={(event) => { if (busy) event.preventDefault() }}
  >
    <div className="dialog-header">
      <h1 id={titleId}>{title}</h1>
      <button className="icon-button" type="button" aria-label="關閉" disabled={busy}
        onClick={() => ref.current?.close()}><X size={19} aria-hidden="true" /></button>
    </div>
    {children}
  </dialog>
}
