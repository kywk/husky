import { shortName } from './displayText'
import { useId, useRef } from 'react'
import type { KeyboardEvent, ReactNode } from 'react'
import { board as t } from './i18n/board'

interface LineTab {
  id: string
  name: string
}

export function DeploymentLineTabs({ lines, active, onSelect, tools, children }: {
  lines: LineTab[]
  active: string
  onSelect: (id: string) => void
  tools?: ReactNode
  children: ReactNode
}) {
  const id = useId()
  const buttons = useRef(new Map<string, HTMLButtonElement>())

  function navigate(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    const nextIndex = {
      ArrowLeft: (index + lines.length - 1) % lines.length,
      ArrowRight: (index + 1) % lines.length,
      Home: 0,
      End: lines.length - 1,
    }[event.key]
    if (nextIndex === undefined) return
    event.preventDefault()
    const next = lines[nextIndex].id
    onSelect(next)
    buttons.current.get(next)?.focus()
  }

  return <>
    <div className="ds-toolbar"><div className="line-tabs"><div className={lines.length > 1 ? 'ds-switch' : 'line-scope'} role="tablist" aria-label={t.releaseLines}>
      {lines.map((line, index) => <button
        key={line.id}
        ref={(node) => {
          if (node) buttons.current.set(line.id, node)
          else buttons.current.delete(line.id)
        }}
        className="ds-option"
        type="button"
        role="tab"
        id={`${id}-line-${line.id}`}
        aria-selected={line.id === active}
        aria-controls={`${id}-panel-${line.id}`}
        tabIndex={line.id === active ? 0 : -1}
        onClick={() => onSelect(line.id)}
        onKeyDown={(event) => navigate(event, index)}
        title={line.name}
        aria-label={line.name}
      >{shortName(line.name)}</button>)}
    </div></div>{tools}</div>
    {lines.map((line) => <div
      key={line.id}
      role="tabpanel"
      id={`${id}-panel-${line.id}`}
      aria-labelledby={`${id}-line-${line.id}`}
      hidden={line.id !== active}
    >{line.id === active ? children : null}</div>)}
  </>
}
