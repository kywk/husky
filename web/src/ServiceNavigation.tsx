import { ListChecks, Archive, History, LayoutPanelLeft, ScrollText, Server, SlidersHorizontal, Workflow } from 'lucide-react'
import { Link, NavLink, useMatch } from 'react-router'
import type { BoardSummary } from './contracts'
import { boardEnvironmentsUrl, lineSettingsUrl, boardUrl } from './routes'
import './service-navigation.css'

export function ServiceNavigation({ board }: { board: BoardSummary }) {
  const { workspaceId, id } = board
  const base = boardUrl(workspaceId, id)
  const environments = useMatch('/workspaces/:workspaceId/boards/:boardId/environments')
  const release = useMatch('/workspaces/:workspaceId/boards/:boardId/releases/:releaseId')
  return <div className="service-navigation">
    <nav className="tabs service-tabs" aria-label="服務看板功能">
      <NavLink to={base} end><LayoutPanelLeft size={17} aria-hidden="true" />看板</NavLink>
      <Link to={boardEnvironmentsUrl(workspaceId, id)} aria-current={environments || release ? 'page' : undefined}>
        <Server size={17} aria-hidden="true" />環境部署
      </Link>
      <NavLink to={`${base}/runs`}><History size={17} aria-hidden="true" />組版紀錄</NavLink>
      <NavLink to={`${base}/archives`}><Archive size={17} aria-hidden="true" />發版封存</NavLink>
      <NavLink to={`${base}/plugins/flows`}><Workflow size={17} />流程編輯器</NavLink>
      <NavLink to={`${base}/plugins/runs`}><ListChecks size={17} />執行紀錄</NavLink>
      <NavLink to={`${base}/settings`}><SlidersHorizontal size={17} aria-hidden="true" />接入設定</NavLink>
    </nav>
    <NavLink className="button" to={`${base}/governance`}><ScrollText size={17} />操作紀錄</NavLink>
    <NavLink className="button service-line-settings" aria-label="設定此服務的發佈線" to={lineSettingsUrl(workspaceId, id)}>
      <Workflow size={17} aria-hidden="true" />發佈線設定
    </NavLink>
  </div>
}
