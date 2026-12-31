import { Check, ChevronUp, GitBranch, PanelsTopLeft, Plus, Settings, Ellipsis, Workflow } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import type { BoardSummary, Workspace } from './contracts'
import { DisplayPrefs } from './DisplayPrefs'
import { lineSettingsUrl, workspaceUrl } from './routes'
import { t } from './i18n'

const supportsPopover = typeof HTMLElement !== 'undefined' && 'popover' in HTMLElement.prototype

export function RailMenu({ label, icon, children, active }: {
  label: string
  icon: ReactNode
  children: (close: () => void) => ReactNode
  active?: boolean
}) {
  const id = useId()
  const wrapper = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLElement>(null)
  const [open, setOpen] = useState(false)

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
    <button className="utility-trigger" aria-label={label} data-active={active} type="button" ref={trigger} aria-controls={id}
      popoverTarget={supportsPopover ? id : undefined} aria-expanded={supportsPopover ? undefined : open}
      onClick={(event) => {
        event.currentTarget.focus()
        if (!supportsPopover) setOpen(!open)
      }}>
      {icon}<span>{label}</span><ChevronUp size={16} aria-hidden="true" />
    </button>
    <nav className="utility-panel" aria-label={label} id={id} ref={panel}
      popover={supportsPopover ? 'auto' : undefined} hidden={supportsPopover ? undefined : !open}>
      {children(close)}
    </nav>
  </div>
}

export function WorkspaceMenu({ workspace, workspaces, settingsBoard, account, onCreate }: {
  workspace: Workspace
  workspaces: Workspace[]
  settingsBoard?: BoardSummary
  account: ReactNode
  onCreate: () => void
}) {
  const id = useId()
  const base = workspaceUrl(workspace.id)
  return <RailMenu label={t('shell.more')} icon={<Ellipsis size={22} aria-hidden="true" />}>
    {(close) => <>
      <div className="utility-group" role="group" aria-labelledby={`${id}-workspaces`}>
        <p id={`${id}-workspaces`}>{t('shell.switchWorkspace')}</p>
        {workspaces.map((item) => <Link key={item.id} className="utility-option" to={workspaceUrl(item.id)}
          aria-current={item.id === workspace.id ? 'true' : undefined} onClick={close}>
          <span>{item.name}</span>
          {item.id === workspace.id ? <Check size={20} aria-hidden="true" /> : null}
        </Link>)}
      </div>
      {(workspace.canManageGitLab !== false || settingsBoard || workspace.canManageDeploymentTemplates) && <div className="utility-group">
        <p>{t('shell.manage')}</p>
        {workspace.canManageGitLab !== false ? <button className="utility-option" type="button" onClick={() => { close(); onCreate() }}>
          <Plus size={20} aria-hidden="true" />{t('shell.addWorkspace')}
        </button> : null}
        {workspace.canManageGitLab ? <Link className="utility-option" to={`${base}/gitlab`} onClick={close}>
          <Settings size={20} aria-hidden="true" />{t('shell.workspaceGitlab')}
        </Link> : null}
        {settingsBoard ? <Link className="utility-option"
          to={lineSettingsUrl(workspace.id, settingsBoard.id)} onClick={close}>
          <Workflow size={20} aria-hidden="true" />{t('shell.releaseLineSettings')}
        </Link> : null}
        {workspace.canManageDeploymentTemplates ? <Link className="utility-option"
          to={`${base}/deployment-templates`} onClick={close}>
          <PanelsTopLeft size={20} aria-hidden="true" />{t('shell.deploymentTemplates')}
        </Link> : null}
        {workspace.canManageGitLab !== false ? <Link className="utility-option" to={`${base}/boards/new`} onClick={close}>
          <GitBranch size={20} aria-hidden="true" />{t('shell.connectService')}
        </Link> : null}
      </div>}
      <p className="utility-personal">{t('shell.personal')}</p>
      <DisplayPrefs />
      {account}
    </>}
  </RailMenu>
}
