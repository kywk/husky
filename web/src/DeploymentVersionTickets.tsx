import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { api } from './api'
import type { BoardSummary, CardSnapshot } from './contracts'
import { runQueryKey } from './queries'
import { ticketUrl } from './routes'
import { LoadError, Loading } from './ui'

export function DeploymentVersionTickets({ board, runId, sha }: { board: BoardSummary; runId: string; sha: string }) {
  const [open, setOpen] = useState(false)
  return <details className="deployed-tickets" onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary>查看版本工單</summary>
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
        if (visited.has(version.runId)) throw new Error('無法核對這個版本的完整工單快照。')
        const run = await api.run(board.id, version.runId, signal)
        if (run.boardId !== board.id || run.id !== version.runId || run.candidateSha !== version.sha ||
            (!Array.isArray(run.snapshot?.cards) && run.snapshot?.cards !== null)) {
          throw new Error('無法核對這個版本的完整工單快照。')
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
  if (query.isPending) return <Loading label="讀取版本工單…" />
  if (query.isError) return <LoadError error={query.error} retry={() => void query.refetch()} />
  if (!query.data.length) return <p className="muted">此版本沒有工單。</p>
  return <ul className="deployed-ticket-list">
    {query.data.map(({ cardId, ticketKey, branchRef }) => <li key={cardId || branchRef}>
      {ticketKey ? <Link to={ticketUrl(board.workspaceId, ticketKey)}><code>{ticketKey}</code></Link> : null}
      <code>{branchRef}</code>
    </li>)}
  </ul>
}
