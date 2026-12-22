import { scope, useRead, type Capabilities } from './plugins/api'
import { ListChecks, Archive, History, LayoutPanelLeft, ScrollText, Server, SlidersHorizontal, Workflow } from 'lucide-react'
import { Link, NavLink, useMatch } from 'react-router'
import type { BoardSummary } from './contracts'
import { boardEnvironmentsUrl, lineSettingsUrl, boardUrl } from './routes'
import './service-navigation.css'
import { useCurrentLink } from './useCurrentLink'

export function ServiceNavigation({ board }: { board: BoardSummary }) {
  const { workspaceId, id } = board
  const caps = useRead<Capabilities>(scope(workspaceId, id), '/capabilities', true, 30000)
  const plugins = !caps.error && caps.data?.enabled && caps.data.read
  const navigation = useCurrentLink(caps.error ? undefined : caps.data)
  const base = boardUrl(workspaceId, id)
  const environments = useMatch('/workspaces/:workspaceId/boards/:boardId/environments')
  const release = useMatch('/workspaces/:workspaceId/boards/:boardId/releases/:releaseId')
  return <div className="service-navigation">
    <nav ref={navigation} className="tabs service-tabs" aria-label="服務看板功能">
      <NavLink to={base} end><LayoutPanelLeft size={17} aria-hidden="true" />看板</NavLink>
      <Link to={boardEnvironmentsUrl(workspaceId, id)} aria-current={environments || release ? 'page' : undefined}>
        <Server size={17} aria-hidden="true" />環境部署
      </Link>
      <NavLink to={`${base}/runs`}><History size={17} aria-hidden="true" />組版紀錄</NavLink>
      <NavLink to={`${base}/archives`}><Archive size={17} aria-hidden="true" />發版封存</NavLink>
      {plugins && caps.data?.design !== false && <NavLink to={`${base}/plugins/flows`}><Workflow size={17} />流程編輯器</NavLink>}
      {plugins && <NavLink to={`${base}/plugins/runs`}><ListChecks size={17} />執行紀錄</NavLink>}
      <NavLink to={`${base}/governance`}><ScrollText size={17} aria-hidden="true" />操作紀錄</NavLink>
      <NavLink to={`${base}/settings`}><SlidersHorizontal size={17} aria-hidden="true" />接入設定</NavLink>
    </nav>
    <NavLink className="button service-line-settings" aria-label="設定此服務的發佈線" title="發佈線設定" to={lineSettingsUrl(workspaceId, id)}>
      <Workflow size={17} aria-hidden="true" /><span>發佈線設定</span>
    </NavLink>
  </div>
}
