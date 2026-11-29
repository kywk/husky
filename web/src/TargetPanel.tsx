import { useQuery } from '@tanstack/react-query'
import { RadioTower } from 'lucide-react'
import { Link } from 'react-router'
import { ApiError } from './api'
import type { Board, Run } from './contracts'
import type { DeploymentLines, DeploymentTarget, TargetRun } from './deploymentLineContracts'
import { legacyEnvironment } from './lineBoard'
import { queries } from './queries'
import { runUrl } from './routes'
import { EnvironmentPanel } from './UatPanel'
import { Badge, Dialog, LoadError, Loading, PipelineLink, Sha, StatusBadge, Time, runStatuses } from './ui'

export function TargetDialog({ target, title, board, data, runs, onClose }: {
  target: DeploymentTarget
  title: string
  board: Board
  data: DeploymentLines
  runs: Run[]
  onClose: () => void
}) {
  const query = useQuery(queries.target(board.workspaceId, board.id, target.id))
  const environment = legacyEnvironment(target.id)
  const defaultLine = data.lines.find(({ id }) => id === 'default')
  const runtime = query.data
  const missing = query.error instanceof ApiError && query.error.status === 404

  function origin(lineId: string, stageId: string) {
    const line = data.lines.find(({ id }) => id === lineId)
    const stage = line?.stages.find(({ id }) => id === stageId)
    return `${line?.name ?? lineId} / ${stage?.name ?? stageId}`
  }

  function href(id: string) {
    return runUrl(board.workspaceId, board.id, id)
  }

  function runSummary(run: TargetRun) {
    return <>
      <div className="meta-line">
        <Link to={href(run.id)}>組版 #{run.id}</Link>
        <span>{origin(run.lineId, run.stageId)}</span>
        <StatusBadge value={runStatuses[run.status]} />
      </div>
      <div className="meta-line">
        {run.candidateSha ? <Sha value={run.candidateSha} /> : null}
        {run.artifactId ? <code>{run.artifactId}</code> : null}
        <Time value={run.createdAt} />
      </div>
      {run.reason ? <p>{run.reason}</p> : null}
    </>
  }

  return <Dialog title={title} onClose={onClose}>
    <p className="target-environment">GitLab 環境 <code>{target.environment}</code></p>
    {query.isPending ? <Loading label="讀取部署目標…" /> : null}
    {missing && environment ? <EnvironmentPanel board={board} runs={runs} environment={environment}
      origin={defaultLine?.name} /> : null}
    {missing && !environment ? <p className="muted">暫無此目標的部署資料。</p> : null}
    {query.isError && !missing ? <LoadError error={query.error} retry={() => void query.refetch()} /> : null}
    {runtime && !query.isError ? <section className="uat-panel" aria-labelledby="target-heading">
      <div className="uat-header">
        <div className="section-title">
          <div className="environment-mark"><RadioTower size={21} aria-hidden="true" /></div>
          <h2 id="target-heading">{target.name}</h2>
        </div>
        {runtime.state === 'unknown' ? <Badge tone="warning">部署狀態待核對</Badge>
          : runtime.state === 'deploying' ? <Badge tone="info">部署中</Badge>
          : runtime.state === 'confirmed' ? <Badge tone="success">部署已確認</Badge>
          : <Badge>尚無成功部署</Badge>}
      </div>
      <div className="uat-body">
        <div className="uat-version">
          {runtime.current ? <div className="version-block">
            <div className="version-head">
              <h3>{runtime.state === 'unknown' ? '最近確認版本' : '現行版本'}</h3>
              <Link to={href(runtime.current.runId)}>組版 #{runtime.current.runId}</Link>
            </div>
            <dl className="version-details">
              <div><dt>來源</dt><dd>{origin(runtime.current.lineId, runtime.current.stageId)}</dd></div>
              <div><dt>候選 SHA</dt><dd><Sha value={runtime.current.sha} /></dd></div>
              <div><dt>產物</dt><dd><code>{runtime.current.artifactId}</code></dd></div>
              <div><dt>部署時間</dt><dd><Time value={runtime.current.deployedAt} /></dd></div>
              <div><dt>CI/CD</dt><dd><PipelineLink pipeline={runtime.current.pipeline} /></dd></div>
            </dl>
          </div> : <p className="muted">尚無已確認的部署版本。</p>}
        </div>
        <div className="uat-activity">
          {runtime.active ? <div className="activity-row">
            <h3 className="activity-label">{runtime.state === 'unknown' ? '待核對' : '進行中'}</h3>
            {runSummary(runtime.active)}
          </div> : null}
          <div className="queue">
            <h3>等待執行 <span className="count">{runtime.queue.length}</span></h3>
            {runtime.queue.length ? <ol>{runtime.queue.map((run) => <li key={run.id}>{runSummary(run)}</li>)}</ol>
              : <p className="muted">目前沒有排隊批次</p>}
          </div>
        </div>
      </div>
    </section> : null}
  </Dialog>
}
