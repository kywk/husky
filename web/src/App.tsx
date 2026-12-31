import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { Link, Navigate, Outlet, Route, Routes, useLocation, useNavigate, useOutletContext, useParams, useSearchParams } from 'react-router'
import { api, isUnavailable } from './api'
import type { Workspace } from './contracts'
import { PageErrorBoundary } from './PageErrorBoundary'
import { queries } from './queries'
import { pages } from './routeModules'
import { useBoardSummary, useWorkspace, workspaceUrl } from './routes'
import type { BoardRouteScope, BoardScope } from './routes'
import { RollbackHoldNotice } from './RollbackNotices'
import { ServiceNavigation } from './ServiceNavigation'
import { Dialog, Empty, LoadError, Loading, Notice } from './ui'
import { ControlCenterHomePage } from './ControlCenterHomePage'
import { CrossServiceProgressPage } from './CrossServiceProgressPage'
import { loadLastWorkspace, rememberWorkspace } from './workspacePreference'
import { WorkspaceDataBoundary, WorkspaceShell } from './WorkspaceShell'
import { t } from './i18n'

const PluginPage = lazy(pages.plugins)
const ArchivePage = lazy(() => pages.archives().then((module) => ({ default: module.ArchivePage })))
const GovernanceEventsPage = lazy(() => pages.governance().then((module) => ({ default: module.GovernanceEventsPage })))
const BoardPage = lazy(() => pages.board().then((module) => ({ default: module.BoardPage })))
const CardDetailPanel = lazy(() => import('./CardDetailPanel'))
const BoardEnvironmentsPage = lazy(() => pages.environments().then((module) => ({ default: module.BoardEnvironmentsPage })))
const BoardSettingsPage = lazy(() => pages.boardSettings().then((module) => ({ default: module.BoardSettingsPage })))
const ConnectBoardPage = lazy(() => pages.workspaceGitLab().then((module) => ({ default: module.ConnectBoardPage })))
const WorkspaceGitLabPage = lazy(() => pages.workspaceGitLab().then((module) => ({ default: module.WorkspaceGitLabPage })))
const DeploymentLineSettingsPage = lazy(() => pages.lineSettings().then((module) => ({ default: module.DeploymentLineSettingsPage })))
const DeploymentTemplatesPage = lazy(() => pages.templates().then((module) => ({ default: module.DeploymentTemplatesPage })))
const ReleasePage = lazy(() => pages.release().then((module) => ({ default: module.ReleasePage })))
const RollbackPage = lazy(() => pages.rollback().then((module) => ({ default: module.RollbackPage })))
const RunDetailPage = lazy(() => pages.runs().then((module) => ({ default: module.RunDetailPage })))
const RunHistoryPage = lazy(() => pages.runs().then((module) => ({ default: module.RunHistoryPage })))
const TicketPage = lazy(() => pages.ticket().then((module) => ({ default: module.TicketPage })))

export function App({ account, userId }: { account: ReactNode; userId?: string }) {
  return <Routes>
    <Route element={<WorkspacesBoundary account={account} />}>
      <Route index element={<WorkspaceStart account={account} userId={userId} />} />
      <Route path="workspaces/:workspaceId" element={<WorkspaceLayout account={account} userId={userId} />}>
        <Route index element={<ControlCenterHomePage />} />
        <Route path="tickets" element={<CrossServiceProgressPage />} />
        <Route path="tickets/:ticketKey" element={<TicketPage />} />
        <Route path="deployment-templates" element={<DeploymentTemplatesPage />} />
        <Route path="plugins/:section" element={<PluginPage />} />
        <Route path="gitlab" element={<WorkspaceGitLabPage />} />
        <Route path="boards/new" element={<ConnectBoardPage />} />
        <Route path="boards/:boardId" element={<BoardLayout />}>
          <Route element={<BoardDataBoundary preloadBoard />}>
            <Route index element={<BoardPage />} />
          </Route>
          <Route element={<BoardDataBoundary />}>
            <Route path="releases/:releaseId" element={<ReleasePage />} />
          </Route>
          <Route path="environments" element={<BoardEnvironmentsPage />} />
          <Route path="runs" element={<RunHistoryPage />} />
          <Route path="runs/:runId" element={<RunDetailPage />} />
          <Route path="plugins/:section/:runId?" element={<PluginPage />} />
          <Route path="archives" element={<ArchivePage />} />
          <Route path="archives/rollback" element={<RollbackPage />} />
          <Route path="governance" element={<GovernanceEventsPage />} />
          <Route path="settings" element={<BoardSettingsPage />} />
          <Route path="lines/settings" element={<DeploymentLineSettingsPage />} />
        </Route>
        <Route path="*" element={<WorkspacePageNotFound />} />
      </Route>
    </Route>
    <Route path="*" element={<main className="standalone section-stack">
      <Empty page title={t('shell.pageNotFound')}><Link to="/">{t('shell.backToHusky')}</Link></Empty>
      {account}
    </main>} />
  </Routes>
}

