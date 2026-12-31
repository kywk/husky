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
import { common } from './i18n/common'
import { environments as t } from './i18n/environments'

export function CandidateDispatch({ board, run }: { board: BoardSummary; run: Run }) {
  const config = useQuery(queries.lines(board.workspaceId, board.id))
  return <section className="surface section-stack" aria-labelledby="dispatch-heading">
    <h3 id="dispatch-heading">{t.deploySameArtifactToOther}</h3>
    <p>{t.reuse}<code>{compactId(run.artifactId ?? '—')}</code>{t.andTrackOrRetryEach}</p>
    {config.isError ? <LoadError error={config.error} retry={() => void config.refetch()} />
      : config.isPending ? <Loading label={common.loadingDeploymentTargets} />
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
  if (!options.length) return <p className="muted">{t.noOtherTargetsAreAvailable}</p>
  return <form className="form" onSubmit={(event) => {
    event.preventDefault()
    if (selected.length && !deploy.isPending) deploy.mutate()
  }}>
    <fieldset disabled={deploy.isPending}><legend>{t.destinationEnvironments}</legend>
      {options.map((target) => <label key={target.id}>
        <input type="checkbox" checked={selected.includes(target.id)} onChange={(event) => {
          deploy.reset()
          setSelected(event.target.checked ? [...selected, target.id] : selected.filter((id) => id !== target.id))
        }} />{t.targetOption(target.name, target.environment, target.ci?.triggerMode === 'manual' ? t.manualDispatch : '')}
      </label>)}
    </fieldset>
    <button className="button primary" disabled={!selected.length || deploy.isPending}>{t.dispatchCandidateArtifact}</button>
    {deploy.error && <Notice tone="danger">{deploy.error.message}</Notice>}
    {deploy.data && <div role="status">{t.deploymentAccepted}
      <ul>{deploy.data.runs.map((item) => <li key={item.id}>
        <Link to={runUrl(board.workspaceId, board.id, item.id)}>{t.viewBuild(item.targetEnvironment ?? '')}</Link>
      </li>)}</ul>
    </div>}
  </form>
}
