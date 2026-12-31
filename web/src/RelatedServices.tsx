import { ExternalTicket } from './TicketTools'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import type { RelatedService } from './controlCenterContracts'
import { queries } from './queries'
import { boardUrl } from './routes'
import { Notice } from './ui'
import { t } from './i18n'

const reachedVerification = (item: RelatedService) =>
  item.state === 'deployed' && (item.highestEnvironment === 'UAT' || item.highestEnvironment === 'PROD')

function progressLabel(item: RelatedService) {
  if (item.state === 'deployed') return t('releases.highestVerifiedEnvironment', { highestEnvironment: item.highestEnvironment ?? '' })
  return item.state === 'not_deployed' ? t('releases.notDeployed') : t('releases.deploymentLocationUnverified')
}

/** 本批主單在其他服務的進度。只供參考，不影響任何操作。 */
export function RelatedServices({ workspaceId, boardId, releaseId, revision }: {
  workspaceId: string; boardId: string; releaseId: string; revision: number
}) {
  const related = useQuery(queries.relatedServices(workspaceId, boardId, releaseId, revision))
  if (related.isError) return <p className="muted">{t('releases.relatedServiceProgressIsTemporarily')}</p>
  const items = related.data?.items ?? []
  if (!items.length) return null
  const behind = items.filter((item) => !reachedVerification(item)).length
  return <section className="surface section-stack" aria-labelledby="related-heading">
    <h3 id="related-heading">{t('releases.relatedServices')}</h3>
    {behind ? <Notice tone="warning">{t('releases.relatedServiceCountNotVerified', { count: behind })}</Notice> : null}
    <ul>
      {items.map((item) => <li key={`${item.ticketKey}:${item.boardId}`}>
        <code>{item.ticketKey}</code> {item.title}
        <ExternalTicket url={item.externalUrl} ticketKey={item.ticketKey} />{' '}
        <Link to={boardUrl(workspaceId, item.boardId)}>{item.boardName}</Link>
        {' · '}{progressLabel(item)}{reachedVerification(item) ? null : <strong>{t('releases.notInUat')}</strong>}
      </li>)}
    </ul>
  </section>
}
