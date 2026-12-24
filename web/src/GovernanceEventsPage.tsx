import { useQuery } from '@tanstack/react-query'
import { ScrollText } from 'lucide-react'
import { useSearchParams } from 'react-router'
import { compactId } from './displayText'
import type { GovernanceEvent } from './governanceContracts'
import './operations.css'
import { CursorPagination } from './CursorPagination'
import { queries } from './queries'
import { boardUrl, useBoardSummary } from './routes'
import { Empty, LoadError, Loading, Sha, Time } from './ui'

// 對應 internal/governance 的事件類型。未列出的類型顯示原始代碼。
const actionNames: Record<string, string> = {
  'workspace.settings_updated': '更新工作區設定',
  'card.orphan_archived': '封存孤兒卡',
  'board.ticket_keys_reextracted': '回溯重算既有卡片單號',
  'release.approved': '核准驗收',
  'release.publish_requested': '要求正式發版',
  'release.publish_resumed': '續作發版',
  'release.publish_abandoned': '放棄正式部署',
  'release.rollback_requested': '要求退版',
  'rollback.abandoned': '放棄退版',
  'release.rollback_retried': '重試退版',
  'release.priority_updated': '變更批次優先權',
  'policy.updated': '修改發版治理政策',
  'freeze.created': '建立凍結期',
  'freeze.cancelled': '取消凍結期',
  'gitlab.connection_saved': '儲存工作區 GitLab 連線',
  'gitlab.board_connected': '接入 GitLab 專案',
}

const authenticationNames: Record<string, string> = {
  none: '匿名', environment: '伺服器參照', token: 'Access Token',
}

export function GovernanceEventsPage() {
  const board = useBoardSummary()
  const [search] = useSearchParams()
  const cursor = search.get('cursor') ?? ''
  const query = useQuery(queries.governanceEvents(board.workspaceId, board.id, cursor))
  const nextCursor = query.isSuccess ? query.data.nextCursor : undefined
  const listPath = `${boardUrl(board.workspaceId, board.id)}/governance`

  return <section className="page-stack" aria-labelledby="governance-heading">
    <div className="sheet">
      <div className="sheet-bar"><h2 id="governance-heading"><ScrollText size={18} aria-hidden="true" />操作紀錄</h2></div>
    {query.isPending ? <Loading label="讀取操作紀錄…" />
      : query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} />
      : query.data.items.length === 0 ? <Empty title={cursor ? '這一頁沒有操作紀錄' : '尚無操作紀錄'}>
        {cursor ? null : '核准、發版、治理政策、凍結期與 GitLab 連線異動會記錄在這裡。'}
      </Empty>
      : <div className="table-wrap run-register" role="region" aria-labelledby="governance-heading" tabIndex={0}>
        <table>
          <thead><tr>
            <th scope="col">時間</th><th scope="col">操作者</th><th scope="col">動作</th><th scope="col">內容與原因</th>
          </tr></thead>
          <tbody>{query.data.items.map((event) => <tr key={event.id}>
            <th scope="row"><Time value={event.at} /></th>
            <td><span title={event.actorId}>{actorName(event)}</span></td>
            <td>
              {actionNames[event.action] ?? <code>{event.action}</code>}
              {event.workspaceWide ? <div className="muted">整個工作區</div> : null}
            </td>
            <td><EventDetail detail={event.detail} /></td>
          </tr>)}</tbody>
        </table>
      </div>}
    </div>
    <CursorPagination label="操作紀錄分頁" cursor={cursor} nextCursor={nextCursor}
      pagePath={value => value ? `${listPath}?cursor=${encodeURIComponent(value)}` : listPath} />
  </section>
}

function actorName({ actorId, actorName: name }: GovernanceEvent) {
  return name || (actorId === 'development-admin' ? '開發管理員' : compactId(actorId))
}

// 依欄位顯示而非依事件類型，新類型沿用相同欄位名稱即可呈現。
function EventDetail({ detail }: { detail: GovernanceEvent['detail'] }) {
  const text = (key: string) => typeof detail[key] === 'string' ? detail[key] : ''
  const authentication = text('authentication')
  return <div className="cell-stack">
    {text('releaseKey') ? <span>release/{text('releaseKey')}{text('sha') ? <> · <Sha value={text('sha')} /></> : null}</span> : null}
    {text('previousCode') ? <span className="muted">前次停止代碼 <code>{text('previousCode')}</code></span> : null}
    {text('baseUrl') ? <span>{text('baseUrl')}</span> : null}
    {text('projectPath') ? <span>專案 {text('projectPath')}</span> : null}
    {text('groupIdentifier') ? <span>群組 {text('groupIdentifier')}</span> : null}
    {authentication ? <span>驗證方式：{authenticationNames[authentication] ?? authentication}
      {detail.tokenReplaced === true ? '（已更換權杖）' : ''}</span> : null}
    {text('credentialRef') ? <span>權杖參照 <code>{text('credentialRef')}</code></span> : null}
    {text('webhookSecretRef') ? <span>Webhook 參照 <code>{text('webhookSecretRef')}</code></span> : null}
    {detail.skipTlsVerify === true ? <span>忽略 TLS 憑證驗證</span> : null}
    {typeof detail.requireSecondApprover === 'boolean'
      ? <span>雙人規則：{detail.requireSecondApprover ? '開啟' : '關閉'}</span> : null}
    {text('startsAt') && text('endsAt')
      ? <span><Time value={text('startsAt')} /> 至 <Time value={text('endsAt')} /></span> : null}
    {text('priority') ? <span>優先權：{text('priority') === 'hotfix' ? 'Hotfix' : '一般'}</span> : null}
    {text('freezeId') ? <span>覆寫凍結期</span> : null}
    {text('reason') ? <span>原因：{text('reason')}</span> : null}
  </div>
}