function WorkspacesBoundary({ account }: { account: ReactNode }) {
  const workspaces = useQuery(queries.workspaces())
  if (workspaces.isPending) return <main className="standalone"><Loading label={t('shell.loadingWorkspaces')} /></main>
  if (workspaces.isError) return <main className="standalone section-stack">
    <LoadError error={workspaces.error} retry={() => void workspaces.refetch()} />
    {account}
  </main>
  return <Outlet context={workspaces.data ?? []} />
}

function WorkspaceStart({ account, userId }: { account: ReactNode; userId?: string }) {
  const workspaces = useOutletContext<Workspace[]>()
  const [creating, setCreating] = useState(false)
  const remembered = loadLastWorkspace(userId)
  const workspace = workspaces.find(({ id }) => id === remembered) ?? workspaces[0]
  if (workspace) return <Navigate replace to={workspaceUrl(workspace.id)} />
  return <main className="standalone section-stack">
    <Empty page title={t('shell.noVisibleWorkspaces')}>
      <button className="button primary" type="button" aria-haspopup="dialog"
        onClick={(event) => { event.currentTarget.focus(); setCreating(true) }}>
        <Plus size={17} aria-hidden="true" />{t('shell.addWorkspace')}
      </button>
    </Empty>
    {account}
    {creating ? <CreateWorkspaceDialog onClose={() => setCreating(false)} /> : null}
  </main>
}

function WorkspaceLayout({ account, userId }: { account: ReactNode; userId?: string }) {
  const { workspaceId } = useParams()
  const workspaces = useOutletContext<Workspace[]>()
  const workspace = workspaces.find(({ id }) => workspaceId === id)
  if (!workspace) return <Navigate replace to="/" />
  return <WorkspaceEntry key={workspace.id} workspace={workspace} workspaces={workspaces}
    account={account} userId={userId} />
}

function WorkspaceEntry({ workspace, workspaces, account, userId }: {
  workspace: Workspace
  workspaces: Workspace[]
  account: ReactNode
  userId?: string
}) {
  const [creating, setCreating] = useState(false)
  const directoryClient = useQueryClient()
  const refreshWorkspaces = useCallback(() => {
    void directoryClient.invalidateQueries({ queryKey: queries.workspaces().queryKey, exact: true })
  }, [directoryClient])
  useEffect(() => rememberWorkspace(workspace.id, userId), [workspace.id, userId])

  return <>
    <WorkspaceDataBoundary>
      <WorkspaceShell workspace={workspace} workspaces={workspaces} account={account}
        onCreate={() => setCreating(true)} refreshWorkspaces={refreshWorkspaces} />
    </WorkspaceDataBoundary>
    {creating ? <CreateWorkspaceDialog onClose={() => setCreating(false)} /> : null}
  </>
}

function WorkspacePageNotFound() {
  const { workspace } = useWorkspace()
  return <Empty page title={t('shell.pageNotFound')}><Link to={workspaceUrl(workspace.id)}>{t('shell.backToWorkspaceHome')}</Link></Empty>
}

