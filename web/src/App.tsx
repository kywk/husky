import './shell.css'
import { compactId, shortName } from './displayText'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Archive, Boxes, Menu, X, GitBranch, History, LayoutPanelLeft, PanelsTopLeft, Plus, Search, Settings, Workflow } from 'lucide-react'
import { Fragment, lazy, Suspense, useRef, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { Link, NavLink, Navigate, Outlet, Route, Routes, useNavigate, useOutletContext, useParams, useSearchParams } from 'react-router'
import { api, isUnavailable } from './api'
import type { Workspace } from './contracts'
import { queries } from './queries'
import { boardUrl, ticketUrl, useBoardSummary, useWorkspace, workspaceUrl } from './routes'
import type { BoardScope, WorkspaceScope } from './routes'
import { Dialog, Empty, LoadError, Loading, Notice } from './ui'

const ArchivePage = lazy(() => import('./ArchivePage').then((module) => ({ default: module.ArchivePage })))
const BoardPage = lazy(() => import('./BoardPage').then((module) => ({ default: module.BoardPage })))
const CardDetailPanel = lazy(() => import('./CardDetailPanel'))
const BoardSettingsPage = lazy(() => import('./BoardSettings').then((module) => ({ default: module.BoardSettingsPage })))
const ConnectBoardPage = lazy(() => import('./WorkspaceGitLab').then((module) => ({ default: module.ConnectBoardPage })))
const WorkspaceGitLabPage = lazy(() => import('./WorkspaceGitLab').then((module) => ({ default: module.WorkspaceGitLabPage })))
const DeploymentLineSettingsPage = lazy(() => import('./DeploymentLineSettings').then((module) => ({ default: module.DeploymentLineSettingsPage })))
const DeploymentTemplatesPage = lazy(() => import('./DeploymentTemplatesPage').then((module) => ({ default: module.DeploymentTemplatesPage })))
const ReleasePage = lazy(() => import('./ReleasePage').then((module) => ({ default: module.ReleasePage })))
const RunDetailPage = lazy(() => import('./RunPages').then((module) => ({ default: module.RunDetailPage })))
const RunHistoryPage = lazy(() => import('./RunPages').then((module) => ({ default: module.RunHistoryPage })))
const TicketPage = lazy(() => import('./TicketPage').then((module) => ({ default: module.TicketPage })))

export function App({ account }: { account: ReactNode }) {
  return <Routes>
    <Route element={<WorkspacesBoundary account={account} />}>
      <Route index element={<WorkspaceStart account={account} />} />
      <Route path="workspaces/:workspaceId" element={<WorkspaceLayout account={account} />}>
        <Route index element={<ServiceStart />} />
        <Route path="tickets/:ticketKey?" element={<TicketPage />} />
        <Route path="deployment-templates" element={<DeploymentTemplatesPage />} />
        <Route path="gitlab" element={<WorkspaceGitLabPage />} />
        <Route path="boards/new" element={<ConnectBoardPage />} />
        <Route path="boards/:boardId" element={<BoardLayout />}>
          <Route element={<BoardDataBoundary />}>
            <Route index element={<BoardPage />} />
            <Route path="releases/:releaseId" element={<ReleasePage />} />
          </Route>
          <Route path="runs" element={<RunHistoryPage />} />
          <Route path="runs/:runId" element={<RunDetailPage />} />
          <Route path="archives" element={<ArchivePage />} />
          <Route path="settings" element={<BoardSettingsPage />} />
          <Route path="lines/settings" element={<DeploymentLineSettingsPage />} />
        </Route>
      </Route>
    </Route>
    <Route path="*" element={<main className="standalone section-stack">
      <Empty title="找不到這個頁面"><Link to="/">回到 Husky</Link></Empty>
      {account}
    </main>} />
  </Routes>
}

function Brand() {
  return <Link className="brand" to="/">
    <span className="brand-mark" aria-hidden="true"><Boxes size={22} /></span>
    <span>Husky</span>
  </Link>
}

function WorkspacesBoundary({ account }: { account: ReactNode }) {
  const workspaces = useQuery(queries.workspaces())
  if (workspaces.isPending) return <main className="standalone"><Loading label="讀取工作區…" /></main>
  if (workspaces.isError) return <main className="standalone section-stack">
    <LoadError error={workspaces.error} retry={() => void workspaces.refetch()} />
    {account}
  </main>
  return <Outlet context={workspaces.data ?? []} />
}

function WorkspaceStart({ account }: { account: ReactNode }) {
  const workspaces = useOutletContext<Workspace[]>()
  const [creating, setCreating] = useState(false)
  if (workspaces[0]) return <Navigate replace to={workspaceUrl(workspaces[0].id)} />
  return <main className="standalone section-stack">
    <Empty title="尚無可見的工作區">
      <button className="button primary" type="button" onClick={() => setCreating(true)}>
        <Plus size={17} aria-hidden="true" />新增工作區
      </button>
    </Empty>
    {account}
    {creating ? <CreateWorkspaceDialog onClose={() => setCreating(false)} /> : null}
  </main>
}

function WorkspaceLayout({ account }: { account: ReactNode }) {
  const { workspaceId } = useParams()
  const workspaces = useOutletContext<Workspace[]>()
  const workspace = workspaces.find(({ id }) => workspaceId === id)
  if (!workspace) return <main className="standalone section-stack">
    <Empty title="工作區無法開啟"><Link to="/">返回可見的工作區</Link></Empty>
    {account}
  </main>
  return <WorkspaceShell key={workspace.id} workspace={workspace} workspaces={workspaces} account={account} />
}

function WorkspaceShell({ workspace, workspaces, account }: {
  workspace: Workspace
  workspaces: Workspace[]
  account: ReactNode
}) {
  const navigate = useNavigate()
  const boards = useQuery(queries.boards(workspace.id))
  const [creating, setCreating] = useState(false)
  const [navigationOpen, setNavigationOpen] = useState(false)
  const navigationToggle = useRef<HTMLButtonElement>(null)
  const base = workspaceUrl(workspace.id)
  const visible = isUnavailable(boards.error) ? [] : (boards.data ?? [])

  return <div className="shell">
    <a className="skip-link" href="#main">跳至主要內容</a>
    <aside className="sidebar workspace-rail" onKeyDown={(event) => {
      if (event.key === 'Escape' && navigationOpen) {
        setNavigationOpen(false)
        navigationToggle.current?.focus()
      }
    }}>
      <div className="rail-header">
        <Brand />
        <span className="rail-current" title={workspace.name}>{shortName(workspace.name)}</span>
        <button className="icon-button rail-toggle" type="button" aria-controls="workspace-navigation"
          ref={navigationToggle} aria-expanded={navigationOpen} aria-label={navigationOpen ? '收合導覽' : '展開導覽'}
          onClick={() => setNavigationOpen(!navigationOpen)}>
          {navigationOpen ? <X size={20} aria-hidden="true" /> : <Menu size={20} aria-hidden="true" />}
        </button>
      </div>
      <div className="rail-body" id="workspace-navigation" data-open={navigationOpen}>
        <div className="workspace-select">
          <label htmlFor="workspace">工作區</label>
          <div className="select-row">
            <select id="workspace" value={workspace.id}
              onChange={(event) => navigate(workspaceUrl(event.target.value))}>
              {workspaces.map((item) => <option key={item.id} value={item.id} title={item.name}>{compactId(item.name)}</option>)}
            </select>
            <button className="icon-button" type="button" aria-label="新增工作區" title="新增工作區"
              onClick={() => setCreating(true)}><Plus size={17} aria-hidden="true" /></button>
          </div>
        </div>
        <nav aria-label="工作區導覽" className="side-nav" onClick={(event) => {
          if (event.target instanceof Element && event.target.closest('a') && navigationOpen) {
            setNavigationOpen(false)
            navigationToggle.current?.focus()
          }
        }}>
          <div className="side-section">
            <span>服務看板</span>
            {workspace.canManageGitLab !== false ? <Link className="icon-button" to={`${base}/boards/new`} aria-label="接入服務" title="接入服務">
              <Plus size={17} aria-hidden="true" />
            </Link> : null}
          </div>
          <div className="service-links">
            {visible.map((item) => <NavLink className="side-link" to={boardUrl(workspace.id, item.id)} key={item.id}>
              <GitBranch size={17} aria-hidden="true" /><span title={item.name || item.repository.path || item.repository.projectId}>{shortName(item.name || item.repository.path || item.repository.projectId)}</span>
            </NavLink>)}
          </div>
          {boards.isPending ? <span className="side-hint">讀取服務…</span> : null}
          <div className="rail-tools">
            <NavLink className="side-link" to={ticketUrl(workspace.id)}><Search size={17} aria-hidden="true" />工單摘要</NavLink>
            {workspace.canManageDeploymentTemplates ? <NavLink className="side-link" to={`${base}/deployment-templates`}>
              <PanelsTopLeft size={17} aria-hidden="true" />部署樣板
            </NavLink> : null}
            {workspace.canManageGitLab ? <NavLink className="side-link" to={`${base}/gitlab`}>
              <Settings size={17} aria-hidden="true" />GitLab 設定
            </NavLink> : null}
          </div>
        </nav>
        <div className="rail-account">{account}</div>
      </div>
    </aside>
    <main className="main" id="main" tabIndex={-1}>
      <div className="content">
        {boards.isError ? <LoadError error={boards.error} retry={() => void boards.refetch()} /> : null}
        {boards.isPending ? <Loading label="讀取服務看板…" /> : null}
        {!boards.isPending && !isUnavailable(boards.error) && (!boards.isError || boards.data)
          ? <Suspense fallback={<Loading />}>
            <Outlet context={{ workspace, boards: visible } satisfies WorkspaceScope} />
          </Suspense> : null}
      </div>
    </main>
    {creating ? <CreateWorkspaceDialog onClose={() => setCreating(false)} /> : null}
  </div>
}

function ServiceStart() {
  const { workspace, boards } = useWorkspace()
  if (boards[0]) return <Navigate replace to={boardUrl(workspace.id, boards[0].id)} />
  return <Empty title="此工作區尚無服務">
    {workspace.canManageGitLab !== false ? <Link className="button primary" to={`${workspaceUrl(workspace.id)}/boards/new`}>
      <Plus size={17} aria-hidden="true" />接入服務
    </Link> : null}
  </Empty>
}

function BoardLayout() {
  const { boardId } = useParams()
  const { workspace, boards } = useWorkspace()
  const [search, setSearch] = useSearchParams()
  const cardId = search.get('detail') === '1' ? search.get('card') : null
  const summary = boards.find((board) => board.id === boardId && board.workspaceId === workspace.id)
  if (!summary) {
    return <Empty title="看板無法開啟"><Link to={workspaceUrl(workspace.id)}>返回服務看板</Link></Empty>
  }

  const base = boardUrl(workspace.id, summary.id)
  const repository = summary.repository.path || summary.repository.projectId
  const name = summary.name || repository.split('/').at(-1) || '服務看板'
  return <Fragment key={summary.id}>
    <header className="board-heading">
      <div className="board-title">
        <div className="repository-mark"><GitBranch size={25} aria-hidden="true" /></div>
        <div><h1 title={name}>{shortName(name)}</h1><p title={repository}>{shortName(repository)}</p></div>
      </div>
    </header>
    <nav className="tabs" aria-label="服務看板功能">
      <NavLink to={base} end><LayoutPanelLeft size={17} aria-hidden="true" />看板</NavLink>
      <NavLink to={`${base}/runs`}><History size={17} aria-hidden="true" />組版紀錄</NavLink>
      <NavLink to={`${base}/archives`}><Archive size={17} aria-hidden="true" />封存</NavLink>
      <NavLink to={`${base}/lines/settings`}><Workflow size={17} aria-hidden="true" />部署線設定</NavLink>
      <NavLink to={`${base}/settings`}><Settings size={17} aria-hidden="true" />接入設定</NavLink>
    </nav>
    <Suspense fallback={<Loading />}>
      <Outlet context={summary} />
    </Suspense>
    {cardId ? <Suspense fallback={null}>
      <CardDetailPanel key={cardId} board={summary} cardId={cardId} onClose={() => {
        const next = new URLSearchParams(search)
        next.delete('detail')
        setSearch(next, { replace: true })
      }} />
    </Suspense> : null}
  </Fragment>
}

function BoardDataBoundary() {
  const { workspaceId, id: boardId } = useBoardSummary()
  const query = useQuery(queries.board(workspaceId, boardId))
  const board = query.data
  if (query.isPending) return <Loading label="讀取看板…" />
  if (query.isError && (!board || isUnavailable(query.error))) {
    return <LoadError error={query.error} retry={() => void query.refetch()} />
  }
  if (!board || board.workspaceId !== workspaceId || board.id !== boardId) return <Empty title="看板無法開啟" />
  return <>
    {query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} /> : null}
    <Outlet context={{ board, stale: query.isError } satisfies BoardScope} />
  </>
}

