import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { api } from './api'
import type { BoardSummary, CardSnapshot } from './contracts'
import { runQueryKey } from './queries'
import { ticketUrl } from './routes'
import { LoadError, Loading } from './ui'
import { localError } from './i18n'
import { environments as t } from './i18n/environments'

export function DeploymentVersionTickets({ board, runId, sha }: { board: BoardSummary; runId: string; sha: string }) {
  const [open, setOpen] = useState(false)
  return <details className="deployed-tickets" onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary>{t.viewTicketsInThisVersion}</summary>
    {open ? <VersionTickets board={board} runId={runId} sha={sha} /> : null}
  </details>
}

function VersionTickets({ board, runId, sha }: { board: BoardSummary; runId: string; sha: string }) {
  const query = useQuery({
    queryKey: [...runQueryKey(board.workspaceId, board.id), 'deployed-tickets', runId, sha],
    queryFn: async ({ signal }) => {
      const visited = new Set<string>()
      const snapshots: CardSnapshot[][] = []
      let version: { runId: string; sha: string } | undefined = { runId, sha }
      while (version) {
        if (visited.has(version.runId)) throw localError(() => t.couldntVerifyCompleteTicketSnapshot)
        const run = await api.run(board.id, version.runId, signal)
        if (run.boardId !== board.id || run.id !== version.runId || run.candidateSha !== version.sha ||
            (!Array.isArray(run.snapshot?.cards) && run.snapshot?.cards !== null)) {
          throw localError(() => t.couldntVerifyCompleteTicketSnapshot)
        }
        visited.add(run.id)
        snapshots.push(run.snapshot.cards ?? [])
        version = run.snapshot.upstream
      }
      const cards = new Map<string, CardSnapshot>()
      for (const snapshot of snapshots.reverse()) {
        for (const card of snapshot) cards.set(card.cardId || card.branchRef, card)
      }
      return [...cards.values()]
    },
  })
  if (query.isPending) return <Loading label={t.loadingTicketsInThisVersion} />
  if (query.isError) return <LoadError error={query.error} retry={() => void query.refetch()} />
  if (!query.data.length) return <p className="muted">{t.thisVersionHasNoTickets}</p>
  return <ul className="deployed-ticket-list">
    {query.data.map(({ cardId, ticketKey, branchRef }) => <li key={cardId || branchRef}>
      {ticketKey ? <Link to={ticketUrl(board.workspaceId, ticketKey)}><code>{ticketKey}</code></Link> : null}
      <code>{branchRef}</code>
    </li>)}
  </ul>
}
