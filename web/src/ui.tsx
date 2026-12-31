import { AlertCircle, ArrowUpRight, CircleCheck, RotateCw, X } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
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
  return <span className="badge ds-status" data-tone={tone === 'neutral' ? undefined : tone}>{children}</span>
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

// 只有純文字成功回饋會自動收起，核准證據與可操作連結留在原處。
function SuccessToast({ message }: { message: string }) {
  const [visible, setVisible] = useState(true)
  useEffect(() => {
    const timer = window.setTimeout(() => setVisible(false), 3000)
    return () => window.clearTimeout(timer)
  }, [])
  return visible ? <div className="notice notice-success success-toast">
    <CircleCheck size={20} aria-hidden="true" />{message}
  </div> : null
}

export function Notice({ children, tone = 'neutral' }: { children: ReactNode; tone?: Tone }) {
  if (tone === 'success' && typeof children === 'string') return <SuccessToast key={children} message={children} />
  return <div className={`notice notice-${tone}`} role={tone === 'danger' ? 'alert' : undefined}>
    {tone === 'danger' || tone === 'warning' ? <AlertCircle size={18} aria-hidden="true" /> : null}
    {tone === 'success' ? <CircleCheck size={18} aria-hidden="true" /> : null}
    <div>{children}</div>
  </div>
}

/** page：整頁只有這段內容時使用，標題即為頁面的 h1。 */
export function Empty({ title, page, children }: { title: string; page?: boolean; children?: ReactNode }) {
  const Title = page ? 'h1' : 'h2'
  return <section className="empty ds-empty">
    <Title>{title}</Title>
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
  const notified = useRef(false)

  function finishClose() {
    if (notified.current) return
    notified.current = true
    opener.current?.focus({ preventScroll: true })
    onClose()
  }

  // 原生 close 事件排在下一輪，可能晚於使用者按 Enter 重開同一張卡片。
  function dismiss() {
    if (busy) return
    ref.current?.close()
    finishClose()
  }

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
      if (pressedOutside.current && onBackdrop(event)) dismiss()
      pressedOutside.current = false
    }}
    onClose={finishClose}
    onCancel={(event) => { event.preventDefault(); dismiss() }}
  >
    <div className="dialog-header">
      <h1 id={titleId}>{title}</h1>
      <button className="icon-button" type="button" aria-label="關閉" disabled={busy}
        onClick={dismiss}><X size={19} aria-hidden="true" /></button>
    </div>
    {children}
  </dialog>
}
