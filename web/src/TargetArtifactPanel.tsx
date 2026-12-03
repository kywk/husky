import { Download, RadioTower } from 'lucide-react'
import { useId, useRef, useState } from 'react'
import type { KeyboardEvent, ReactNode } from 'react'
import type { BoardSummary } from './contracts'
import { compactId } from './displayText'
import { RunArtifactPanel } from './RunArtifacts'
import { Sha } from './ui'

const panels = ['deployment', 'artifacts'] as const

export function TargetArtifactTabs({ children, artifacts }: { children: ReactNode; artifacts: ReactNode }) {
  const [active, setActive] = useState<(typeof panels)[number]>('deployment')
  const uid = useId()
  const tabs = useRef<HTMLDivElement>(null)
  const nativeFocus = typeof HTMLElement !== 'undefined' && Object.hasOwn(HTMLElement.prototype, 'focusGroup')

  function moveFocus(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    if (nativeFocus) return
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? panels.length - 1
      : event.key === 'ArrowLeft' ? (index + panels.length - 1) % panels.length
      : event.key === 'ArrowRight' ? (index + 1) % panels.length : undefined
    if (next === undefined) return
    event.preventDefault()
    tabs.current?.querySelectorAll('button')[next]?.focus()
  }

  return <>
    <div className="artifact-tabs" role="tablist" aria-label="部署目標" ref={tabs}
      {...(nativeFocus ? { focusgroup: 'tablist nomemory' } : {})}>
      {panels.map((panel, index) => <button key={panel} id={`${uid}-${panel}`} type="button" role="tab"
        aria-selected={panel === active} tabIndex={nativeFocus ? undefined : panel === active ? 0 : -1}
        {...(nativeFocus && panel === active ? { focusgroupstart: '' } : {})}
        onClick={() => setActive(panel)} onKeyDown={(event) => moveFocus(event, index)}>
        {panel === 'deployment' ? <><RadioTower size={16} aria-hidden="true" />部署紀錄</>
          : <><Download size={16} aria-hidden="true" />產物下載</>}
      </button>)}
    </div>
    <div role="tabpanel" aria-labelledby={`${uid}-deployment`} hidden={active !== 'deployment'}
      tabIndex={active === 'deployment' ? 0 : undefined}>{children}</div>
    <div role="tabpanel" aria-labelledby={`${uid}-artifacts`} hidden={active !== 'artifacts'}
      tabIndex={active === 'artifacts' ? 0 : undefined}>{active === 'artifacts' ? artifacts : null}</div>
  </>
}

export type ArtifactRunChoice = { runId: string; label: string; sha?: string; releaseKey?: string }

export function TargetArtifactDownloads({ board, targetId, environment, runs }: {
  board: Pick<BoardSummary, 'id' | 'workspaceId'>
  targetId: string
  environment: string
  runs: (ArtifactRunChoice | undefined)[]
}) {
  const [selection, setSelection] = useState('')
  const options = runs.filter((run, index): run is ArtifactRunChoice => Boolean(run &&
    runs.findIndex((entry) => entry?.runId === run.runId) === index))
  const selected = options.find(({ runId }) => runId === selection) ?? options[0]

  if (!selected) return <p className="muted" role="status">這個環境尚無執行紀錄。</p>
  return <div className="artifact-section">
    <div className="artifact-target-context">
      <label>執行與版本
        <select value={selected.runId} onChange={(event) => setSelection(event.target.value)}>
          {options.map((run) => <option key={run.runId} value={run.runId}>
            {run.label} · {run.releaseKey ? `${run.releaseKey} · ` : ''}組版 #{compactId(run.runId)}
          </option>)}
        </select>
      </label>
      <p className="meta-line"><span>GitLab 環境 <code>{environment}</code></span>
        <span>候選 SHA <Sha value={selected.sha} /></span></p>
    </div>
    <RunArtifactPanel key={selected.runId} board={board} targetId={targetId} runId={selected.runId} />
  </div>
}
