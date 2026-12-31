import { RotateCw } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties, ReactNode, Ref } from 'react'
import type { Column, Service } from './controlCenterContracts'
import { Notice, Time } from './ui'
import './control-center.css'
import { labels, t } from './i18n'

const roleLabels = () => labels('overview.roleLabels')

const staleAfter = 5 * 60_000

export function SnapshotTime({ asOf, reloadLabel }: { asOf: string; reloadLabel: string }) {
  const [staleSnapshot, setStaleSnapshot] = useState<string>()
  useEffect(() => {
    // 瀏覽器時鐘落後伺服器時，改由收到資料的時間起算。
    const deadline = Math.min(Date.parse(asOf) || Infinity, Date.now()) + staleAfter
    let timer: number
    const check = () => {
      window.clearTimeout(timer)
      const remaining = deadline - Date.now()
      if (remaining < 0) setStaleSnapshot(asOf)
      else timer = window.setTimeout(check, remaining + 1)
    }
    check()
    // 裝置休眠或背景分頁會延後計時器，回到分頁時再核對一次。
    document.addEventListener('visibilitychange', check)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', check)
    }
  }, [asOf])

  return <div className="cc-asof" aria-live="polite">
    <p>{t('overview.dataAsOf')}<Time value={asOf} /></p>
    {staleSnapshot === asOf ? <Notice tone="warning">
      {t('overview.thisDataIsMoreThan', { reloadLabel })}
    </Notice> : null}
  </div>
}

export function MatrixTable({ label, variant, rowLabel, columns, children }: {
  label: string
  variant: 'overview' | 'progress'
  rowLabel: string
  columns: Column[]
  children: ReactNode
}) {
  const viewport = useRef<HTMLDivElement>(null)
  const table = useRef<HTMLTableElement>(null)
  const [overflow, setOverflow] = useState(false)
  useLayoutEffect(() => {
    const frame = viewport.current!
    const measure = () => setOverflow(frame.scrollWidth > frame.clientWidth)
    const resize = new ResizeObserver(measure)
    resize.observe(frame)
    resize.observe(table.current!)
    measure()
    return () => resize.disconnect()
  }, [])

  return <>
    {overflow ? <div className="cc-jump">
      <label>{t('overview.goToEnvironment')}
        <select value="" onChange={(event) => {
          const heading = table.current?.tHead?.rows[0].cells[event.target.selectedIndex]
          heading?.focus({ preventScroll: true })
          heading?.scrollIntoView({ inline: 'start', block: 'nearest' })
        }}>
          <option value="" disabled>{t('overview.selectEnvironment')}</option>
          {columns.map((column) => <option key={column.id} value={column.id}>
            {column.label}{column.kind === 'target' ? ` · ${column.targetId}` : ''}
          </option>)}
        </select>
      </label>
    </div> : null}
    <div className="cc-scroll" role="region" aria-label={label} tabIndex={0} ref={viewport}
      onKeyDown={event => {
        // 原生方向鍵的捲動動畫可能在「前往環境」之後才完成，覆蓋新的位置。
        if (!overflow || event.target !== event.currentTarget || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
        if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
        event.preventDefault()
        event.currentTarget.scrollBy({ left: event.key === 'ArrowLeft' ? -40 : 40, behavior: 'instant' })
      }}>
      <table className={`cc-table cc-table-${variant}`}
        ref={table}
        style={{ '--cc-column-count': columns.length } as CSSProperties}>
        <thead><tr>
          <th scope="col">{rowLabel}</th>
          {columns.map((column) => <th key={column.id} scope="col" tabIndex={-1} data-kind={column.kind}>
            <span className="cc-column-label" data-role={column.role}>{column.label}</span>
            {column.kind === 'local' ? <small>{t('overview.localDevelopment')}</small>
              : column.role ? <small>{roleLabels()[column.role]}</small>
              : column.environment && column.environment !== column.label ? <small>{column.environment}</small> : null}
          </th>)}
        </tr></thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  </>
}

export function MatrixRefresh({ children, busy, onClick, ref }: {
  children: ReactNode
  busy: boolean
  onClick: () => void
  ref?: Ref<HTMLButtonElement>
}) {
  return <button ref={ref} className="button cc-control" type="button" aria-disabled={busy} data-busy={busy || undefined}
    onClick={() => { if (!busy) onClick() }}>
    <RotateCw size={15} aria-hidden="true" />{children}
  </button>
}

export function MatrixPagination({ shown, total, noun, hasNext, busy, onNext }: {
  shown: number
  total: number
  noun: string
  hasNext: boolean
  busy: boolean
  onNext: () => void
}) {
  return <div className="cc-pagination">
    <span role="status">{t('overview.showingOf', { shown, total, noun })}</span>
    <button className="button cc-control" type="button" aria-disabled={!hasNext || busy}
      onClick={() => { if (hasNext && !busy) onNext() }}>
      {busy ? t('common.loading2') : hasNext ? t('overview.loadMore', { noun }) : t('overview.allLoaded')}
    </button>
  </div>
}

export function serviceName({ name, repository }: Service) {
  return name || repository.path?.split('/').at(-1) || repository.projectId || t('common.serviceBoard')
}
