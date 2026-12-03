import { Check, ChevronUp, GitBranch, PanelsTopLeft, Plus, Settings, SlidersHorizontal, Workflow } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import type { BoardSummary, Workspace } from './contracts'
import { boardLineSettingsUrl, workspaceUrl } from './routes'

const supportsPopover = typeof HTMLElement !== 'undefined' && 'popover' in HTMLElement.prototype

export function WorkspaceMenu({ workspace, workspaces, settingsBoard, account, onCreate }: {
  workspace: Workspace
  workspaces: Workspace[]
  settingsBoard?: BoardSummary
  account: ReactNode
  onCreate: () => void
}) {
  const id = useId()
  const wrapper = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLElement>(null)
  const [open, setOpen] = useState(false)
  const base = workspaceUrl(workspace.id)

  useEffect(() => {
    if (supportsPopover || !open) return
    function dismiss(event: PointerEvent) {
      if (event.target instanceof Node && !wrapper.current?.contains(event.target)) setOpen(false)
    }
    document.addEventListener('pointerdown', dismiss)
    return () => document.removeEventListener('pointerdown', dismiss)
  }, [open])

  function close() {
    if (supportsPopover) panel.current?.hidePopover()
    else setOpen(false)
    trigger.current?.focus()
  }

  return <div className="workspace-utility" ref={wrapper} onKeyDown={(event) => {
    if (!supportsPopover && open && event.key === 'Escape') {
      event.preventDefault()
      close()
    }
  }} onBlur={(event) => {
    if (!supportsPopover && !event.currentTarget.contains(event.relatedTarget)) setOpen(false)
  }}>
    <button className="utility-trigger" type="button" ref={trigger} aria-controls={id}
      popoverTarget={supportsPopover ? id : undefined} aria-expanded={supportsPopover ? undefined : open}
      onClick={(event) => {
        event.currentTarget.focus()
        if (!supportsPopover) setOpen(!open)
      }}>
      <SlidersHorizontal size={18} aria-hidden="true" />功能選單<ChevronUp size={16} aria-hidden="true" />
    </button>
    <nav className="utility-panel" aria-label="功能選單" id={id} ref={panel}
      popover={supportsPopover ? 'auto' : undefined} hidden={supportsPopover ? undefined : !open}>
      <div className="utility-group" role="group" aria-labelledby={`${id}-workspaces`}>
        <p id={`${id}-workspaces`}>切換工作區</p>
        {workspaces.map((item) => <Link key={item.id} className="utility-option" to={workspaceUrl(item.id)}
          aria-current={item.id === workspace.id ? 'true' : undefined} onClick={close}>
          <span>{item.name}</span>
          {item.id === workspace.id ? <Check size={17} aria-hidden="true" /> : null}
        </Link>)}
      </div>
      <div className="utility-group">
        {workspace.canManageGitLab !== false ? <button className="utility-option" type="button" onClick={() => { close(); onCreate() }}>
          <Plus size={17} aria-hidden="true" />新增工作區
        </button> : null}
        {workspace.canManageGitLab ? <Link className="utility-option" to={`${base}/gitlab`} onClick={close}>
          <Settings size={17} aria-hidden="true" />工作區 GitLab
        </Link> : null}
        {settingsBoard ? <Link className="utility-option"
          to={boardLineSettingsUrl(workspace.id, settingsBoard.id)} onClick={close}>
          <Workflow size={17} aria-hidden="true" />發佈線設定
        </Link> : null}
        {workspace.canManageDeploymentTemplates ? <Link className="utility-option"
          to={`${base}/deployment-templates`} onClick={close}>
          <PanelsTopLeft size={17} aria-hidden="true" />部署樣板
        </Link> : null}
        {workspace.canManageGitLab !== false ? <Link className="utility-option" to={`${base}/boards/new`} onClick={close}>
          <GitBranch size={17} aria-hidden="true" />接入服務
        </Link> : null}
      </div>
      {account}
    </nav>
  </div>
}
