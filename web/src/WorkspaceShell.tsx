import { scope, useRead, type Capabilities } from './plugins/api'
import './shell.css'
import { QueryClientProvider, useQuery } from '@tanstack/react-query'
import type { QueryClient } from '@tanstack/react-query'
import { ArrowUp, LayoutGrid, Package, HardDrive, KeyRound, Kanban, Folder, House, Menu, X } from 'lucide-react'
import { Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import type { ReactNode } from 'react'
import { Link, NavLink, Outlet, useLocation, useMatch, useNavigate, useNavigationType } from 'react-router'
import { activateWorkspaceRequests, ApiError, isUnavailable } from './api'
import mark from './brand/mark.svg'
import type { Workspace } from './contracts'
import { shortName } from './displayText'
import { PageErrorBoundary } from './PageErrorBoundary'
import { queries } from './queries'
import { createQueryClient } from './queryClient'
import { preload } from './routeModules'
import { lineSettingsUrl, boardName, boardUrl, ticketUrl, workspaceUrl } from './routes'
import type { WorkspaceScope } from './routes'
import { LoadError, Loading } from './ui'
import { RailMenu, WorkspaceMenu } from './WorkspaceMenu'
import { useCurrentLink } from './useCurrentLink'

export function WorkspaceDataBoundary({ children }: { children: ReactNode }) {
  const [client, setClient] = useState<QueryClient>()
  useLayoutEffect(() => {
    // 每次進區都新建快取，已送出的操作只會持有當次工作區的 client。
    const client = createQueryClient()
    const deactivate = activateWorkspaceRequests()
    setClient(client)
    return () => {
      deactivate()
      client.clear()
    }
  }, [])

  return client ? <QueryClientProvider client={client}>{children}</QueryClientProvider> : null
}

const pageTitles: Record<string, string> = {
  '': '工作區首頁',
  'plugins/templates': '外掛元件庫',
  'plugins/images': 'Docker 映像檔',
  'plugins/usage': '儲存與清理',
  'plugins/credentials': '憑證管理',
  tickets: '跨服務開發進度',
  gitlab: '工作區 GitLab',
  'deployment-templates': '部署樣板',
  'boards/new': '接入服務',
}

const preferenceKey = import.meta.env.VITE_SIDEBAR_KEY ?? 'husky.sidebar'
const mobileRail = window.matchMedia('(max-width: 960px)')
const wideRail = window.matchMedia('(min-width: 1280px)')
function preference() {
  try { return localStorage.getItem(preferenceKey) } catch { return null }
}

function watchRail(notify: () => void) {
  mobileRail.addEventListener('change', notify)
  wideRail.addEventListener('change', notify)
  return () => {
    mobileRail.removeEventListener('change', notify)
    wideRail.removeEventListener('change', notify)
  }
}

export function WorkspaceShell({ workspace, workspaces, account, onCreate, refreshWorkspaces }: {
  workspace: Workspace
  workspaces: Workspace[]
  account: ReactNode
  onCreate: () => void
  refreshWorkspaces: () => void
}) {
  const { pathname, search: locationSearch, hash, key: locationKey } = useLocation()
  const navigationType = useNavigationType()
  const navigate = useNavigate()
  const body = useRef<HTMLDivElement>(null)
  const main = useRef<HTMLElement>(null)
  const viewport = useSyncExternalStore(watchRail, () => mobileRail.matches ? 'mobile' : wideRail.matches ? 'wide' : 'medium')
  const mobile = viewport === 'mobile'
  const [mode, setMode] = useState(preference)
  const compact = !mobile && (mode === 'compact' || (!mode && viewport === 'medium'))
  const drawer = useRef<HTMLDialogElement>(null)
  const [opened, setOpened] = useState(false)
  const foldLabel = mobile ? '開啟導覽' : compact ? '展開側欄' : '收合側欄'

  function toggleRail() {
    if (mobile) {
      drawer.current?.showModal()
      setOpened(true)
      return
    }
    const next = compact ? 'expanded' : 'compact'
    setMode(next)
    try { localStorage.setItem(preferenceKey, next) } catch { /* 僅保留本次偏好 */ }
  }

  useLayoutEffect(() => {
    drawer.current?.close()
    setOpened(false)
  }, [locationKey, mobile])

  const previousPath = useRef<string>(null)
  const boardMatch = useMatch('/workspaces/:workspaceId/boards/:boardId/*')
  const page = useMatch('/workspaces/:workspaceId/*')?.params['*']?.replace(/\/+$/, '') ?? ''
  const boards = useQuery(queries.boards(workspace.id))
  const visible = useMemo(() => isUnavailable(boards.error) ? []
    : (boards.data ?? []).filter(board => board.workspaceId === workspace.id), [boards.data, boards.error, workspace.id])
  // 首頁不依賴看板清單，兩者平行讀取。
  const ready = boards.isPending ? page === '' : !isUnavailable(boards.error) && (!boards.isError || Boolean(boards.data))
  const activeBoard = visible.find((board) => board.id === boardMatch?.params.boardId)
  const settings = activeBoard && boardMatch?.params['*']?.replace(/\/+$/, '') === 'lines/settings'
  const pageTitle = settings ? '發佈線設定' : activeBoard ? boardName(activeBoard)
    : page.startsWith('tickets/') ? '工單摘要' : pageTitles[page] ?? '工作區'
  const repo = activeBoard ? activeBoard.repository.path || activeBoard.repository.projectId : ''
  const base = workspaceUrl(workspace.id)
  const alternateWorkspace = workspaces.find((item) => item.id !== workspace.id)

  function toTop() {
    main.current?.focus({ preventScroll: true })
    body.current?.scrollTo(0, 0)
    window.scrollTo(0, 0)
  }

  useEffect(() => { document.title = `${pageTitle} · ${workspace.name} · Husky` }, [pageTitle, workspace.name])
  useEffect(() => {
    if (boards.error instanceof ApiError && [403, 404].includes(boards.error.status)) refreshWorkspaces()
  }, [boards.error, refreshWorkspaces])
  useEffect(() => {
    const previous = previousPath.current
    previousPath.current = pathname
    if (!hash && previous !== pathname && (previous !== null || navigationType !== 'POP')) {
      toTop()
    }
  }, [hash, navigationType, pathname])

  const caps = useRead<Capabilities>(scope(workspace.id), '/capabilities', true, 30000)
  const permissions = caps.error ? undefined : caps.data
  const navigation = useCurrentLink(permissions, boards.data, compact ? 'compact' : viewport)
  const services = (close?: () => void) => <div className="service-links">
    {visible.map((board) => <NavLink className="side-link" {...preload('board')} to={boardUrl(workspace.id, board.id)}
      key={board.id} title={boardName(board)} aria-label={boardName(board)} onClick={close}>
      <Kanban size={20} aria-hidden="true" /><span>{boardName(board)}</span>
    </NavLink>)}
  </div>
  const rail = <aside className="sidebar workspace-rail" id="workspace-nav" onClick={(event) => {
    if (event.target instanceof Element && event.target.closest('a')) drawer.current?.close()
  }}>
    <div className="rail-brand">
      <Link className="brand" to={base} aria-label="Husky 首頁">
        <img src={mark} width={38} height={38} alt="" />{!compact && "Husky"}
      </Link>
      {mobile && <button className="rail-close" aria-label="關閉導覽" onClick={() => drawer.current?.close()}>
        <X size={22} aria-hidden="true" />
      </button>}
    </div>
    <nav ref={navigation} aria-label="工作區導覽" className="side-nav">
      <h2 className="rail-label">主要功能</h2>
      <NavLink className="side-link" title="工作區首頁" aria-label="工作區首頁" to={base} end>
        <House size={20} aria-hidden="true" />{!compact && "工作區首頁"}
      </NavLink>
      <NavLink className="side-link" title="跨服務開發進度" aria-label="跨服務開發進度" to={ticketUrl(workspace.id)}>
        <Folder size={20} aria-hidden="true" />{!compact && "跨服務開發進度"}
      </NavLink>
      <h2 className="rail-label">服務看板</h2>
      {compact ? <RailMenu label="服務看板" active={!!activeBoard} icon={<Kanban size={22} aria-hidden="true" />}>
        {(close) => visible.length ? services(close) : <p>{boards.isPending ? '讀取服務…' : '目前沒有可見的服務'}</p>}
      </RailMenu> : services()}
      {!compact && boards.isPending ? <span className="side-hint">讀取服務…</span> : null}
      {permissions?.enabled && permissions.read && <>
      <h2 className="rail-label">工作區外掛</h2>
      {Object.entries({ templates: LayoutGrid, images: Package, usage: HardDrive, credentials: KeyRound }).map(([key, Icon]) => {
        if (key === 'images' && !permissions.develop) return null
        if ((key === 'usage' || key === 'credentials') && !permissions.manage) return null
        const label = pageTitles['plugins/' + key]
        return <NavLink key={key} className="side-link" title={label} aria-label={label} {...preload('plugins')} to={base + '/plugins/' + key}>
          <Icon size={20} />{!compact && label}
        </NavLink>
      })}
      </>}
    </nav>
    <div className="workspace-tools">
      <WorkspaceMenu workspace={workspace} workspaces={workspaces} settingsBoard={activeBoard ?? visible[0]}
        account={account} onCreate={() => { drawer.current?.close(); onCreate() }} />
      {mobile ? <button type="button" className="utility-trigger" onClick={() => { drawer.current?.close(); toTop() }}>
        <ArrowUp size={16} aria-hidden="true" />回到頂端
      </button> : null}
    </div>
  </aside>

  return <div className={`shell workspace-shell${compact ? ' compact' : ''}`}>
    <Link className="skip-link" to={{ pathname, search: locationSearch, hash: '#main' }} onClick={() => main.current?.focus()}>跳至主要內容</Link>
    {mobile ? <dialog className="rail-drawer" ref={drawer} aria-label="工作區選單"
      onClose={() => setOpened(false)} onClick={(event) => {
        if (event.target === event.currentTarget) drawer.current?.close()
      }}>{rail}</dialog> : rail}
    <div className="workspace-body" ref={body}>
      <header className="workspace-bar">
        <button type="button" className="rail-fold" aria-controls="workspace-nav"
          aria-expanded={mobile ? opened : !compact} title={foldLabel} aria-label={foldLabel} onClick={toggleRail}>
          {mobile ? <Menu size={22} /> : <svg aria-hidden="true" width="22" height="22" viewBox="0 0 24 24" fill="none"
            stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
            <path d={compact
              ? 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM9 3v18m4-12 3 3-3 3'
              : 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM9 3v18m6-12-3 3 3 3'} />
          </svg>}
        </button>
        <div className="workspace-heading">
          <span className="workspace-name" title={workspace.name}>{workspace.name}</span>
          <span className="workspace-divider" aria-hidden="true">/</span>
          {activeBoard && !settings ? <div className="board-title">
            <h1 title={pageTitle} aria-label={pageTitle}>{shortName(pageTitle)}</h1><code title={repo}>{repo}</code>
          </div> : settings ? <h1 className="workspace-page-title">{pageTitle}</h1>
            : <span className="workspace-page-title">{pageTitle}</span>}
        </div>
        {settings ? <label className="settings-service">服務
          <select aria-label="服務" value={activeBoard.id} onChange={(event) => navigate(lineSettingsUrl(workspace.id, event.target.value))}>
            {visible.map((board) => <option value={board.id} key={board.id} title={boardName(board)} aria-label={boardName(board)}>{boardName(board)}</option>)}
          </select>
        </label> : null}
      </header>
      <main className="main" id="main" ref={main} tabIndex={-1}>
        <div className="content">
          {boards.isError ? <LoadError error={boards.error} retry={() => void boards.refetch()} /> : null}
          {isUnavailable(boards.error) && alternateWorkspace ? <Link to={workspaceUrl(alternateWorkspace.id)}>
            前往 {alternateWorkspace.name} 工作區
          </Link> : null}
          {boards.isPending && !ready ? <Loading label="讀取服務看板…" /> : null}
          {ready
            ? <PageErrorBoundary resetKey={locationKey}>
              <Suspense fallback={<Loading />}>
                <Outlet context={{ workspace, boards: visible } satisfies WorkspaceScope} />
              </Suspense>
            </PageErrorBoundary> : null}
        </div>
      </main>
    </div>
  </div>
}
