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
import { common } from './i18n/common'
import { settings as t } from './i18n/settings'

// 對應 internal/governance 的事件類型。未列出的類型顯示原始代碼。
const actionNames = (): Record<string, string> => t.actionNames

const authenticationNames = (): Record<string, string> => t.authenticationNames

export function GovernanceEventsPage() {
  const board = useBoardSummary()
  const [search] = useSearchParams()
  const cursor = search.get('cursor') ?? ''
  const query = useQuery(queries.governanceEvents(board.workspaceId, board.id, cursor))
  const nextCursor = query.isSuccess ? query.data.nextCursor : undefined
  const listPath = `${boardUrl(board.workspaceId, board.id)}/governance`

  return <section className="page-stack" aria-labelledby="governance-heading">
    <div className="sheet">
      <div className="sheet-bar"><h2 id="governance-heading"><ScrollText size={18} aria-hidden="true" />{t.activityLog}</h2></div>
    {query.isPending ? <Loading label={t.loadingActivityLog} />
      : query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} />
      : query.data.items.length === 0 ? <Empty title={cursor ? t.noActivityOnThisPage : t.noActivity}>
        {cursor ? null : t.approvalsReleasesGovernancePoliciesFreezes}
      </Empty>
      : <div className="table-wrap run-register" role="region" aria-label={t.activityLogTable} tabIndex={0}>
        <table>
          <thead><tr>
            <th scope="col">{common.time}</th><th scope="col">{t.user}</th><th scope="col">{t.action}</th><th scope="col">{t.detailsAndReason}</th>
          </tr></thead>
          <tbody>{query.data.items.map((event) => <tr key={event.id}>
            <th scope="row"><Time value={event.at} /></th>
            <td><span title={event.actorId}>{actorName(event)}</span></td>
            <td>
              {actionNames()[event.action] ?? <code>{event.action}</code>}
              {event.workspaceWide ? <div className="muted">{common.entireWorkspace}</div> : null}
            </td>
            <td><EventDetail detail={event.detail} /></td>
          </tr>)}</tbody>
        </table>
      </div>}
    </div>
    <CursorPagination label={t.activityLogPages} cursor={cursor} nextCursor={nextCursor}
      pagePath={value => value ? `${listPath}?cursor=${encodeURIComponent(value)}` : listPath} />
  </section>
}

function actorName({ actorId, actorName: name }: GovernanceEvent) {
  return name || (actorId === 'development-admin' ? t.developmentAdmin : compactId(actorId))
}

// 依欄位顯示而非依事件類型，新類型沿用相同欄位名稱即可呈現。
function EventDetail({ detail }: { detail: GovernanceEvent['detail'] }) {
  const text = (key: string) => typeof detail[key] === 'string' ? detail[key] : ''
  const authentication = text('authentication')
  return <div className="cell-stack">
    {text('releaseKey') ? <span>release/{text('releaseKey')}{text('sha') ? <> · <Sha value={text('sha')} /></> : null}</span> : null}
    {text('previousCode') ? <span className="muted">{t.previousStopCode}<code>{text('previousCode')}</code></span> : null}
    {text('baseUrl') ? <span>{text('baseUrl')}</span> : null}
    {text('projectPath') ? <span>{t.project(text('projectPath'))}</span> : null}
    {text('groupIdentifier') ? <span>{t.group(text('groupIdentifier'))}</span> : null}
    {authentication ? <span>{t.authentication2(authenticationNames()[authentication] ?? authentication, detail.tokenReplaced === true ? t.tokenReplaced : '')}</span> : null}
    {text('credentialRef') ? <span>{t.tokenReference2}<code>{text('credentialRef')}</code></span> : null}
    {text('webhookSecretRef') ? <span>{t.webhookReference}<code>{text('webhookSecretRef')}</code></span> : null}
    {detail.skipTlsVerify === true ? <span>{t.skipTlsCertificateVerification}</span> : null}
    {typeof detail.requireSecondApprover === 'boolean'
      ? <span>{t.twoPersonRule(detail.requireSecondApprover ? t.on : t.off)}</span> : null}
    {text('startsAt') && text('endsAt')
      ? <span><Time value={text('startsAt')} />{t.to}<Time value={text('endsAt')} /></span> : null}
    {text('priority') ? <span>{t.priority(text('priority') === 'hotfix' ? 'Hotfix' : t.normal)}</span> : null}
    {text('freezeId') ? <span>{t.freezeOverridden}</span> : null}
    {text('reason') ? <span>{t.reason(text('reason'))}</span> : null}
  </div>
}
