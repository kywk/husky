import { ExternalTicket } from './TicketTools'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import type { RelatedService } from './controlCenterContracts'
import { queries } from './queries'
import { boardUrl } from './routes'
import { Notice } from './ui'

const reachedVerification = (item: RelatedService) =>
  item.state === 'deployed' && (item.highestEnvironment === 'UAT' || item.highestEnvironment === 'PROD')

function progressLabel(item: RelatedService) {
  if (item.state === 'deployed') return `最高已確認環境 ${item.highestEnvironment}`
  return item.state === 'not_deployed' ? '尚未部署' : '部署位置無法確認'
}

/** 本批主單在其他服務的進度。只供參考，不影響任何操作。 */
export function RelatedServices({ workspaceId, boardId, releaseId, revision }: {
  workspaceId: string; boardId: string; releaseId: string; revision: number
}) {
  const related = useQuery(queries.relatedServices(workspaceId, boardId, releaseId, revision))
  if (related.isError) return <p className="muted">暫時無法讀取相關服務進度，不影響發版。</p>
  const items = related.data?.items ?? []
  if (!items.length) return null
  const behind = items.filter((item) => !reachedVerification(item)).length
  return <section className="surface section-stack" aria-labelledby="related-heading">
    <h3 id="related-heading">相關服務</h3>
    {behind ? <Notice tone="warning">有 {behind} 項相關服務尚未確認到 UAT 或正式環境。此為提示，仍可繼續發版。</Notice> : null}
    <ul>
      {items.map((item) => <li key={`${item.ticketKey}:${item.boardId}`}>
        <code>{item.ticketKey}</code> {item.title}
        <ExternalTicket url={item.externalUrl} ticketKey={item.ticketKey} />{' '}
        <Link to={boardUrl(workspaceId, item.boardId)}>{item.boardName}</Link>
        {' · '}{progressLabel(item)}{reachedVerification(item) ? null : <strong>（未到 UAT）</strong>}
      </li>)}
    </ul>
  </section>
}
