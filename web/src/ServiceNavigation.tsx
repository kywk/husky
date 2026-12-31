import { scope, useRead, type Capabilities } from './plugins/api'
import { NotebookText, Archive, Columns3, History, ScrollText, Server, SlidersHorizontal, Workflow } from 'lucide-react'
import { Link, NavLink, useMatch } from 'react-router'
import type { BoardSummary } from './contracts'
import { preload } from './routeModules'
import { boardEnvironmentsUrl, lineSettingsUrl, boardUrl } from './routes'
import './service-navigation.css'
import { useCurrentLink } from './useCurrentLink'
import { shell as t } from './i18n/shell'

export function ServiceNavigation({ board }: { board: BoardSummary }) {
  const { workspaceId, id } = board
  const caps = useRead<Capabilities>(scope(workspaceId, id), '/capabilities', true, 30000)
  const plugins = !caps.error && caps.data?.enabled && caps.data.read
  const navigation = useCurrentLink(caps.error ? undefined : caps.data)
  const base = boardUrl(workspaceId, id)
  const environments = useMatch('/workspaces/:workspaceId/boards/:boardId/environments')
  const release = useMatch('/workspaces/:workspaceId/boards/:boardId/releases/:releaseId')
  return <div className="service-navigation ds-tabs">
    <nav ref={navigation} className="tab-scroll" aria-label={t.serviceBoardSections}>
      <NavLink className="ds-tab" to={base} end {...preload('board')}><Columns3 size={16} aria-hidden="true" />{t.board}</NavLink>
      <Link className="ds-tab" to={boardEnvironmentsUrl(workspaceId, id)} {...preload('environments')} aria-current={environments || release ? 'page' : undefined}>
        <Server size={16} aria-hidden="true" />{t.environments}
      </Link>
      <NavLink className="ds-tab" to={`${base}/runs`} {...preload('runs')}><History size={16} aria-hidden="true" />{t.buildHistory}</NavLink>
      <NavLink className="ds-tab" to={`${base}/archives`} {...preload('archives')}><Archive size={16} aria-hidden="true" />{t.releaseArchive}</NavLink>
      {plugins && caps.data?.design !== false && <NavLink className="ds-tab" to={`${base}/plugins/flows`} {...preload('plugins')}><Workflow size={16} aria-hidden="true" />{t.flowEditor}</NavLink>}
      {plugins && <NavLink className="ds-tab" to={`${base}/plugins/runs`} {...preload('plugins')}><NotebookText size={16} aria-hidden="true" />{t.runs}</NavLink>}
      <NavLink className="ds-tab" to={`${base}/governance`} {...preload('governance')}><ScrollText size={16} aria-hidden="true" />{t.activityLog}</NavLink>
      <NavLink className="ds-tab" to={`${base}/settings`} {...preload('boardSettings')}><SlidersHorizontal size={16} aria-hidden="true" />{t.connectionSettings}</NavLink>
    </nav>
    <NavLink className="ds-tab ds-tabs-end service-line-settings" {...preload('lineSettings')} aria-label={t.releaseLines} title={t.releaseLines} to={lineSettingsUrl(workspaceId, id)}>
      <Workflow size={16} aria-hidden="true" /><span>{t.releaseLines}</span>
    </NavLink>
  </div>
}