function CreateWorkspaceDialog({ onClose }: { onClose: () => void }) {
  const [name, setName] = useState('')
  const client = useQueryClient()
  const navigate = useNavigate()
  const create = useMutation({
    mutationFn: api.createWorkspace,
    onSuccess: (workspace) => {
      const key = queries.workspaces().queryKey
      client.setQueryData<Workspace[]>(key, (current) => [
        ...(current ?? []).filter(({ id }) => id !== workspace.id), workspace,
      ])
      onClose()
      navigate(workspaceUrl(workspace.id))
      void client.invalidateQueries({ queryKey: key })
    },
  })
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (name.trim() && !create.isPending) create.mutate(name.trim())
  }

  return <Dialog title="新增工作區" busy={create.isPending} onClose={onClose}>
    <form className="form" onSubmit={submit}>
      <label>工作區名稱<input autoFocus required value={name} onChange={(event) => setName(event.target.value)} /></label>
      {create.error ? <Notice tone="danger">{create.error.message}</Notice> : null}
      <div className="form-actions">
        <button className="button" type="button" onClick={onClose} disabled={create.isPending}>取消</button>
        <button className="button primary" disabled={!name.trim() || create.isPending}>
          {create.isPending ? '建立中…' : '建立工作區'}
        </button>
      </div>
    </form>
  </Dialog>
}
