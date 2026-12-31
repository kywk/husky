import { AlertCircle, ArrowUpRight, CircleCheck, RotateCw, X } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { isUnavailable } from './api'
import type { BoardList, DeploymentStatus, MergeStepStatus, Pipeline, RunStatus } from './contracts'
import { useLocale } from './i18n'
import type { Locale } from './i18n'
import { common } from './i18n/common'
import { shell as t } from './i18n/shell'

export type Tone = 'neutral' | 'info' | 'success' | 'warning' | 'danger'
type Status = [text: string, tone: Tone]

export const runStatuses = (): Record<RunStatus, Status> => ({
  queued: [t.waitingToBuild, 'info'],
  merging: [t.building, 'info'],
  blocked: [t.buildBlocked, 'danger'],
  deploying: [common.deploying, 'info'],
  awaiting_reconciliation: [t.deploymentUnverified, 'warning'],
  ref_sync_pending: [t.deployedBranchSyncPending, 'warning'],
  succeeded: [common.deployed, 'success'],
  failed: [t.runFailed, 'danger'],
  superseded: [t.superseded, 'neutral'],
})

export const stepStatuses = (): Record<MergeStepStatus, Status> => ({
  pending: [t.notProcessed, 'neutral'],
  merged: [t.merged, 'success'],
  conflict: [t.mergeConflict, 'danger'],
  missing_branch: [t.branchDeleted, 'danger'],
  failed: [t.mergeFailed, 'danger'],
})

export const deploymentStatuses = (): Record<DeploymentStatus, Status> => ({
  pending: [t.waitingToDeploy, 'info'],
  deploying: [common.deploying, 'info'],
  succeeded: [common.deployed, 'success'],
  ci_failed: [t.ciFailed, 'danger'],
  deployment_failed: [common.deploymentFailed, 'danger'],
  unknown: [t.deploymentResultUnverified, 'warning'],
})

export function Badge({ children, tone = 'neutral' }: { children: ReactNode; tone?: Tone }) {
  return <span className="badge ds-status" data-tone={tone === 'neutral' ? undefined : tone}>{children}</span>
}

export function HotfixBadge() {
  return <Badge tone="warning">Hotfix</Badge>
}

export function StatusBadge({ value }: { value?: Status }) {
  return <Badge tone={value?.[1]}>{value?.[0] ?? t.statusUnidentified}</Badge>
}

export function listName(list: Pick<BoardList, 'kind' | 'releaseKey'>) {
  if (list.kind === 'release') return `release/${list.releaseKey}`
  return list.kind === 'local' ? 'local' : list.kind.toUpperCase()
}

const formats = (locale: Locale) => ({
  dateTime: new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }),
  shortTime: new Intl.DateTimeFormat(locale, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }),
})
const timeFormats: Record<Locale, ReturnType<typeof formats>> = { 'zh-TW': formats('zh-TW'), en: formats('en') }

export function Time({ value, short = false }: { value?: string; short?: boolean }) {
  const locale = useLocale()
  if (!value || !Number.isFinite(Date.parse(value)) || value.startsWith('0001-')) return <>—</>
  const date = new Date(value)
  const { dateTime, shortTime } = timeFormats[locale]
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

export function Loading({ label = common.loading }: { label?: string }) {
  return <div className="loading" aria-busy="true">{label}</div>
}

export function LoadError({ error, retry }: { error: Error; retry?: () => void }) {
  const unavailable = isUnavailable(error)
  return <Notice tone="danger">
    <p>{unavailable ? t.thisItemDoesntExistOr : error.message}</p>
    {retry ? <button className="button" type="button" onClick={retry}><RotateCw size={15} aria-hidden="true" />{common.reload}</button> : null}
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
      <button className="icon-button" type="button" aria-label={common.close} disabled={busy}
        onClick={dismiss}><X size={19} aria-hidden="true" /></button>
    </div>
    {children}
  </dialog>
}
