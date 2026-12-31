import { useRef } from 'react'
import type { ComponentType, KeyboardEvent, ReactNode } from 'react'

interface Tab<T extends string> {
  id: T
  title: string
  Icon: ComponentType<{ size?: number; 'aria-hidden'?: 'true' }>
}

/**
 * 原地切換的分頁。面板已載入時設 follow，方向鍵移到哪一頁就顯示哪一頁；
 * 開啟面板才讀取資料時省略，由使用者按 Enter 或空白鍵開啟。
 */
export function TabList<T extends string>({ uid, label, tabs, active, onSelect, follow, end, className }: {
  uid: string
  label: string
  tabs: readonly Tab<T>[]
  active: T
  onSelect: (id: T) => void
  follow?: boolean
  /** 同列尾端的連結，不屬於分頁。 */
  end?: ReactNode
  className?: string
}) {
  const list = useRef<HTMLDivElement>(null)
  const nativeFocus = typeof HTMLElement !== 'undefined' && Object.hasOwn(HTMLElement.prototype, 'focusGroup')

  function moveFocus(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    if (nativeFocus) return
    const count = tabs.length
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? count - 1
      : event.key === 'ArrowLeft' ? (index + count - 1) % count
      : event.key === 'ArrowRight' ? (index + 1) % count : undefined
    if (next === undefined) return
    event.preventDefault()
    list.current?.querySelectorAll('button')[next]?.focus()
  }

  return <div className={`ds-tabs${className ? ` ${className}` : ''}`}>
    <div className="tab-scroll" role="tablist" aria-label={label} ref={list}
      {...(nativeFocus ? { focusgroup: 'tablist nomemory' } : {})}>
      {tabs.map(({ id, title, Icon }, index) => <button key={id} id={`${uid}-${id}-tab`} className="ds-tab" type="button" role="tab"
        aria-controls={`${uid}-${id}-panel`} aria-selected={id === active}
        tabIndex={nativeFocus ? undefined : id === active ? 0 : -1}
        {...(nativeFocus && id === active ? { focusgroupstart: '' } : {})}
        onClick={() => onSelect(id)} onFocus={() => { if (follow && id !== active) onSelect(id) }}
        onKeyDown={(event) => moveFocus(event, index)}>
        <Icon size={16} aria-hidden="true" />{title}
      </button>)}
    </div>
    {end}
  </div>
}

/** 未選取的面板只隱藏、不卸載，未送出的輸入會保留。 */
export function TabPanel({ uid, id, active, className, children }: {
  uid: string
  id: string
  active: string
  className?: string
  children: ReactNode
}) {
  return <div id={`${uid}-${id}-panel`} role="tabpanel" aria-labelledby={`${uid}-${id}-tab`} className={className}
    hidden={active !== id} tabIndex={active === id ? 0 : undefined}>{children}</div>
}