function BoardLayout() {
  const { boardId } = useParams()
  const { workspace, boards } = useWorkspace()
  const [search, setSearch] = useSearchParams()
  const { key: locationKey } = useLocation()
  const [detailActions, setDetailActions] = useState<HTMLDivElement | null>(null)
  // 換頁以低優先序套用，網址更新前先記下已關閉的那次開啟，立即重開時才會是新的對話框。
  const [closedAt, setClosedAt] = useState<string>()
  const cardId = search.get('detail') === '1' && closedAt !== locationKey ? search.get('card') : null
  const summary = boards.find((board) => board.id === boardId && board.workspaceId === workspace.id)
  if (!summary) {
    return <Empty page title={t('shell.boardUnavailable')}><Link to={workspaceUrl(workspace.id)}>{t('shell.backToWorkspaceHome')}</Link></Empty>
  }

  const closeCard = () => {
    setClosedAt(locationKey)
    const next = new URLSearchParams(search)
    next.delete('detail')
    setSearch(next, { replace: true })
  }

  return <div className="service-surface" key={summary.id}>
    <ServiceNavigation board={summary} />
    <RollbackHoldNotice workspaceId={workspace.id} boardId={summary.id} />
    <PageErrorBoundary resetKey={locationKey}>
      <Suspense fallback={<Loading />}>
        <Outlet context={{ board: summary, workspace, detailActions } satisfies BoardRouteScope} />
      </Suspense>
    </PageErrorBoundary>
    {cardId ? <PageErrorBoundary key={cardId} dialog={{ title: t('shell.ticketDetails'), onClose: closeCard }}>
      <Suspense fallback={null}>
        <CardDetailPanel key={cardId} board={summary} cardId={cardId} actionsRef={setDetailActions} onClose={closeCard} />
      </Suspense>
    </PageErrorBoundary> : null}
  </div>
}

function BoardDataBoundary({ preloadBoard = false }: { preloadBoard?: boolean }) {
  const { detailActions } = useOutletContext<BoardRouteScope>()
  const { workspaceId, id: boardId } = useBoardSummary()
  const client = useQueryClient()
  useEffect(() => {
    if (preloadBoard) {
      void pages.board().catch(() => {}) // React.lazy retries the import when rendering.
      void client.prefetchQuery(queries.lines(workspaceId, boardId))
    }
  }, [client, preloadBoard, workspaceId, boardId])
  const query = useQuery(queries.board(workspaceId, boardId))
  const board = query.data
  if (query.isPending) return <Loading label={t('shell.loadingBoard')} />
  if (query.isError && (!board || isUnavailable(query.error))) {
    return <LoadError error={query.error} retry={() => void query.refetch()} />
  }
  if (!board || board.workspaceId !== workspaceId || board.id !== boardId) return <Empty title={t('shell.boardUnavailable')} />
  return <>
    {query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} /> : null}
    <Outlet context={{ board, detailActions, stale: query.isError } satisfies BoardScope} />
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
      void client.invalidateQueries({ queryKey: key })
    },
  })
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (name.trim() && !create.isPending) create.mutate(name.trim(), {
      onSuccess: (workspace) => {
        onClose()
        navigate(workspaceUrl(workspace.id))
      },
    })
  }

  return <Dialog title={t('shell.addWorkspace')} busy={create.isPending} onClose={onClose}>
    <form className="form" onSubmit={submit}>
      <label>{t('shell.workspaceName')}<input autoFocus required value={name} onChange={(event) => setName(event.target.value)} /></label>
      {create.error ? <Notice tone="danger">{create.error.message}</Notice> : null}
      <div className="form-actions">
        <button className="button" type="button" onClick={(event) => event.currentTarget.closest('dialog')?.close()}
          disabled={create.isPending}>{t('common.cancel')}</button>
        <button className="button primary" disabled={!name.trim() || create.isPending}>
          {create.isPending ? t('common.creating') : t('shell.createWorkspace')}
        </button>
      </div>
    </form>
  </Dialog>
}
