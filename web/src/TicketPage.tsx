import { useQuery } from '@tanstack/react-query'
import { ArrowUpRight, Search } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import type { TicketEntry } from './contracts'
import { queries } from './queries'
import { boardUrl, runUrl, ticketUrl, useWorkspace } from './routes'
import {
  Empty, LoadError, Loading, PipelineLink, StatusBadge, deploymentStatuses,
  listName, runStatuses, stepStatuses,
} from './ui'

export function TicketPage() {
  const { workspace } = useWorkspace()
  const { ticketKey = '' } = useParams()
  const query = useQuery(queries.ticket(workspace.id, ticketKey))

  return <section className="page-stack" aria-labelledby="ticket-heading">
    <header className="standalone-heading">
      <h1 id="ticket-heading">工單摘要</h1>
      <p>依工單編號查詢各服務的卡片、組版與正式發版紀錄。</p>
    </header>
    <TicketSearch key={ticketKey} workspaceId={workspace.id} ticketKey={ticketKey} />
    {ticketKey ? query.isPending ? <Loading label="查詢工單…" />
      : query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} />
      : query.data?.length ? <TicketResults workspaceId={workspace.id} rows={query.data} />
      : <Empty title="查無符合的工單">確認工單編號或選擇其他工作區後再查詢。</Empty> : null}
  </section>
}

function TicketSearch({ workspaceId, ticketKey }: { workspaceId: string; ticketKey: string }) {
  const [value, setValue] = useState(ticketKey)
  const navigate = useNavigate()
  return <form className="search-form" onSubmit={(event) => {
    event.preventDefault()
    if (value.trim()) navigate(ticketUrl(workspaceId, value.trim()))
  }}>
    <label>工單編號<input type="search" required value={value} placeholder="例如 PAY-123"
      onChange={(event) => setValue(event.target.value)} /></label>
    <button className="button primary" disabled={!value.trim()}>
      <Search size={17} aria-hidden="true" />查詢工單
    </button>
  </form>
}

function TicketResults({ workspaceId, rows }: { workspaceId: string; rows: TicketEntry[] }) {
  return <div className="table-wrap" role="region" aria-label="跨服務工單結果" tabIndex={0}>
    <table>
      <caption>共 {rows.length} 筆服務分支</caption>
      <thead><tr><th scope="col">服務與分支</th><th scope="col">看板位置</th>
        <th scope="col">組版與部署</th><th scope="col">正式發版</th></tr></thead>
      <tbody>{rows.map((row) => {
        const board = boardUrl(workspaceId, row.boardId)
        const card = row.cardId ? `${board}?card=${encodeURIComponent(row.cardId)}` : board
        const failure = row.failedStep
        const failedHere = failure?.kind === 'card' && failure.cardId === row.cardId
        return <tr key={`${row.boardId}:${row.branchRef}`}>
          <th scope="row">
            <Link className="inline-link" to={card}>{row.repository.path}<ArrowUpRight size={14} aria-hidden="true" /></Link>
            <p className="branch">{row.branchRef}</p>
          </th>
          <td>{row.listKind ? listName({ kind: row.listKind, releaseKey: row.releaseKey }) : '—'}</td>
          <td><div className="cell-stack">
            {row.runId ? <Link to={runUrl(workspaceId, row.boardId, row.runId)}>組版 #{row.runId}</Link> : null}
            {row.runStatus ? <StatusBadge value={runStatuses[row.runStatus]} /> : null}
            {row.stepStatus && (!failedHere || failure.status !== row.stepStatus)
              ? <StatusBadge value={stepStatuses[row.stepStatus]} /> : null}
            {failure ? <div>
              <div className="heading-with-state">
                <span>{failure.kind === 'upstream' ? '上游步驟' : failedHere ? '此卡片' : '其他卡片'}</span>
                <StatusBadge value={stepStatuses[failure.status]} />
              </div>
              {failure.conflictFiles?.length ? <ul className="conflict-files">
                {failure.conflictFiles.map((file) => <li key={file}><code>{file}</code></li>)}
              </ul> : null}
            </div> : null}
            {row.deploymentStatus ? <StatusBadge value={deploymentStatuses[row.deploymentStatus]} /> : null}
            {row.reason ? <p>{row.reason}</p> : null}
            {row.pipeline ? <PipelineLink pipeline={row.pipeline} /> : null}
            {!row.runId && !row.runStatus && !row.stepStatus && !failure && !row.deploymentStatus && !row.reason && !row.pipeline
              ? <span className="muted">尚無組版紀錄</span> : null}
          </div></td>
          <td>{row.archives.length ? <ul className="link-list">
            {row.archives.map((archive) => <li key={archive.id}>
              <Link to={`${board}/archives?archive=${encodeURIComponent(archive.id)}`}>release/{archive.releaseKey}</Link>
            </li>)}
          </ul> : '—'}</td>
        </tr>
      })}</tbody>
    </table>
  </div>
}
