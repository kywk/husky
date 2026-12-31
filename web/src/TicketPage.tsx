import { compactId, shortName } from './displayText'
import { useQuery } from '@tanstack/react-query'
import { ArrowUpRight } from 'lucide-react'
import { useId } from 'react'
import { Link, useParams } from 'react-router'
import type { TicketAssignment, TicketEntry, TicketRunProgress } from './contracts'
import { queries } from './queries'
import { RoutingReading } from './RoutingReading'
import { boardUrl, cardDetailUrl, runUrl, useWorkspace } from './routes'
import {
  Empty, LoadError, Loading, PipelineLink, Sha, StatusBadge, Time, deploymentStatuses,
  listName, runStatuses, stepStatuses,
} from './ui'
import { TicketInfo, TicketSearch } from './TicketTools'
import './TicketPage.css'
import { common } from './i18n/common'
import { tickets as t } from './i18n/tickets'

export function TicketPage() {
  const { workspace } = useWorkspace()
  const { ticketKey = '' } = useParams()
  const query = useQuery(queries.ticket(workspace.id, ticketKey))

  return <section className="page-stack ticket-lookup" aria-labelledby="ticket-heading">
    <header className="ds-head">
      <h1 className="ds-title" id="ticket-heading">{t.ticketSummary}</h1>
      <p className="ds-lead">{t.lookUpCardsBuildsAnd}</p>
    </header>
    <search><TicketSearch key={ticketKey} workspaceId={workspace.id} ticketKey={ticketKey} /></search>
    {ticketKey ? query.isPending ? <Loading label={t.searchingTickets} />
      : query.isError ? <LoadError error={query.error} retry={() => void query.refetch()} />
      : query.data?.length ? <>
        <TicketInfo key={ticketKey} workspaceId={workspace.id} ticketKey={ticketKey} fields={query.data[0]} />
        <TicketResults workspaceId={workspace.id} rows={query.data} />
      </>
      : <Empty title={t.noMatchingTickets}>{t.checkTicketNumberOrChoose}</Empty> : null}
  </section>
}

function TicketResults({ workspaceId, rows }: { workspaceId: string; rows: TicketEntry[] }) {
  const captionId = useId()
  return <div className="table-wrap ticket-results" role="region" aria-labelledby={captionId} tabIndex={0}>
    <table>
      <caption id={captionId}>{t.serviceBranchCountInTotal(rows.length)}</caption>
      <thead><tr><th scope="col">{t.serviceAndBranch}</th><th scope="col">{t.releaseLineAndProgress}</th>
        <th scope="col">{common.productionRelease}</th></tr></thead>
      <tbody>{rows.map((row) => {
        const board = boardUrl(workspaceId, row.boardId)
        const card = row.cardId ? cardDetailUrl(workspaceId, row.boardId, row.cardId) : board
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
  if (cardId) {
    location.set('card', cardId)
    location.set('detail', '1')
  }
  const { current, lastConfirmed, latestRun } = assignment
  return <li className="cell-stack">
    <strong><Link to={`${board}?${location}`}>{t.assignmentPath(assignment.lineName, assignment.stageName, assignment.releaseKey ? ` · release/${assignment.releaseKey}` : '')}</Link></strong>
    {assignment.targetName && assignment.targetName !== assignment.stageName
      ? <span className="muted">{t.target(assignment.targetName)}</span> : null}
    {assignment.targetState === 'unknown' ? <StatusBadge value={[t.targetStatusUnverified, 'warning']} /> : null}
    {current ? <CandidateProof candidate={current} runHref={runHref}
      label={assignment.targetState === 'deploying' ? t.previouslyVerifiedVersion : common.currentVersion} /> : null}
    {lastConfirmed && lastConfirmed.deploymentId !== current?.deploymentId
      ? <CandidateProof label={t.lastVerifiedVersionForThis} candidate={lastConfirmed} runHref={runHref} /> : null}
    {assignment.pending ? <StatusBadge value={runStatuses().queued} /> : null}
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
    <strong>{label} · <Link to={runHref(candidate.runId)}>{common.build2(compactId(candidate.runId))}</Link></strong>
    <dl className="facts">
      <div><dt>{common.candidateSha}</dt><dd><Sha value={candidate.sha} full /></dd></div>
      <div><dt>{t.ticketSha}</dt><dd><Sha value={candidate.cardSha} full /></dd></div>
      <div><dt>{common.artifact}</dt><dd><code title={candidate.artifactId}>{compactId(candidate.artifactId)}</code></dd></div>
      <div><dt>{common.deployedAt}</dt><dd><Time value={candidate.deployedAt} /></dd></div>
      <div><dt>{t.deploymentRecord}</dt><dd><code title={candidate.deploymentId}>{compactId(candidate.deploymentId)}</code></dd></div>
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
  if (!run?.runId) return <span className="muted">{t.noBuilds}</span>
  const failure = run.failedStep
  const failedHere = failure?.kind === 'card' && failure.cardId === cardId
  return <div className="cell-stack">
    <div className="heading-with-state">
      <Link to={runHref(run.runId)}>{common.build2(compactId(run.runId))}</Link>
      {run.runStatus ? <StatusBadge value={runStatuses()[run.runStatus]} /> : null}
    </div>
    {showCandidateSHA && run.candidateSha ? <span>{t.candidateSha}<Sha value={run.candidateSha} /></span> : null}
    {run.stepStatus && (!failedHere || failure.status !== run.stepStatus)
      ? <StatusBadge value={stepStatuses()[run.stepStatus]} /> : null}
    {failure ? <div>
      <div className="heading-with-state">
        <span>{failure.kind === 'upstream' ? t.upstreamStep : failedHere ? t.thisCard : t.otherCard}</span>
        <StatusBadge value={stepStatuses()[failure.status]} />
      </div>
      {failure.conflictFiles?.length ? <ul className="conflict-files">
        {failure.conflictFiles.map((file) => <li key={file}><code>{file}</code></li>)}
      </ul> : null}
    </div> : null}
    {run.deploymentStatus && run.deploymentStatus !== run.runStatus
      ? <StatusBadge value={deploymentStatuses()[run.deploymentStatus]} /> : null}
    {run.reason ? <p>{run.reason}</p> : null}
    {run.pipeline ? <PipelineLink pipeline={run.pipeline} /> : null}
  </div>
}
