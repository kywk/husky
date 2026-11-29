import { RoutingReading } from './RoutingReading'
import { RadioTower } from 'lucide-react'
import { Link } from 'react-router'
import type { Board, DeploymentVersion, Environment, Run } from './contracts'
import { runUrl } from './routes'
import { RoutingReading } from './RoutingReading'
import { Badge, PipelineLink, Sha, StatusBadge, Time, deploymentStatuses } from './ui'

export function EnvironmentPanel({ board, runs, environment, origin }: {
  board: Board
  runs: Run[]
  environment: Environment
  origin?: string
}) {
  const state = board.environments[environment]
  const current = state?.state !== 'unknown' ? state?.current : null
  const last = state?.lastSuccessful
  const active = state?.active
  const queue = state?.queue ?? []
  const href = (id: string) => runUrl(board.workspaceId, board.id, id)
  const failure = runs
    .filter((run) => run.environment === environment)
    .flatMap((run) => run.deployments
      .filter((attempt) => ['ci_failed', 'deployment_failed'].includes(attempt.status))
      .map((attempt) => ({ run, attempt, time: Date.parse(attempt.finishedAt ?? attempt.startedAt) })))
    .sort((left, right) => right.time - left.time)[0]
  const laterFailure = failure && (!last || failure.time > Date.parse(last.deployedAt))

  return <section className="uat-panel" aria-labelledby="uat-heading">
    <div className="uat-header">
      <div className="section-title">
        <div className="environment-mark"><RadioTower size={21} aria-hidden="true" /></div>
        <div><h2 id="uat-heading">{environment} 環境</h2>{origin ? <p>來源部署線：{origin}</p> : null}</div>
      </div>
      {state?.state === 'unknown' ? <Badge tone="warning">{environment} 狀態待確認</Badge>
        : state?.state === 'deploying' ? <Badge tone="info">部署中</Badge>
        : state?.state === 'confirmed' ? <Badge tone="success">部署已確認</Badge>
        : <Badge>{state ? '尚無成功部署' : '暫無環境資料'}</Badge>}
    </div>
    <div className="uat-body">
      <div className="uat-version">
        {current && state?.state === 'confirmed'
          ? <Version label={`${environment} 現行`} version={current} href={href(current.runId)} />
          : last ? <Version label="最近成功" version={last} href={href(last.runId)} />
          : current ? <Version label="先前確認的版本" version={current} href={href(current.runId)} />
          : <p className="muted">尚無已確認的 {environment} 部署版本。</p>}
        {current && last && current.runId !== last.runId ? <>
          <Version label={state?.state === 'confirmed' ? '最近成功' : '先前確認的版本'}
            version={state?.state === 'confirmed' ? last : current}
            href={href(state?.state === 'confirmed' ? last.runId : current.runId)} />
        </> : null}
      </div>
      <div className="uat-activity">
        {active ? <div className="activity-row">
          <div>
            <span className="activity-label">{state?.state === 'unknown' ? '待核對批次' : '進行中批次'}</span>
            <Link to={href(active.runId)}>{active.releaseKey ? `release/${active.releaseKey} ` : ''}#{active.runId}</Link>
          </div>
          <div className="meta-line">
            <Sha value={active.candidateSha} /><Time value={active.startedAt} />
            {active.pipeline ? <PipelineLink pipeline={active.pipeline} /> : null}
          </div>
        </div> : null}
        {state?.waitingReason ? <p className="waiting-reason">{state.waitingReason}</p> : null}
        {laterFailure ? <div className="activity-row">
          <div>
            <StatusBadge value={deploymentStatuses[failure.attempt.status]} />
            <Link to={href(failure.run.id)}>組版 #{failure.run.id}</Link>
          </div>
          <div className="meta-line">
            {failure.attempt.reason ? <span>{failure.attempt.reason}</span> : null}
            {failure.attempt.pipeline ? <PipelineLink pipeline={failure.attempt.pipeline} /> : null}
          </div>
        </div> : null}
        <div className="queue">
          <h3>等待組版 <span className="count">{queue.length}</span></h3>
          {queue.length === 0 ? <p className="muted">目前沒有排隊批次</p> : <ol>
            {queue.map((item) => <li key={item.listId}>
              <span>{item.releaseKey ? `release/${item.releaseKey}` : item.listId} <span className="muted">修訂版 {item.listRevision}</span></span>
              <span className="muted">最早 <Time value={item.readyAt} /></span>
            </li>)}
          </ol>}
        </div>
      </div>
    </div>
  </section>
}

function Version({ label, version, href }: { label: string; version: DeploymentVersion; href: string }) {
  return <div className="version-block">
    <div className="version-head">
      <h3>{label}</h3>
      <Link to={href}>{version.releaseKey ? `release/${version.releaseKey} ` : ''}#{version.runId}</Link>
    </div>
    <dl className="version-details">
      <div><dt>候選 SHA</dt><dd><Sha value={version.sha} /></dd></div>
      <div><dt>產物</dt><dd><code>{version.artifactId}</code></dd></div>
        {version.routing && <RoutingReading reading={version.routing} />}
      <div><dt>部署時間</dt><dd><Time value={version.deployedAt} /></dd></div>
      <div><dt>CI/CD</dt><dd><PipelineLink pipeline={version.pipeline} /></dd></div>
      {version.routing ? <RoutingReading reading={version.routing} /> : null}
    </dl>
  </div>
}
