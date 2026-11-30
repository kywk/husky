import { compactId, shortName } from './displayText'
import { useQuery } from '@tanstack/react-query'
import { ArrowUpRight, Search } from 'lucide-react'
import { useId, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import type { TicketAssignment, TicketEntry, TicketRunProgress } from './contracts'
import { queries } from './queries'
import { RoutingReading } from './RoutingReading'
import { boardUrl, runUrl, ticketUrl, useWorkspace } from './routes'
import {
  Empty, LoadError, Loading, PipelineLink, Sha, StatusBadge, Time, deploymentStatuses,
  listName, runStatuses, stepStatuses,
} from './ui'
import './TicketPage.css'

export function TicketPage() {
  const { workspace } = useWorkspace()
  const { ticketKey = '' } = useParams()
  const query = useQuery(queries.ticket(workspace.id, ticketKey))

  return <section className="page-stack ticket-lookup" aria-labelledby="ticket-heading">
    <header className="standalone-heading">
      <h1 id="ticket-heading">工單摘要</h1>
      <p>依工單編號查詢各服務的卡片、組版與正式發版紀錄。</p>
    </header>
    <search><TicketSearch key={ticketKey} workspaceId={workspace.id} ticketKey={ticketKey} /></search>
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
  const captionId = useId()
  return <div className="table-wrap ticket-results" role="region" aria-labelledby={captionId} tabIndex={0}>
    <table>
      <caption id={captionId}>共 {rows.length} 筆服務分支</caption>
      <thead><tr><th scope="col">服務與分支</th><th scope="col">部署線與進度</th>
        <th scope="col">正式發版</th></tr></thead>
      <tbody>{rows.map((row) => {
        const board = boardUrl(workspaceId, row.boardId)
        const card = row.cardId ? `${board}?card=${encodeURIComponent(row.cardId)}` : board
        return <tr key={`${row.boardId}:${row.branchRef}`}>
          <th scope="row">
            <Link className="inline-link" to={card} title={row.repository.path || row.repository.projectId}>{shortName(row.repository.path || row.repository.projectId)}<ArrowUpRight size={14} aria-hidden="true" /></Link>
            <p className="branch">{row.branchRef}</p>
          </th>
          <td>{row.assignments?.length ? <ul className="ticket-assignments" role="list">
            {row.assignments.map((assignment) => <TicketAssignmentProgress key={assignment.id}
              assignment={assignment} board={board} cardId={row.cardId}
              runHref={(id) => runUrl(workspaceId, row.boardId, id)} />)}
          </ul> : <div className="cell-stack">
            {row.listKind ? <strong>{listName({ kind: row.listKind, releaseKey: row.releaseKey })}</strong> : null}
            <RunProgress run={row} cardId={row.cardId} runHref={(id) => runUrl(workspaceId, row.boardId, id)} />
          </div>}</td>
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

function TicketAssignmentProgress({ assignment, board, cardId, runHref }: {
  assignment: TicketAssignment
  board: string
  cardId?: string
  runHref: (id: string) => string
}) {
  const location = new URLSearchParams({ line: assignment.lineId, assignment: assignment.id })
  if (cardId) location.set('card', cardId)
  const { current, lastConfirmed, latestRun } = assignment
  return <li className="cell-stack">
    <strong><Link to={`${board}?${location}`}>{assignment.lineName}／{assignment.stageName}
      {assignment.releaseKey ? ` · release/${assignment.releaseKey}` : ''}</Link></strong>
    {assignment.targetName && assignment.targetName !== assignment.stageName
      ? <span className="muted">目標 {assignment.targetName}</span> : null}
    {assignment.targetState === 'unknown' ? <StatusBadge value={['目標狀態待確認', 'warning']} /> : null}
    {current ? <CandidateProof candidate={current} runHref={runHref}
      label={assignment.targetState === 'deploying' ? '先前確認版本' : '現行版本'} /> : null}
    {lastConfirmed && lastConfirmed.deploymentId !== current?.deploymentId
      ? <CandidateProof label="此指派最近確認版本" candidate={lastConfirmed} runHref={runHref} /> : null}
    {assignment.pending ? <StatusBadge value={runStatuses.queued} /> : null}
    {latestRun || assignment.targetId
      ? <RunProgress run={latestRun} cardId={cardId} runHref={runHref}
        showCandidateSHA={latestRun?.runId !== current?.runId && latestRun?.runId !== lastConfirmed?.runId} /> : null}
  </li>
}

function CandidateProof({ label, candidate, runHref }: {
  label: string
  candidate: NonNullable<TicketAssignment['current']>
  runHref: (id: string) => string
}) {
  return <div className="cell-stack">
    <strong>{label} · <Link to={runHref(candidate.runId)}>組版 #{compactId(candidate.runId)}</Link></strong>
    <dl className="facts">
      <div><dt>候選 SHA</dt><dd><Sha value={candidate.sha} full /></dd></div>
      <div><dt>工單 SHA</dt><dd><Sha value={candidate.cardSha} full /></dd></div>
      <div><dt>產物</dt><dd><code title={candidate.artifactId}>{compactId(candidate.artifactId)}</code></dd></div>
      <div><dt>部署時間</dt><dd><Time value={candidate.deployedAt} /></dd></div>
      <div><dt>部署紀錄</dt><dd><code title={candidate.deploymentId}>{compactId(candidate.deploymentId)}</code></dd></div>
      <div><dt>CI/CD</dt><dd><PipelineLink pipeline={candidate.pipeline} /></dd></div>
      {candidate.routing ? <RoutingReading reading={candidate.routing} /> : null}
    </dl>
  </div>
}

function RunProgress({ run, cardId, runHref, showCandidateSHA }: {
  run?: TicketRunProgress
  cardId?: string
  runHref: (id: string) => string
  showCandidateSHA?: boolean
}) {
  if (!run?.runId) return <span className="muted">尚無組版紀錄</span>
  const failure = run.failedStep
  const failedHere = failure?.kind === 'card' && failure.cardId === cardId
  return <div className="cell-stack">
    <div className="heading-with-state">
      <Link to={runHref(run.runId)}>組版 #{compactId(run.runId)}</Link>
      {run.runStatus ? <StatusBadge value={runStatuses[run.runStatus]} /> : null}
    </div>
    {showCandidateSHA && run.candidateSha ? <span>候選 SHA <Sha value={run.candidateSha} /></span> : null}
    {run.stepStatus && (!failedHere || failure.status !== run.stepStatus)
      ? <StatusBadge value={stepStatuses[run.stepStatus]} /> : null}
    {failure ? <div>
      <div className="heading-with-state">
        <span>{failure.kind === 'upstream' ? '上游步驟' : failedHere ? '此卡片' : '其他卡片'}</span>
        <StatusBadge value={stepStatuses[failure.status]} />
      </div>
      {failure.conflictFiles?.length ? <ul className="conflict-files">
        {failure.conflictFiles.map((file) => <li key={file}><code>{file}</code></li>)}
      </ul> : null}
    </div> : null}
    {run.deploymentStatus && run.deploymentStatus !== run.runStatus
      ? <StatusBadge value={deploymentStatuses[run.deploymentStatus]} /> : null}
    {run.reason ? <p>{run.reason}</p> : null}
    {run.pipeline ? <PipelineLink pipeline={run.pipeline} /> : null}
  </div>
}
