import { scope, useRead, type Capabilities } from './plugins/api'
import { NotebookText, Archive, Columns3, History, ScrollText, Server, SlidersHorizontal, Workflow } from 'lucide-react'
import { Link, NavLink, useMatch } from 'react-router'
import type { BoardSummary } from './contracts'
import { preload } from './routeModules'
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
      <NavLink to={base} end {...preload('board')}><Columns3 size={17} aria-hidden="true" />看板</NavLink>
      <Link to={boardEnvironmentsUrl(workspaceId, id)} {...preload('environments')} aria-current={environments || release ? 'page' : undefined}>
        <Server size={17} aria-hidden="true" />環境部署
      </Link>
      <NavLink to={`${base}/runs`} {...preload('runs')}><History size={17} aria-hidden="true" />組版紀錄</NavLink>
      <NavLink to={`${base}/archives`} {...preload('archives')}><Archive size={17} aria-hidden="true" />發版封存</NavLink>
      {plugins && caps.data?.design !== false && <NavLink to={`${base}/plugins/flows`} {...preload('plugins')}><Workflow size={17} />流程編輯器</NavLink>}
      {plugins && <NavLink to={`${base}/plugins/runs`} {...preload('plugins')}><NotebookText size={17} />執行紀錄</NavLink>}
      <NavLink to={`${base}/governance`} {...preload('governance')}><ScrollText size={17} aria-hidden="true" />操作紀錄</NavLink>
      <NavLink to={`${base}/settings`} {...preload('boardSettings')}><SlidersHorizontal size={17} aria-hidden="true" />接入設定</NavLink>
    </nav>
    <NavLink className="service-line-settings" {...preload('lineSettings')} aria-label="設定此服務的發佈線" title="發佈線設定" to={lineSettingsUrl(workspaceId, id)}>
      <Workflow size={17} aria-hidden="true" /><span>發佈線設定</span>
    </NavLink>
  </div>
}
