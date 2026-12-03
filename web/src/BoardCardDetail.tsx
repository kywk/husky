import { Link } from 'react-router'
import type { BoardSummary, Card } from './contracts'
import { ticketUrl } from './routes'
import { Dialog, Sha } from './ui'

export function BoardCardDetail({ board, card, locations, onClose }: {
  board: BoardSummary
  card: Card
  locations: string[]
  onClose: () => void
}) {
  return <Dialog title={card.ticketKey ? `${card.ticketKey} 詳情` : '工單分支詳情'} onClose={onClose}>
    <div className="section-stack">
      <dl className="facts">
        <div><dt>服務</dt><dd>{board.name || board.repository.path || board.repository.projectId}</dd></div>
        <div><dt>GitLab 專案</dt><dd><code>{board.repository.path || board.repository.projectId}</code></dd></div>
        <div><dt>主單號</dt><dd>{card.ticketKey ?? '待辨識'}</dd></div>
        <div><dt>工單分支</dt><dd><code>{card.branchRef}</code></dd></div>
        <div><dt>分支 SHA</dt><dd><Sha value={card.sha} full /></dd></div>
        <div><dt>規劃位置</dt><dd>{locations.length ? locations.join('、') : '目前沒有活動指派'}</dd></div>
      </dl>
      {card.ticketKey ? <Link to={ticketUrl(board.workspaceId, card.ticketKey)}>查看工單的部署進度</Link> : null}
    </div>
  </Dialog>
}
