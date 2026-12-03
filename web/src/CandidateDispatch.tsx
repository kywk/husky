import { compactId } from './displayText'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { api, ApiError } from './api'
import type { BoardSummary, Run } from './contracts'
import type { DeploymentLines } from './deploymentLineContracts'
import { queries, runQueryKey } from './queries'
import { runUrl } from './routes'
import { LoadError, Loading, Notice } from './ui'

export function CandidateDispatch({ board, run }: { board: BoardSummary; run: Run }) {
  const config = useQuery(queries.lines(board.workspaceId, board.id))
  return <section className="surface section-stack" aria-labelledby="dispatch-heading">
    <h3 id="dispatch-heading">以同一產物部署到其他目標</h3>
    <p>沿用 <code>{compactId(run.artifactId ?? '—')}</code>，各目標可分別追蹤與重試。</p>
    {config.isError ? <LoadError error={config.error} retry={() => void config.refetch()} />
      : config.isPending ? <Loading label="讀取部署目標…" />
      : <Targets key={config.data.revision} board={board} run={run} config={config.data} />}
  </section>
}

function Targets({ board, run, config }: { board: BoardSummary; run: Run; config: DeploymentLines }) {
  const [selected, setSelected] = useState<string[]>([])
  const client = useQueryClient()
  const deploy = useMutation({
    mutationFn: () => api.deployCandidate(board.id, run.id, config.revision, selected),
    onSuccess: () => client.invalidateQueries({ queryKey: runQueryKey(board.workspaceId, board.id) }),
    onError: (error) => {
      if (error instanceof ApiError && error.code === 'revision_conflict') {
        void client.invalidateQueries({ queryKey: queries.lines(board.workspaceId, board.id).queryKey, exact: true })
      }
    },
  })
  const formalTargets = new Set(config.lines.flatMap((line) =>
    line.stages.filter((stage) => stage.kind === 'release').map((stage) => stage.targetId)))
  const options = config.targets.filter((target) =>
    target.environment !== (run.targetConfig?.environment ?? run.targetEnvironment) &&
    target.ci?.triggerMode !== 'approval_only' && !formalTargets.has(target.id))
  if (!options.length) return <p className="muted">目前沒有其他可派送的目標。</p>
  return <form className="form" onSubmit={(event) => {
    event.preventDefault()
    if (selected.length && !deploy.isPending) deploy.mutate()
  }}>
    <fieldset disabled={deploy.isPending}><legend>目的環境</legend>
      {options.map((target) => <label key={target.id}>
        <input type="checkbox" checked={selected.includes(target.id)} onChange={(event) => {
          deploy.reset()
          setSelected(event.target.checked ? [...selected, target.id] : selected.filter((id) => id !== target.id))
        }} /> {target.name}（{target.environment}）{target.ci?.triggerMode === 'manual' ? ' · 手動派送' : ''}
      </label>)}
    </fieldset>
    <button className="button primary" disabled={!selected.length || deploy.isPending}>派送候選產物</button>
    {deploy.error && <Notice tone="danger">{deploy.error.message}</Notice>}
    {deploy.data && <div role="status">已受理部署
      <ul>{deploy.data.runs.map((item) => <li key={item.id}>
        <Link to={runUrl(board.workspaceId, board.id, item.id)}>{item.targetEnvironment} · 查看組版</Link>
      </li>)}</ul>
    </div>}
  </form>
}
