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
import { labels, t } from './i18n'

// 對應 internal/governance 的事件類型。未列出的類型顯示原始代碼。
const actionNames = (): Record<string, string> => labels('settings.actionNames')

const authenticationNames = (): Record<string, string> => labels('settings.authenticationNames')

export function GovernanceEventsPage() {
  const board = useBoardSummary()
  const [search] = useSearchParams()
  const cursor = search.get('cursor') ?? ''
  const query = useQuery(queries.governanceEvents(board.workspaceId, board.id, cursor))
  const nextCursor = query.isSuccess ? query.data.nextCursor : undefined
  const listPath = `${boardUrl(board.workspaceId, board.id)}/governance`

  return <section className="page-stack" aria-labelledby="governance-heading">
    <div className="sheet">
      <div className="sheet-bar"><h2 id="governance-heading"><ScrollText size={18} aria-hidden="true" />{t('settings.activityLog')}</h2></div>
    {query.isPending ? <Loading label={t('settings.loadingActivityLog')} />
      : query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} />
      : query.data.items.length === 0 ? <Empty title={cursor ? t('settings.noActivityOnThisPage') : t('settings.noActivity')}>
        {cursor ? null : t('settings.approvalsReleasesGovernancePoliciesFreezes')}
      </Empty>
      : <div className="table-wrap run-register" role="region" aria-label={t('settings.activityLogTable')} tabIndex={0}>
        <table>
          <thead><tr>
            <th scope="col">{t('common.time')}</th><th scope="col">{t('settings.user')}</th><th scope="col">{t('settings.action')}</th><th scope="col">{t('settings.detailsAndReason')}</th>
          </tr></thead>
          <tbody>{query.data.items.map((event) => <tr key={event.id}>
            <th scope="row"><Time value={event.at} /></th>
            <td><span title={event.actorId}>{actorName(event)}</span></td>
            <td>
              {actionNames()[event.action] ?? <code>{event.action}</code>}
              {event.workspaceWide ? <div className="muted">{t('common.entireWorkspace')}</div> : null}
            </td>
            <td><EventDetail detail={event.detail} /></td>
          </tr>)}</tbody>
        </table>
      </div>}
    </div>
    <CursorPagination label={t('settings.activityLogPages')} cursor={cursor} nextCursor={nextCursor}
      pagePath={value => value ? `${listPath}?cursor=${encodeURIComponent(value)}` : listPath} />
  </section>
}

function actorName({ actorId, actorName: name }: GovernanceEvent) {
  return name || (actorId === 'development-admin' ? t('settings.developmentAdmin') : compactId(actorId))
}

// 依欄位顯示而非依事件類型，新類型沿用相同欄位名稱即可呈現。
function EventDetail({ detail }: { detail: GovernanceEvent['detail'] }) {
  const text = (key: string) => typeof detail[key] === 'string' ? detail[key] : ''
  const authentication = text('authentication')
  return <div className="cell-stack">
    {text('releaseKey') ? <span>release/{text('releaseKey')}{text('sha') ? <> · <Sha value={text('sha')} /></> : null}</span> : null}
    {text('previousCode') ? <span className="muted">{t('settings.previousStopCode')}<code>{text('previousCode')}</code></span> : null}
    {text('baseUrl') ? <span>{text('baseUrl')}</span> : null}
    {text('projectPath') ? <span>{t('settings.project', { textText: text('projectPath') })}</span> : null}
    {text('groupIdentifier') ? <span>{t('settings.group', { textText: text('groupIdentifier') })}</span> : null}
    {authentication ? <span>{t('settings.authentication2', { authentication: authenticationNames()[authentication] ?? authentication, detail: detail.tokenReplaced === true ? t('settings.tokenReplaced') : '' })}</span> : null}
    {text('credentialRef') ? <span>{t('settings.tokenReference2')}<code>{text('credentialRef')}</code></span> : null}
    {text('webhookSecretRef') ? <span>{t('settings.webhookReference')}<code>{text('webhookSecretRef')}</code></span> : null}
    {detail.skipTlsVerify === true ? <span>{t('settings.skipTlsCertificateVerification')}</span> : null}
    {typeof detail.requireSecondApprover === 'boolean'
      ? <span>{t('settings.twoPersonRule', { detail: detail.requireSecondApprover ? t('settings.on') : t('settings.off') })}</span> : null}
    {text('startsAt') && text('endsAt')
      ? <span><Time value={text('startsAt')} />{t('settings.to')}<Time value={text('endsAt')} /></span> : null}
    {text('priority') ? <span>{t('settings.priority', { detail: text('priority') === 'hotfix' ? 'Hotfix' : t('settings.normal') })}</span> : null}
    {text('freezeId') ? <span>{t('settings.freezeOverridden')}</span> : null}
    {text('reason') ? <span>{t('settings.reason', { reason: text('reason') })}</span> : null}
  </div>
}
